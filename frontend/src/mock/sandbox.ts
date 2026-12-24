// Stands in for the containers and VMs. Names, runtimes, limits, and logs are made up.
import type { AppId } from '../state/installed-apps.svelte'
import type { Environment } from '../state/environment.svelte'
import type { SampleSession } from '../state/types'

export const START_MS = 1_400

/** The apps on the made-up computer. */
export const SAMPLE_APPS: readonly AppId[] = ['vscode', 'zed', 'finder']

export interface Facts {
  name: string
  id: string
  runtime: string
  image: string
  memory: string
  /** The most memory it can use. */
  limit: string
  cpu: string
  path: string
  repository: string
  mount: string
}

export function factsOf({ project, worktree, environment }: SampleSession): Facts {
  const vm = environment.sandbox === 'VM'
  const limit = vm ? '8 GB' : '4 GB'
  const name = `minke-${project}-${worktree}`.toLowerCase()
  return {
    name,
    id: [...name]
      .reduce((hash, char) => (hash * 33 + char.charCodeAt(0)) % 2 ** 40, 7)
      .toString(16),
    runtime: vm ? 'Apple Virtualization' : 'Docker',
    image: 'node:22',
    memory: environment.condition === 'running' ? `1.2 of ${limit}` : `Up to ${limit}`,
    limit,
    cpu: vm ? '4 cores' : '2 cores',
    path: `~/Code/${project}/.minke/worktrees/${worktree}`,
    repository: `~/Code/${project}`,
    mount: '/work'
  }
}

export const SETUP_LOG = `$ pnpm install --frozen-lockfile
 ERR_PNPM_OUTDATED_LOCKFILE  Cannot install with "frozen-lockfile"
 because pnpm-lock.yaml is not up to date with package.json`

/** Runs a command in the sandbox's terminal, which only answers that it does not. */
export function run(environment: Environment): void {
  const text = environment.command
  environment.command = ''
  environment.terminal.push({ kind: 'command', text })
  if (text.trim())
    environment.terminal.push({
      kind: 'output',
      text: 'Commands do not run yet. This terminal is sample data.',
      look: 'dim'
    })
}

export class FakeSandboxes {
  #timers = new WeakMap<Environment, ReturnType<typeof setTimeout>>()

  /** Brings a sandbox up. Resolves once it runs, and never if something else happens to it first. */
  start(environment: Environment, doing = 'Starting'): Promise<void> {
    this.cancel(environment)
    environment.condition = 'starting'
    environment.doing = doing
    environment.ports = []
    return new Promise((done) => {
      const up = () => {
        this.up(environment)
        done()
      }
      this.#timers.set(environment, setTimeout(up, START_MS))
    })
  }

  up(environment: Environment): void {
    environment.condition = 'running'
    environment.since = 'just now'
  }

  stop(environment: Environment): void {
    this.cancel(environment)
    environment.condition = 'stopped'
    environment.since = 'just now'
    environment.ports = []
  }

  cancel(environment: Environment): void {
    clearTimeout(this.#timers.get(environment))
  }
}
