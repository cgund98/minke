import type { Page } from '@playwright/test'
import { spawn, type ChildProcess } from 'node:child_process'
import { randomBytes } from 'node:crypto'
import { once } from 'node:events'
import { mkdir, mkdtemp, rm, writeFile } from 'node:fs/promises'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { createInterface } from 'node:readline'
import { fileURLToPath } from 'node:url'
import { API_BINARY } from './build-api.ts'

const FAKE_GH = fileURLToPath(new URL('fake-gh.mjs', import.meta.url))

interface Connection {
  origin: string
  token: string
}

interface ShellOptions {
  /** The folder for everything of the API. It is deleted at the end. Without one, a temporary folder. */
  dir?: string
  /** The API to run. */
  program?: string
  /** Gets each line of the API's log. */
  onLogLine?: (line: string) => void
}

/**
 * Stands in for the Tauri shell, which Playwright cannot drive. The app CLI in app-cli/ uses it too,
 * and loads it with plain Node, which cannot compile syntax that only TypeScript has. It runs the real
 * minke-api with the real handshake and token, and answers the page's Tauri
 * calls. It has to behave like src-tauri/src/sidecar.rs and quitting.rs: change them together.
 */
export class Shell {
  /** Everything the API wrote to stderr, for the report of a failed test. */
  log = ''
  /** Whether the API finds an agent, from its next start on. */
  agentInstalled = true
  /** What the person chooses in the system's folder picker, one after another. Then they cancel. */
  readonly foldersToChoose: string[] = []
  /** The file with the person's defaults for sandboxes: without Docker, tests use this computer. */
  readonly sandboxDefaults: string
  /** In place of the person's own, which is used when none is named. */
  readonly claudeToken: string
  /** The apps that can open a worktree. */
  apps = ['zed', 'finder']
  /** Why opening something in one of them fails. */
  cannotOpen = ''
  /** What was opened in other apps: the arguments of the commands. */
  readonly opened: unknown[] = []
  /** The pages that were opened in the person's browser. */
  readonly openedPages: string[] = []
  /** Whether the app has quit. The API goes on, so that a test can still ask it. */
  hasQuit = false
  #askedToQuit = false
  #process?: ChildProcess
  #connection: Promise<Connection> = Promise.reject(new Error('not started'))
  #failNextStart = false

  readonly #origin: string
  readonly #program: string
  readonly #onLogLine?: (line: string) => void
  /** The folder for everything of the API. */
  readonly dir: string
  #page!: Page

  private constructor(origin: string, dir: string, options: ShellOptions) {
    this.#origin = origin
    this.dir = dir
    this.#program = options.program ?? API_BINARY
    this.#onLogLine = options.onLogLine
    this.#connection.catch(() => {})
    this.sandboxDefaults = join(dir, 'sandbox.toml')
    this.claudeToken = join(dir, 'claude-token')
  }

  static async open(page: Page, origin: string, options: ShellOptions = {}): Promise<Shell> {
    if (options.dir) await mkdir(options.dir, { recursive: true })
    const dir = options.dir ?? (await mkdtemp(join(tmpdir(), 'minke-e2e-')))
    const shell = new Shell(origin, dir, options)
    await writeFile(shell.sandboxDefaults, 'runtime = "host"\n')
    await writeFile(shell.claudeToken, 'made-up')
    await shell.usePage(page)
    return shell
  }

  /** Makes a page, which has not loaded anything yet, the window of the shell. */
  async usePage(page: Page): Promise<void> {
    this.#page = page
    await page.exposeFunction('__minkeShell', (command: string, args: unknown) =>
      this.#invoke(command, args)
    )
    await page.addInitScript(installTauri)
  }

  /** Where the API is, once it is ready, and what it asks for. */
  connection(): Promise<Connection> {
    return this.#connection
  }

  /** What the fake GitHub has. Without the file, nobody is signed in. See github.ts. */
  get gitHubFile(): string {
    return join(this.dir, 'github.json')
  }

  /**
   * Starts the API over in a way that fails for a real reason: a log folder that
   * cannot exist. The start after that one works.
   */
  async failToStart(): Promise<void> {
    await this.#stop()
    this.#failNextStart = true
    this.start()
  }

  /** Starts the API over with the same files, after a change that is made while it is stopped. */
  async restart(change: () => Promise<void>): Promise<void> {
    try {
      await this.#stop()
      await change()
    } finally {
      this.start()
    }
  }

  /** Ends the API the way a crash does. */
  async crashApi(): Promise<void> {
    const process = this.#process!
    const exited = once(process, 'exit')
    process.kill('SIGKILL')
    await exited
  }

  /** The person closes the window, or chooses Quit. */
  async requestQuit(): Promise<void> {
    if (this.#askedToQuit) {
      this.hasQuit = true
      return
    }
    this.#askedToQuit = true
    await this.#emit('quit-requested', null)
  }

  start(): void {
    this.#connection = this.#start()
    // The page may ask later. Until then a failure is nobody's.
    this.#connection.catch(() => {})
  }

  async close(): Promise<void> {
    try {
      await this.#stop()
    } finally {
      await rm(this.dir, { recursive: true, force: true })
    }
  }

