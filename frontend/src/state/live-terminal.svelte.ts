import type { ApiClient } from '../api/client'
import { readFrames, type Schemas } from '../api/events'
import { answerOf, type Answer } from '../api/request'

type Size = Schemas['TerminalSize']
type Ended = Schemas['TerminalEnded']

/** How long to wait before the next try after the connection was lost. */
export const RETRY_MS = 1_000
/** How many bytes are drawn before the API hears of it. It stops for a window that is 256 KB behind. */
const REPORT_BYTES = 64 * 1024
/** The API takes 1 MB at once, and Base64 is a third longer than what it holds. */
const INPUT_BYTES = 512 * 1024
const CTRL_C = 3

/** What draws a terminal. */
export interface Screen {
  readonly size: Size
  /** Removes everything, also what is still to be drawn, and forgets every mode that a program has set. */
  clear: () => void
  /** Draws bytes after those before, and calls back when they are on the screen. */
  draw: (bytes: Uint8Array, done: () => void) => void
}

/** Input for one request. `continues` one that was cut, such as a large paste. */
interface Typed {
  readonly bytes: Uint8Array
  readonly continues: boolean
}

interface Host {
  readonly client: ApiClient
  readonly sessionId: string
}

/** One terminal of a live session. The API keeps its output while no window shows it. */
export class LiveTerminal {
  readonly id: string
  /** The shell it shows, also once that has ended. */
  shellId = $state.raw<string>()
  /** How the shell ended. */
  ended = $state.raw<Ended>()
  /** Why no shell could be started. */
  problem = $state('')
  /** The connection is lost. It is tried again by itself. */
  lost = $state(false)
  /** The program does not read what is typed, so some of it was dropped. */
  unread = $state(false)
  readonly #host: Host
  /** Whether the API may know this terminal. */
  #opened: boolean
  /** The next shell is a new one, so it has no old output, and typing does not wait for it. */
  #startsNew: boolean
  #opening?: Promise<unknown>
  /** What comes from the keyboard goes to the shell. Not while old output is drawn: a program's old
      question would get a new answer. */
  #listens = false
  #typed: Typed[] = []
  #sending = false
  #size?: Size
  /** Changes with each connection. What an earlier one still draws counts for nothing. */
  #connection = {}
  #resizing = false

  constructor(id: string, host: Host, opened = false) {
    this.id = id
    this.#host = host
    this.#opened = opened
    this.#startsNew = !opened
  }

  /** Lets the next `show` start a new shell, or connect again to one that goes on. */
  renew(): void {
    if (this.ended?.reason !== 'taken_over') {
      this.shellId = undefined
      this.#startsNew = true
    }
    this.ended = undefined
    this.problem = ''
    this.unread = false
  }

  /** Draws the shell until the returned function is called. Starts one if there is none. */
  show(screen: Screen): () => void {
    const stopped = new AbortController()
    void this.#show(screen, stopped.signal)
    return () => {
      stopped.abort()
      this.#listens = false
      this.#typed = []
    }
  }

  async #show(screen: Screen, signal: AbortSignal): Promise<void> {
    this.lost = false
    if (this.ended?.reason === 'taken_over') this.ended = undefined // It is this window's now.
    if (!this.shellId) {
      this.#listens = this.#startsNew
      if (!(await this.#open(screen.size))) return
      this.#startsNew = false
      if (signal.aborted) return
      void this.#send()
    }
    while (!signal.aborted) {
      try {
        const ended = await this.#follow(screen, signal)
        if (signal.aborted) return
        if (ended && ended.reason !== 'not_drawn') {
          this.lost = false
          this.ended = ended
          return
        }
      } catch {
        if (signal.aborted) return
      } finally {
        if (!signal.aborted) this.#listens = false
      }
      this.lost = true
      await new Promise((resolve) => setTimeout(resolve, RETRY_MS))
    }
  }

  async #open(size: Size): Promise<boolean> {
    this.#opened = true
    // One that began for a window that was left meanwhile does for this one too.
    const opening = (this.#opening ??= this.#request(size).finally(
      () => (this.#opening = undefined)
    ))
    await opening
    return !!this.shellId
  }

