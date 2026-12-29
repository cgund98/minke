import { mkdir, rm, writeFile } from 'node:fs/promises'
import { join } from 'node:path'
import type { Locator, Page } from '@playwright/test'
import { expect, expectIdle, startedWith, test } from './projects'
import type { Shell } from './shell'

// Files of a real worktree. The test plays the agent and the editor.

const sidebar = (page: Page) => page.getByRole('complementary')
const lines = (count: number) =>
  Array.from({ length: count }, (_, index) => `const line${index + 1} = 0\n`).join('')

/** Starts a session in which Claude says something, and returns what writes in its worktree. */
async function start(page: Page, shell: Shell, repository: string, said: string) {
  const { chat } = await startedWith(page, shell, repository, `say ${said}`)
  await expectIdle(page, 'first')
  const worktree = join(repository, '.minke', 'worktrees', 'first')
  const write = async (path: string, text: string) => {
    await mkdir(join(worktree, path, '..'), { recursive: true })
    await writeFile(join(worktree, path), text)
  }
  return { chat, worktree, write }
}

test('opens a file that Claude links to, and follows it', async ({ page, shell, repository }) => {
  const said = 'See [the guide](docs/guide.md) and [this](50%.md).'
  const { chat, worktree, write } = await start(page, shell, repository, said)
  await chat.getByRole('link', { name: 'the guide' }).click()
  await expect(page.getByRole('tab', { name: 'guide.md' })).toBeFocused()
  await expect(sidebar(page)).toContainText('This file is not in the worktree.')

  await write('docs/guide.md', '# Guide\n\n- one\n  - nested\n\nBack to [the code](../src/a.ts).\n')
  await expect(sidebar(page).getByRole('heading', { name: 'Guide' })).toBeVisible()
  await expect(sidebar(page).getByRole('list').getByRole('list').getByText('nested')).toBeVisible()
  await write('docs/guide.md', '# Second guide\n\nBack to [the code](../src/a.ts).\n')
  await expect(sidebar(page).getByRole('heading', { name: 'Second guide' })).toBeVisible()
  await sidebar(page).getByRole('radio', { name: 'Source' }).click()
  await expect(sidebar(page).getByText('# Second guide')).toBeVisible()
  await sidebar(page).getByRole('radio', { name: 'Rendered' }).click()

  await write('src/a.ts', 'export const a = 1\n')
  await sidebar(page).getByRole('link', { name: 'the code' }).click()
  await expect(sidebar(page).getByText('export const a = 1')).toBeVisible()
  await rm(join(worktree, 'src', 'a.ts'))
  await expect(sidebar(page)).toContainText('This file is not in the worktree.')
})

test('opens a path at its line, and keeps the place when the file changes', async ({
  page,
  shell,
  repository
}) => {
  const { chat, write } = await start(page, shell, repository, 'Look at `src/a.ts:300`.')
  await write('src/a.ts', lines(400))
  await chat.getByRole('link', { name: 'src/a.ts:300' }).click()
  const line = (number: number) =>
    sidebar(page).getByText(`const line${number} = 0`, { exact: true })
  await expect(line(300)).toBeInViewport()
  await expect(line(290)).not.toBeInViewport()

  await write('src/a.ts', lines(400).replace('line301 = 0', 'line301 = 1'))
  await expect(sidebar(page).getByText('const line301 = 1', { exact: true })).toBeInViewport()
  await expect(line(300)).toBeInViewport()

  // The window still has the text from before.
  await write('src/a.ts', 'short\n')
  await expect(sidebar(page).getByText('short')).toBeVisible()
  await write('src/a.ts', lines(400))
  await chat.getByRole('link', { name: 'src/a.ts:300' }).click()
  await expect(line(300)).toBeInViewport()
})

test('reads a file only while its tab is in front', async ({ page, shell, repository }) => {
  const { chat, write } = await start(page, shell, repository, '`src/a.ts` and `src/b.ts`')
  await write('src/a.ts', 'first a\n')
  await write('src/b.ts', 'first b\n')
  await chat.getByRole('link', { name: 'src/a.ts' }).click()
  await expect(sidebar(page).getByText('first a')).toBeVisible()
  await chat.getByRole('link', { name: 'src/b.ts' }).click()
  await expect(sidebar(page).getByText('first b')).toBeVisible()

  const asked: string[] = []
  page.on('request', (request) => {
    const url = new URL(request.url())
    if (url.pathname.endsWith('/files/content')) asked.push(url.searchParams.get('path')!)
  })
  await expect.poll(() => asked.length, { timeout: 15_000 }).toBeGreaterThan(2)
  expect(new Set(asked)).toEqual(new Set(['src/b.ts']))
})

