import { expect, test as base } from '@playwright/test'
import { execFile, execFileSync } from 'node:child_process'
import { existsSync, readFileSync } from 'node:fs'
import { mkdtemp, rm, writeFile } from 'node:fs/promises'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { fileURLToPath } from 'node:url'

// The app CLI as an agent uses it: real commands, with a copy and a browser of their own. So these
// tests do not take `test` from test.ts, which would start another API.

const APP = fileURLToPath(new URL('../../scripts/app', import.meta.url))

interface Said {
  stdout: string
  stderr: string
  exit: number
}

class App {
  readonly state: string
  constructor(state: string) {
    this.state = state
  }

  /** Runs a command, whatever comes of it. */
  try(...args: string[]): Promise<Said> {
    return new Promise((resolve) => {
      const env = { ...process.env, MINKE_APP_CLI_STATE: join(this.state, 'state') }
      const child = execFile(APP, args, { env, cwd: this.state }, (_, stdout, stderr) =>
        resolve({ stdout, stderr, exit: child.exitCode ?? -1 })
      )
    })
  }

  /** Runs a command that has to work, and returns what it prints. */
  async do(...args: string[]): Promise<string> {
    const said = await this.try(...args)
    expect(said, args.join(' ')).toMatchObject({ exit: 0 })
    return said.stdout.trim()
  }

  /** The ref of the first line in a new snapshot that has the text. */
  async ref(text: string): Promise<string> {
    const lines = (await this.do('snapshot')).split('\n')
    const found = lines.find((line) => line.includes(text))?.match(/\[ref=(\w+)\]/)?.[1]
    expect(found, text).toBeDefined()
    return found!
  }

  get pid(): number {
    return JSON.parse(readFileSync(join(this.state, 'state/process.json'), 'utf8')).pid
  }
}

const test = base.extend<{ app: App }>({
  // Playwright reads the names of the fixtures that a fixture needs from this pattern.
  // eslint-disable-next-line no-empty-pattern
  app: async ({}, use) => {
    const app = new App(await mkdtemp(join(tmpdir(), 'minke-app-cli-')))
    await use(app)
    await app.try('down')
    await rm(app.state, { recursive: true, force: true })
  }
})

const isAlive = (pid: number) => {
  try {
    return process.kill(pid, 0)
  } catch {
    return false
  }
}

const childrenOf = (pid: number) =>
  execFileSync('pgrep', ['-P', String(pid)], { encoding: 'utf8' })
    .trim()
    .split('\n')
    .map(Number)

test('an agent uses the page and the API', async ({ app }) => {
  expect(await app.try('snapshot')).toMatchObject({ exit: 1, stderr: /app up/ })
  // Two at once share one copy.
  const [first, second] = await Promise.all([app.do('up'), app.do('up')])
  expect([first, second].filter((said) => said.startsWith('already running'))).toHaveLength(1)

  const repository = await app.do('repository', 'demo')
  await app.do('choose-folder', repository)
  expect(await app.do('click', await app.ref('Project:'))).toContain('button "Project: ')
  await app.do('click', await app.ref('Open Folder'))
  await app.do('wait', 'Project: demo')
  await app.do('fill', await app.ref('"Worktree name"'), 'first')
  await app.do('fill', await app.ref('"Message Claude"'), 'say hello', '--submit')
  await app.do('wait', 'Idle')

  const { sessions } = JSON.parse(await app.do('api', 'GET', '/api/v1/sessions'))
  expect(sessions).toMatchObject([{ name: 'first' }])
  const refused = await app.try('api', 'POST', '/api/v1/projects', '{}')
  expect(refused).toMatchObject({ exit: 1, stderr: /^422 / })
  expect(JSON.parse(refused.stdout)).toMatchObject({ status: 422 })

  // The data is still there after the API has been built again.
  await app.do('restart')
  await app.do('wait', 'hello')
  expect(await app.do('api', 'GET', '/api/v1/sessions')).toContain('"first"')

  await app.do('screenshot', 'page.png')
  expect(readFileSync(join(app.state, 'page.png')).subarray(1, 4).toString()).toBe('PNG')
})

test('a ref that is old is refused', async ({ app }) => {
  await app.do('up')
  const settings = await app.ref('"Settings"')
  await app.do('click', settings)
  await app.do('wait', 'Colors')
  // Behind the dialog. It is refused at once, and not after the time for a click.
  expect(await app.try('click', settings)).toMatchObject({ exit: 1, stderr: /not on the page/ })
  await app.do('press', 'Escape')
  await app.do('click', settings)
  await app.do('press', 'Escape')

  await writeFile(join(app.state, 'reload.ts'), 'export default ({ page }) => page.reload()')
  await app.try('run', 'reload.ts')
  expect(await app.try('click', settings)).toMatchObject({ exit: 1, stderr: /Run "app snapshot"/ })
})

test('a script is recorded, and its failure is explained', async ({ app }) => {
  await app.do('up')
  await writeFile(
    join(app.state, 'flow.ts'),
    `export default async function ({ page, chapter }: any) {
  await chapter('Settings')
  await page.getByRole('button', { name: 'Settings' }).click()
  await page.evaluate(() => void setTimeout(() => { throw new Error('from the page') }))
  return await page.getByRole('dialog').count()
}`
  )
  const said = await app.try('run', 'flow.ts', '--record', 'flow.webm')
  expect(said).toMatchObject({
    exit: 0,
    stdout: /^1\n.*flow\.webm \(\d/,
    stderr: /page error: .*from the page/
  })
  const frames = (await app.do('frames', 'flow.webm', '--count', '2')).split('\n')
  expect(frames).toHaveLength(2)
  for (const frame of frames) expect(existsSync(frame)).toBe(true)

  // Edited, it is read again.
  await writeFile(join(app.state, 'flow.ts'), `export default () => {\n  throw new Error('oh')\n}`)
  const failed = await app.try('run', 'flow.ts')
  expect(failed).toMatchObject({ exit: 1, stderr: /oh\nat .*flow\.ts:2/ })
  expect(failed.stderr).toMatch(/screenshot: .*\.png/)
})

test('nothing is left behind', async ({ app }) => {
  await app.do('up')
  const killed = app.pid
  const children = childrenOf(killed)
  expect(children.length).toBeGreaterThan(1)
  process.kill(killed, 'SIGKILL')
  await expect.poll(() => children.filter(isAlive)).toEqual([])
  expect(await app.try('status')).toMatchObject({ exit: 1 })

  await app.do('up')
  const { pid } = app
  const others = childrenOf(pid)
  await app.do('record', 'start')
  expect(await app.do('down')).toContain('the recording was stopped')
  await expect.poll(() => [pid, ...others].filter(isAlive)).toEqual([])
  expect(existsSync(join(app.state, 'state/data'))).toBe(false)
  expect(await app.do('down')).toBe('not running')
})