  async #stop(): Promise<void> {
    const process = this.#process
    this.#process = undefined
    if (!process || process.exitCode !== null || process.signalCode !== null) return
    const exited = once(process, 'exit')
    process.stdin!.write('{"event":"shutdown"}\n')
    const timer = setTimeout(() => process.kill('SIGKILL'), 10_000)
    const [code] = await exited
    clearTimeout(timer)
    if (code !== 0)
      throw new Error(
        `minke-api did not stop cleanly (exit code ${code}):\n${this.log.split('\n').slice(-12).join('\n')}`
      )
  }

  async #start(): Promise<Connection> {
    const token = randomBytes(32).toString('hex')
    const log = this.#failNextStart ? '/dev/null/minke/api.log' : join(this.dir, 'api.log')
    this.#failNextStart = false

    const child = spawn(
      this.#program,
      ['--allow-origin', this.#origin, '--log-file', log, '--app-path', this.dir],
      {
        env: {
          ...process.env,
          MINKE_CLAUDE_TOKEN_FILE: this.claudeToken,
          MINKE_FAKE_AGENT: this.agentInstalled ? '' : 'not_installed',
          // Never the person's own, which is signed in.
          MINKE_GH_COMMAND: FAKE_GH,
          MINKE_FAKE_GH: this.gitHubFile,
          SHELL: '/bin/sh', // The person's own would read their own files.
          PS1: '$ ',
          DOCKER_HOST: 'unix:///minke-test/none.sock', // No test touches the person's containers.
          MINKE_MICROSANDBOX_HOME: '/minke-test/none' // Nor the VMs.
        }
      }
    )
    this.#process = child
    let lastLine = ''
    createInterface(child.stderr).on('line', (line) => {
      this.log += `${line}\n`
      lastLine = line
      this.#onLogLine?.(line)
    })
    // A process that fails at once closes stdin before it has read the token.
    child.stdin.on('error', () => {})
    child.stdin.write(`${JSON.stringify({ token })}\n`)

    let ready = false
    // "close" comes after "exit", when the last line has been read too.
    const closed = once(child, 'close').then(async () => {
      const error = lastLine.match(/^minke-api: (.*)$/)?.[1]
      const what = ready ? 'The local API stopped' : 'The local API could not start'
      const reason = error ? `${what}: ${error}` : `${what}.`
      if (this.#process === child) {
        this.#process = undefined
        this.#connection = Promise.reject(reason)
        this.#connection.catch(() => {})
        await this.#emit('api-stopped', reason)
      }
      throw reason
    })
    closed.catch(() => {})

    const line = once(createInterface(child.stdout), 'line').then(([text]) => {
      ready = true
      return { origin: `http://${JSON.parse(text as string).addr}`, token }
    })
    return Promise.race([line, closed])
  }

  async #invoke(command: string, args: unknown): Promise<{ value?: unknown; error?: string }> {
    switch (command) {
      case 'api_connection':
        return this.#connection.then(
          (value) => ({ value }),
          (error) => ({ error: String(error) })
        )
      case 'restart_api':
        if (!this.#process) this.start()
        return {}
      case 'choose_folder':
        return { value: this.foldersToChoose.shift() ?? null }
      case 'installed_apps':
        return { value: this.apps }
      case 'open_in':
        if (this.cannotOpen) return { error: this.cannotOpen }
        this.opened.push(args)
        return {}
      case 'show_in_finder':
      case 'open_server':
        this.opened.push(args)
        return {}
      case 'open_in_browser':
        this.openedPages.push((args as { url: string }).url)
        return {}
      case 'quit':
        this.hasQuit = true
        return {}
      case 'stay':
        this.#askedToQuit = false
        return {}
      default:
        return { error: `e2e/shell.ts does not know the command ${command}` }
    }
  }

  async #emit(event: string, payload: unknown): Promise<void> {
    await this.#page
      .evaluate(([name, value]) => window.__minkeEmit?.(name as string, value), [event, payload])
      .catch(() => {}) // The page has closed or is loading.
  }
}

declare global {
  interface Window {
    __minkeShell(command: string, args: unknown): Promise<{ value?: unknown; error?: string }>
    __minkeEmit?(event: string, payload: unknown): void
  }
}

/** Runs in the page. It must not use anything outside itself. */
function installTauri(): void {
  const callbacks = new Map<number, (data: unknown) => void>()
  const listeners: { event: string; handler: number }[] = []
  let nextId = 1

  Object.assign(window, {
    isTauri: true,
    __TAURI_INTERNALS__: {
      transformCallback(callback: (data: unknown) => void) {
        callbacks.set(nextId, callback)
        return nextId++
      },
      async invoke(command: string, args: { event: string; handler: number }) {
        if (command === 'plugin:event|listen') return listeners.push(args)
        const { value, error } = await window.__minkeShell(command, args)
        // Tauri rejects with the command's error itself, not with an Error.
        if (error !== undefined) throw error
        return value
      }
    },
    __minkeEmit(event: string, payload: unknown) {
      listeners.forEach((listener, id) => {
        if (listener.event === event) callbacks.get(listener.handler)?.({ event, id, payload })
      })
    }
  })
}
