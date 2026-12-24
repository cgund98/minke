import { closeSync, openSync, rmSync, statSync } from 'node:fs'
import { createServer, type Server, type Socket } from 'node:net'
import { stripVTControlCharacters } from 'node:util'
import { COMMANDS, UsageError, type Request } from './arguments.ts'
import type { Problems } from './problems.ts'
import { line, readLines, type Answer } from './protocol.ts'

export interface Output {
  /** Prints a line of the result. */
  say(text: string): void
  /** Prints something beside the result, to stderr. */
  note(text: string): void
  /** Writes a part of the result as it is. */
  write(bytes: Uint8Array): void
  /** Ends when whoever asked has gone. */
  signal: AbortSignal
}

/** Runs one command. It fails by throwing. */
export type Handler = (request: Request, output: Output) => Promise<void>

/** The part of the process behind the commands that takes requests from a socket, and lets those that share the page wait for each other. */
export class Background {
  #server?: Server
  #queue: Promise<void> = Promise.resolve()
  #running = 0
  #idle?: NodeJS.Timeout
  #stopping = false
  #stopped?: Promise<void>
  readonly #handle: Handler
  readonly #problems: Problems
  readonly #idleTime: number
  /** Ends the process, when it has been idle for long. */
  readonly #onIdle: () => void

  constructor(handle: Handler, problems: Problems, idleTime: number, onIdle: () => void) {
    this.#handle = handle
    this.#problems = problems
    this.#idleTime = idleTime
    this.#onIdle = onIdle
  }

  async listen(socket: string): Promise<void> {
    this.#server = createServer((connection) => void this.#answer(connection))
    await new Promise<void>((resolve, reject) => {
      this.#server!.once('error', reject)
      this.#server!.listen(socket, resolve)
    })
    this.#waitForWork()
  }

  /** Takes no more commands, and refuses those that wait. Resolves when all have their answer. */
  stop(): Promise<void> {
    this.#stopping = true
    clearTimeout(this.#idle)
    this.#stopped ??= new Promise((resolve) => {
      if (this.#server) this.#server.close(() => resolve())
      else resolve()
    })
    return this.#stopped
  }

  async #answer(connection: Socket): Promise<void> {
    const gone = new AbortController()
    connection.on('error', () => {})
    connection.on('close', () => gone.abort())
    const send = (answer: Answer) => {
      if (connection.writable) connection.write(line(answer))
    }
    let request: Request | undefined
    try {
      for await (const message of readLines(connection.iterator({ destroyOnReturn: false }))) {
        request = message as Request
        break
      }
    } catch {
      connection.destroy()
    }
    if (!request) return // Somebody only looked whether anyone answers.
    connection.resume() // Only a socket that is read notices that the other side has gone.

    this.#running++
    clearTimeout(this.#idle)
    const run = () => this.#run(request, send, gone.signal)
    let exit: number
    if (COMMANDS[request.command]?.alongside) exit = await run()
    else {
      const turn = this.#queue.then(run)
      this.#queue = turn.then(() => {})
      exit = await turn
    }
    send({ exit })
    connection.end()
    this.#running--
    this.#waitForWork()
  }

  async #run(
    request: Request,
    send: (answer: Answer) => void,
    signal: AbortSignal
  ): Promise<number> {
    const write = (to: 'stdout' | 'stderr', bytes: Uint8Array | string) =>
      send({ to, base64: Buffer.from(bytes).toString('base64') })
    if (this.#stopping) {
      write('stderr', 'The copy has been stopped.\n')
      return 1
    }
    if (signal.aborted) return 1 // It waited, and was given up.

    const { alongside } = COMMANDS[request.command] ?? {}
    // The problems of a command come before its result, so this keeps the result until they are known.
    const result: string[] = []
    const problems = async () => {
      if (!alongside) await this.#problems.settle()
      for (const problem of this.#problems.take()) write('stderr', `${problem}\n`)
    }
    try {
      if (alongside) await problems()
      await this.#handle(request, {
        say: (text) => (alongside ? write('stdout', `${text}\n`) : result.push(`${text}\n`)),
        note: (text) => write('stderr', `${text}\n`),
        write: (bytes) => write('stdout', bytes),
        signal
      })
      await problems()
      for (const text of result) write('stdout', text)
      return 0
    } catch (error) {
      await problems()
      for (const text of result) write('stdout', text)
      write('stderr', `${sentence(error)}\n`)
      return error instanceof UsageError ? 2 : 1
    }
  }

  #waitForWork(): void {
    if (this.#running > 0 || this.#stopping) return
    clearTimeout(this.#idle)
    this.#idle = setTimeout(this.#onIdle, this.#idleTime)
  }
}

export function sentence(error: unknown): string {
  return stripVTControlCharacters(error instanceof Error ? error.message : String(error))
}

/** Runs something that two processes must not do at once. The file of one that died is ignored. */
export async function withLock<T>(file: string, action: () => Promise<T>): Promise<T> {
  for (;;) {
    try {
      closeSync(openSync(file, 'wx'))
      break
    } catch (error) {
      if ((error as NodeJS.ErrnoException).code !== 'EEXIST') throw error
      const age = Date.now() - (statSync(file, { throwIfNoEntry: false })?.mtimeMs ?? Date.now())
      if (age > 10_000) rmSync(file, { force: true })
      else await new Promise((resolve) => setTimeout(resolve, 50))
    }
  }
  try {
    return await action()
  } finally {
    rmSync(file, { force: true })
  }
}