  async #request(size: Size): Promise<void> {
    const { data, problem = '' } = await answerOf(
      this.#host.client.PUT('/api/v1/sessions/{sessionId}/terminals/{terminalId}', {
        params: this.#params(),
        body: size
      })
    )
    this.problem = problem
    if (data) this.shellId = data.shellId
  }

  /** Draws what the shell has written, and then what it writes. Returns how it ended. */
  async #follow(screen: Screen, signal: AbortSignal): Promise<Ended | undefined> {
    const shellId = this.shellId!
    const connection = (this.#connection = {})
    const isOver = () => signal.aborted || this.#connection !== connection
    this.#size = undefined
    this.resize(screen.size) // The last window may have had another.
    const { data } = await this.#host.client.GET(
      '/api/v1/sessions/{sessionId}/terminals/{terminalId}/stream',
      { params: { ...this.#params(), query: { shellId } }, parseAs: 'stream', signal }
    )
    if (!data) return undefined
    screen.clear()
    let reported = 0
    for await (const { event, data: text } of readFrames(data)) {
      if (signal.aborted) return undefined
      this.lost = false
      if (event === 'output') {
        const output = JSON.parse(text) as Schemas['TerminalOutput']
        const { position } = output
        screen.draw(fromBase64(output.data), () => {
          if (isOver() || position - reported < REPORT_BYTES) return
          reported = position
          void this.#post('drawn', { shellId, position })
        })
      } else if (event === 'replayed') {
        screen.draw(new Uint8Array(), () => {
          if (!isOver()) this.#listens = true
        })
      } else if (event === 'ended') return JSON.parse(text) as Ended
    }
    return undefined
  }

  /** Types into the shell, in order. Nothing is sent twice: a command could run twice. */
  type(bytes: Uint8Array): void {
    if (!this.#listens) return
    for (let at = 0; at < bytes.length; at += INPUT_BYTES)
      this.#typed.push({ bytes: bytes.subarray(at, at + INPUT_BYTES), continues: at > 0 })
    void this.#send()
  }

  async #send(): Promise<void> {
    if (this.#sending) return
    this.#sending = true
    try {
      while (this.#typed.length && this.shellId) {
        const data = toBase64(this.#takeTyped())
        const { problem, kind } = await this.#post('input', { shellId: this.shellId, data })
        const wasUnread = kind === 'earlier-input-not-read'
        this.unread = wasUnread || kind === 'input-not-read'
        if (!problem) continue
        if (wasUnread) {
          // This input has arrived, and so may what follows. Only the rest of a paste may not.
          while (this.#typed[0]?.continues) this.#typed.shift()
          continue
        }
        // Without its beginning, the rest could be another command. Ctrl+C is the way out.
        const interrupts = this.unread && this.#typed.some(({ bytes }) => bytes.includes(CTRL_C))
        this.#typed = interrupts ? [{ bytes: Uint8Array.of(CTRL_C), continues: false }] : []
        if (!kind) this.lost = true // The stream says so too, unless it was only this request.
      }
    } finally {
      this.#sending = false
    }
  }

  /** What was typed during the last request, as one. */
  #takeTyped(): Uint8Array {
    const taken: Uint8Array[] = []
    let length = 0
    while (
      this.#typed.length &&
      (!length || length + this.#typed[0]!.bytes.length <= INPUT_BYTES)
    ) {
      const next = this.#typed.shift()!.bytes
      taken.push(next)
      length += next.length
    }
    const all = new Uint8Array(length)
    let at = 0
    for (const bytes of taken) {
      all.set(bytes, at)
      at += bytes.length
    }
    return all
  }

  /** Changes the size, at last to the newest. */
  resize(size: Size): void {
    this.#size = size
    if (!this.#resizing) void this.#sendSize()
  }

  async #sendSize(): Promise<void> {
    this.#resizing = true
    try {
      while (this.#size && this.shellId && !this.ended) {
        const size = this.#size
        this.#size = undefined
        await this.#post('size', { shellId: this.shellId, ...size })
      }
    } finally {
      this.#resizing = false
    }
  }

  /** Ends the shell and all that it started. Returns why it could not. */
  async close(): Promise<string> {
    await this.#opening // Its request could arrive later, and leave a shell without a tab.
    if (!this.#opened) return ''
    const { problem = '' } = await answerOf(
      this.#host.client.DELETE('/api/v1/sessions/{sessionId}/terminals/{terminalId}', {
        params: this.#params()
      })
    )
    return problem
  }

  #post(action: 'input', body: Schemas['ShellInput']): Promise<Answer<unknown>>
  #post(action: 'size', body: Schemas['ShellSize']): Promise<Answer<unknown>>
  #post(action: 'drawn', body: Schemas['ShellDrawn']): Promise<Answer<unknown>>
  #post(action: 'input' | 'size' | 'drawn', body: object): Promise<Answer<unknown>> {
    return answerOf(
      this.#host.client.POST(
        `/api/v1/sessions/{sessionId}/terminals/{terminalId}/${action}` as '/api/v1/sessions/{sessionId}/terminals/{terminalId}/input',
        { params: this.#params(), body: body as Schemas['ShellInput'] }
      )
    )
  }

  #params() {
    return { path: { sessionId: this.#host.sessionId, terminalId: this.id } }
  }
}

const fromBase64 = (text: string): Uint8Array =>
  Uint8Array.from(atob(text), (letter) => letter.charCodeAt(0))

function toBase64(bytes: Uint8Array): string {
  let text = ''
  // In parts, because a call takes only so many arguments.
  for (let at = 0; at < bytes.length; at += 8192)
    text += String.fromCharCode(...bytes.subarray(at, at + 8192))
  return btoa(text)
}
