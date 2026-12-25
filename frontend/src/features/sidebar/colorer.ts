import type { ColorReply, ColorRequest } from './coloring-messages'
import type { Language, Token } from './syntax'

/** A text that takes longer never gets colors. The first of a language takes the longest. */
export const PATIENCE_MS = 10_000
/** How much text to keep the colors of, in characters. */
const MOST_KEPT = 1_000_000

/** The parts of each line, or nothing if the text gets no colors. */
export type Colored = Token[][] | undefined

interface Job {
  key: string
  lines: string[]
  language: Language
  signal: AbortSignal
  done: (colored: Colored) => void
}

const keyOf = (lines: string[], language: Language) => `${language}\n${lines.join('\n')}`

/** Asks a worker for colors, for one text at a time. */
export class Colorer {
  /** Those that were used last are at the end. */
  #kept = new Map<string, Colored>()
  #size = 0
  #jobs: Job[] = []
  #current?: Job & { id: number; timer: ReturnType<typeof setTimeout> }
  #worker?: Worker
  #lastId = 0
  /** Whether a worker has ever answered. If the first one cannot, no other will. */
  #works = false
  #broken = false
  readonly #start: () => Worker

  constructor(start: () => Worker) {
    this.#start = start
  }

  /** The colors of a text that had some before. */
  known(lines: string[], language: Language): Colored {
    return this.#kept.get(keyOf(lines, language))
  }

  /** The answer never comes once `signal` says that nobody waits for it. */
  ask(lines: string[], language: Language, signal: AbortSignal): Promise<Colored> {
    const key = keyOf(lines, language)
    return new Promise((done) => {
      if (this.#broken) return done(undefined)
      if (this.#kept.has(key)) {
        const colored = this.#kept.get(key)
        this.#kept.delete(key)
        this.#kept.set(key, colored)
        return done(colored)
      }
      this.#jobs.push({ key, lines, language, signal, done })
      this.#next()
    })
  }

  /** For a version of a text that a newer one has replaced. Nobody will ask for it again. */
  forget(lines: string[], language: Language): void {
    const key = keyOf(lines, language)
    // One that gets no colors is not tried again.
    if (this.#kept.get(key) && this.#kept.delete(key)) this.#size -= key.length
  }

  #next(): void {
    if (this.#current) return
    // The last first: that is what was opened last, or the end of a chat.
    let job = this.#jobs.pop()
    while (job?.signal.aborted) job = this.#jobs.pop()
    if (!job) return
    // The same text may have been asked for twice.
    if (this.#kept.has(job.key)) {
      job.done(this.#kept.get(job.key))
      return this.#next()
    }
    const id = ++this.#lastId
    const timer = setTimeout(() => this.#replace('It took too long', false), PATIENCE_MS)
    this.#current = { ...job, id, timer }
    try {
      this.#worker ??= this.#open()
      const { lines, language } = job
      this.#worker.postMessage({ id, lines, language } satisfies ColorRequest)
    } catch (reason) {
      this.#replace(String(reason))
    }
  }

  #open(): Worker {
    const worker = this.#start()
    worker.onmessage = ({ data }: MessageEvent<ColorReply>) => {
      if (data.id !== this.#current?.id) return
      this.#works = true
      if ('failed' in data) this.#end(undefined, data.failed)
      else this.#end(data.lines)
    }
    worker.onerror = (event) => {
      if (worker === this.#worker) this.#replace(event.message || 'The worker does not start')
    }
    return worker
  }

  /** Gives up on the worker, and on the text that it has. */
  #replace(problem: string, isCrash = true): void {
    this.#worker?.terminate()
    this.#worker = undefined
    this.#broken = isCrash && !this.#works
    this.#end(undefined, problem)
  }

  #end(colored: Colored, problem?: string): void {
    const job = this.#current
    // Nobody misses anything but colors, so this is only for the log.
    if (problem) console.error(`Code stays without colors (${job?.language}): ${problem}`)
    if (job) {
      clearTimeout(job.timer)
      this.#current = undefined
      this.#keep(job.key, colored)
      job.done(colored)
    }
    if (this.#broken) for (const { done } of this.#jobs.splice(0)) done(undefined)
    this.#next()
  }

  #keep(key: string, colored: Colored): void {
    this.#kept.set(key, colored)
    this.#size += key.length
    for (const [oldest] of this.#kept) {
      if (this.#size <= MOST_KEPT || oldest === key) break
      this.#kept.delete(oldest)
      this.#size -= oldest.length
    }
  }
}

/** The one of this window. Unit tests have no workers, and show text without colors. */
export const colorer =
  typeof Worker === 'undefined'
    ? undefined
    : new Colorer(
        () => new Worker(new URL('./coloring-worker.ts', import.meta.url), { type: 'module' })
      )
