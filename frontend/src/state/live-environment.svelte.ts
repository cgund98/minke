import type { ApiClient } from '../api/client'
import type { Schemas } from '../api/events'
import { answerOf } from '../api/request'
import type { RuntimeChoice } from './runtimes'

type State = Schemas['SandboxState']
export type SandboxCommand = 'start' | 'stop' | 'restart' | 'rebuild' | 'retry'

/** How long to wait before measuring again. */
const MEASURE_MS = 3_000

interface Host {
  readonly client: ApiClient
  readonly sessionId: string
}

/** The sandbox of a live session. Events keep its state up to date. */
export class LiveEnvironment {
  /** Unknown until it was read once. */
  state = $state.raw<State>()
  /** What is measured while the window shows it. */
  details = $state.raw<Schemas['SandboxDetails']>()
  /** Why it could not be read, or why the last command did not work. */
  problem = $state('')
  #changes = 0
  /** How many windows show what is measured. */
  #watchers = 0
  #endWatch?: () => void
  readonly #host: Host

  constructor(host: Host) {
    this.#host = host
  }

  /** In a few words, for the sidebar's list and the top bar. */
  readonly short = $derived.by(() => {
    if (!this.state) return ''
    const { phase, stopCause } = this.state
    switch (phase) {
      case 'running':
        return 'running'
      case 'setting_up':
        return 'setting up'
      case 'setup_failed':
        return 'setup failed'
      case 'failed':
        return 'failed'
      case 'unavailable':
        return 'unavailable'
      case 'stopped':
        return stopCause === 'out_of_memory' ? 'out of memory' : 'stopped'
      case 'deleting':
        return 'being deleted'
      case 'working':
        return doing(this.state.operation)
    }
  })

  async load(): Promise<void> {
    const before = this.#changes
    const { data, problem = '' } = await answerOf(
      this.#host.client.GET('/api/v1/sessions/{sessionId}/sandbox', { params: this.#params() })
    )
    if (before !== this.#changes) return // An event was newer.
    if (data) this.state = data
    this.problem = problem
  }

  /** Follows a change. */
  apply(state: State): void {
    this.#changes++
    this.state = state
    this.problem = ''
  }

  /**
   * Measures again and again until the returned function is called. Windows that are shown together
   * share it.
   */
  watch(): () => void {
    if (!this.#watchers++) this.#endWatch = this.#startWatch()
    return () => {
      if (!--this.#watchers) this.#endWatch?.()
    }
  }

  #startWatch(): () => void {
    let timer: ReturnType<typeof setTimeout> | undefined
    let stopped = false
    const measure = async () => {
      if (!document.hidden) await this.measure()
      if (!stopped) timer = setTimeout(() => void measure(), MEASURE_MS)
    }
    void measure()
    return () => {
      stopped = true
      clearTimeout(timer)
    }
  }

  async measure(): Promise<void> {
    const { data } = await answerOf(
      this.#host.client.GET('/api/v1/sessions/{sessionId}/sandbox/details', {
        params: this.#params()
      })
    )
    // Without an answer, the next one is soon enough.
    if (data) this.details = data
  }

  /** Does something to the sandbox. Its events show how it goes. */
  async run(command: SandboxCommand): Promise<void> {
    this.problem = ''
    const { problem = '' } = await answerOf(
      this.#host.client.POST('/api/v1/sessions/{sessionId}/sandbox/{command}', {
        params: { path: { sessionId: this.#host.sessionId, command } }
      })
    )
    await Promise.all([this.load(), this.measure()])
    if (problem) this.problem = problem
  }

  /** Gives the session a sandbox of another kind, and brings it up. */
  async switchTo(runtime: RuntimeChoice): Promise<void> {
    this.problem = ''
    const { problem = '' } = await answerOf(
      this.#host.client.PUT('/api/v1/sessions/{sessionId}/sandbox/runtime', {
        params: this.#params(),
        body: { runtime }
      })
    )
    await Promise.all([this.load(), this.measure()])
    if (problem) this.problem = problem
  }

  #params() {
    return { path: { sessionId: this.#host.sessionId } }
  }
}

const DOING: Record<string, string | undefined> = {
  stop: 'stopping',
  restart: 'restarting',
  rebuild: 'rebuilding',
  switch: 'being replaced',
  resume: 'being checked',
  look: 'being checked'
}

/** What a command does, for after "is". */
export const doing = (operation?: string): string => DOING[operation ?? ''] ?? 'starting'
