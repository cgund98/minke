import { webkit, devices, type Browser, type BrowserContext, type Page } from '@playwright/test'
import { existsSync, readFileSync } from 'node:fs'
import { mkdir, rename, rm } from 'node:fs/promises'
import { join } from 'node:path'
import { createServer, type ViteDevServer } from 'vite'
import { buildApi } from '../e2e/build-api.ts'
import { Shell } from '../e2e/shell.ts'
import type { ApiAddress } from '../src/infra/shell.ts'
import { FRONTEND, STACK, STATE } from './places.ts'
import type { Problems } from './problems.ts'
import { Recording } from './recording.ts'

const PROGRAM = join(STATE, 'minke-api')
const DATA = join(STATE, 'data')

interface Options {
  headed: boolean
  /** Use the copy that "make up" runs, and start only a browser. */
  attach: boolean
}

/** A running copy of Minke, with a browser that shows it. */
export class AppCopy {
  readonly recording = new Recording()
  readonly attached: boolean
  /** What the refs of the last snapshot stand for. */
  refs = new Map<string, string>()
  readonly #problems: Problems
  #origin = ''
  #vite?: ViteDevServer
  #browser?: Browser
  #context?: BrowserContext
  #page?: Page
  #pageCrashed = false
  #shell?: Shell

  private constructor(problems: Problems, attached: boolean) {
    this.#problems = problems
    this.attached = attached
  }

  static async start(problems: Problems, { headed, attach }: Options): Promise<AppCopy> {
    const copy = new AppCopy(problems, attach)
    try {
      if (attach) copy.#origin = await originOfStack()
      else {
        // What a process left that was killed. Nobody uses it: there is only one process.
        await rm(DATA, { recursive: true, force: true })
        await mkdir(STATE, { recursive: true })
        await buildApi(PROGRAM)
        await copy.#serveUi()
      }
      // Without the handlers, the process itself decides what a signal does.
      const signals = { handleSIGINT: false, handleSIGTERM: false, handleSIGHUP: false }
      copy.#browser = await webkit.launch({ headless: !headed, ...signals })
      copy.#context = await copy.#browser.newContext({
        ...devices['Desktop Safari'],
        viewport: { width: 1280, height: 820 },
        baseURL: copy.#origin
      })
      await copy.page()
      return copy
    } catch (error) {
      await copy.close().catch(() => {})
      throw error
    }
  }

  get origin(): string {
    return this.#origin
  }

  get logFile(): string {
    return this.#shell ? join(this.#shell.dir, 'api.log') : join(STACK, 'api.log')
  }

  /** The folder for repositories to try things with. */
  get repositories(): string {
    return join(this.shell.dir, 'repositories')
  }

  /** What stands in for the Tauri shell. */
  get shell(): Shell {
    if (!this.#shell)
      throw new Error('This needs a copy of its own: the one of "make up" runs without a shell.')
    return this.#shell
  }

  /** Where the API is, and its token, which nobody may print. */
  async address(): Promise<ApiAddress> {
    return this.#shell ? this.#shell.connection() : { origin: this.#origin, token: null }
  }

  /** The page. A new one, if the last was closed or has crashed. */
  async page(): Promise<Page> {
    if (this.#page && !this.#page.isClosed() && !this.#pageCrashed) return this.#page
    await this.#page?.close()
    this.#pageCrashed = false
    this.refs.clear()
    const page = await this.#context!.newPage()
    this.#page = page
    this.#problems.watchPage(page)
    page.on('crash', () => (this.#pageCrashed = true))
    if (this.#shell) await this.#shell.usePage(page)
    else if (!this.attached) {
      this.#shell = await Shell.open(page, this.#origin, {
        dir: DATA,
        program: PROGRAM,
        onLogLine: (line) => this.#problems.watchLogLine(line)
      })
      this.#shell.start()
    }
    await page.goto('/')
    await this.#untilStarted(page)
    return page
  }

  /** Builds the API again. If that fails, the old one goes on. */
  async restartApi(): Promise<void> {
    const { shell } = this
    await buildApi(`${PROGRAM}.new`)
    const page = await this.page()
    // Only a page that has gone does not complain that the API is away.
    const address = page.url()
    await page.goto('about:blank')
    await shell.restart(() => rename(`${PROGRAM}.new`, PROGRAM))
    await shell.connection()
    await page.goto(address)
    await this.#untilStarted(page)
  }

  async close(): Promise<void> {
    const steps = [
      async () => {
        if (this.recording.file) await this.recording.stop()
      },
      () => this.#browser?.close(),
      () => this.#shell?.close(),
      () => this.#vite?.close()
    ]
    const errors: unknown[] = []
    for (const step of steps) {
      try {
        await step()
      } catch (error) {
        errors.push(error)
      }
    }
    if (errors.length) throw errors[0]
  }

  async #serveUi(): Promise<void> {
    this.#vite = await createServer({
      root: FRONTEND,
      configFile: join(FRONTEND, 'vite.config.ts'),
      // Of its own, because "make up" and the tests can run at the same time.
      cacheDir: join(STATE, 'vite'),
      server: { host: '127.0.0.1', port: 0, strictPort: false },
      logLevel: 'warn'
    })
    await this.#vite.listen()
    this.#origin = new URL(this.#vite.resolvedUrls!.local[0]!).origin
  }

  async #untilStarted(page: Page): Promise<void> {
    const started = page.getByRole('navigation', { name: 'Sessions' })
    await started.or(page.getByRole('alert')).first().waitFor()
  }
}

async function originOfStack(): Promise<string> {
  const file = join(STACK, 'env')
  const origin = existsSync(file) && /^WEB_URL=(.+)$/m.exec(readFileSync(file, 'utf8'))?.[1]
  const answer = origin && (await fetch(`${origin}/api/v1/health`).catch(() => undefined))
  if (!answer || !answer.ok) throw new Error('No copy to attach to. Start it with "make up".')
  return origin
}