test('lists the files that Git does not ignore, folder by folder', async ({
  page,
  shell,
  repository
}) => {
  const { write } = await start(page, shell, repository, 'hi')
  await write('.gitignore', '*.log\n')
  await write('src/deep/a.ts', 'deep a\n')
  await write('src/a.log', 'log')
  await page.getByRole('button', { name: 'Show sidebar' }).click()
  await sidebar(page).getByRole('button', { name: 'Files' }).click()
  await sidebar(page).getByRole('button', { name: 'src' }).click()
  await sidebar(page).getByRole('button', { name: 'deep' }).click()
  await expect(sidebar(page).getByRole('button', { name: /^a\.ts/ })).toBeVisible()
  await expect(sidebar(page).getByRole('button', { name: 'a.log' })).toHaveCount(0)

  // Minke looks again when the person comes back to its window.
  await write('src/deep/b.ts', 'deep b\n')
  await page.evaluate(() => window.dispatchEvent(new Event('focus')))
  await sidebar(page)
    .getByRole('button', { name: /^b\.ts/ })
    .click()
  await expect(page.getByRole('tab', { name: 'b.ts' })).toBeFocused()
  await expect(sidebar(page).getByText('deep b')).toBeVisible()
})

test('colors code in a file and in the chat', async ({ page, shell, repository }) => {
  const { chat, write } = await start(page, shell, repository, 'See `src/a.go`')
  await page
    .getByRole('textbox', { name: 'Message Claude' })
    .fill('say This:\n\n```go\nvar one = 1\n```')
  await page.keyboard.press('Enter')
  /** Only a part with a look of its own is an element, and then it has another color. */
  const expectColored = async (part: Locator) => {
    await expect(part).toBeVisible()
    const color = (element: Locator) =>
      element.evaluate((node: HTMLElement) => getComputedStyle(node).color)
    expect(await color(part)).not.toBe(await color(part.locator('..')))
  }
  await expectColored(chat.locator('pre').getByText('var', { exact: true }))

  await write('src/a.go', 'package main\n\n/* This\n   goes on */\nfunc main() {}\n')
  await chat.getByRole('link', { name: 'src/a.go' }).click()
  await expectColored(sidebar(page).getByText('func', { exact: true }))
  await expectColored(sidebar(page).locator('span', { hasText: /^\s*goes on \*\/$/ }))

  await write('src/a.go', 'package main\n\nfunc main() { return }\n')
  await expectColored(sidebar(page).getByText('return', { exact: true }))
})

test('draws a Mermaid diagram as an image, and nothing in it is live', async ({
  page,
  shell,
  repository
}) => {
  const requests: string[] = []
  page.on('request', (request) => requests.push(request.url()))
  // The label of the diagram below is an image that fails to load. If it were in the page, this
  // would run.
  const dialogs: string[] = []
  page.on('dialog', (dialog) => {
    dialogs.push(dialog.message())
    void dialog.dismiss()
  })
  const { chat, write } = await start(page, shell, repository, 'See [plain](docs/plain.md).')
  await write('docs/plain.md', '# Plain\n\nNo diagram here.\n')
  await chat.getByRole('link', { name: 'plain' }).click()
  await expect(sidebar(page).getByRole('heading', { name: 'Plain' })).toBeVisible()
  const scripts = () => requests.filter((url) => url.endsWith('.js')).length
  const before = scripts()

  const diagram = [
    '```mermaid',
    'flowchart TD',
    '  A[Start] --> B["<img src=x onerror=alert(1)>End"]',
    '  click A "javascript:alert(1)" "x"',
    '```'
  ].join('\n')
  await write('docs/flow.md', `# Flow\n\n${diagram}\n\n\`\`\`mermaid\ngraph TD\n  A--\n\`\`\`\n`)
  await write('docs/plain.md', 'Go to [the flow](flow.md).\n')
  await sidebar(page).getByRole('link', { name: 'the flow' }).click()

  const image = sidebar(page).getByRole('img', { name: 'Diagram' })
  await expect(image).toBeVisible()
  await expect(image).toHaveAttribute('src', /^blob:/)
  // The picture is all there is: no part of the drawing is in the page, so none can run or link.
  await expect(sidebar(page).locator('.figure .image :is(svg, a, [onerror])')).toHaveCount(0)
  await expect(sidebar(page).locator('.figure img')).toHaveCount(1)
  expect(await image.evaluate((img: HTMLImageElement) => img.naturalWidth)).toBeGreaterThan(0)

  // The second one cannot be read: its source shows, and the error with it.
  await expect(sidebar(page).getByRole('region', { name: 'Diagram source' })).toBeVisible()
  await expect(sidebar(page).getByRole('status')).toBeVisible()

  await sidebar(page).getByRole('button', { name: 'Show source' }).first().click()
  await expect(sidebar(page).getByText('flowchart TD')).toBeVisible()
  expect(dialogs).toEqual([])
  expect(requests.filter((url) => /\/x($|\?)/.test(url))).toEqual([])
  // Mermaid comes in its own files, when the first diagram needs it.
  expect(scripts()).toBeGreaterThan(before)
})
