import type { Sandbox } from './types'

export type Condition =
  | 'setup'
  | 'running'
  /** Coming up again. `doing` says how. */
  | 'starting'
  | 'stopped'
  /** Setup did not finish. */
  | 'failed'
  /** Ran out of memory. */
  | 'crashed'
  /** What runs the sandboxes is not running. */
  | 'offline'

export interface Port {
  inside: number
  /** The same server's port on this computer. */
  outside: number
}

/** The sandbox a session runs in. What changes it is in mock/sandbox.ts until the API does it. */
export class Environment {
  readonly sandbox: Sandbox
  condition = $state<Condition>('running')
  doing = $state('Starting')
  /** How long it has run, or when it stopped, in words. */
  since = $state('just now')
  ports = $state.raw<Port[]>([])
  /** What its terminal shows. */
  terminal = $state<TerminalLine[]>([])
  /** What is typed in the terminal and not entered. */
  command = $state('')

  constructor(sandbox: Sandbox) {
    this.sandbox = sandbox
  }

  /** "container", for the middle of a sentence. */
  get place(): string {
    return this.sandbox === 'VM' ? 'VM' : 'container'
  }

  /** What the top bar calls it. */
  get title(): string {
    const { sandbox } = this
    if (this.condition === 'stopped') return `${sandbox} stopped`
    if (this.condition === 'failed') return `${sandbox}, setup failed`
    if (this.condition === 'crashed') return `${sandbox} out of memory`
    if (this.condition === 'offline') return `${sandbox} unavailable`
    return sandbox
  }
}

export type TerminalLine =
  { kind: 'command'; text: string } | { kind: 'output'; text: string; look?: 'dim' | 'good' }
