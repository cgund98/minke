import type { ApiClient } from '../api/client'
import type { components } from '../api/schema'
import { onQuitRequested, quit, stay } from '../infra/shell'

export type Running = components['schemas']['Running']

/** Then the API hangs. Quitting must not. */
const TIMEOUT_MS = 2000

/** Quitting stops Claude and all shells, so it asks when that would cut something off. */
export class Quitting {
  /** What would be cut off, while the question is open. */
  running = $state.raw<Running>()

  /** @param api Returns nothing while the API does not run. Its agents have ended then. */
  constructor(private readonly api: () => ApiClient | undefined) {}

  /** Call it once. */
  async listen(): Promise<void> {
    await onQuitRequested(() => void this.#ask())
  }

  async #ask(): Promise<void> {
    const running = await this.#read()
    if (running && running.agents.length + running.sandboxes.length + running.terminals.length > 0)
      this.running = running
    else await quit()
  }

  async #read(): Promise<Running | undefined> {
    try {
      const signal = AbortSignal.timeout(TIMEOUT_MS)
      return (await this.api()?.GET('/api/v1/running', { signal }))?.data
    } catch {
      return undefined
    }
  }

  async quit(): Promise<void> {
    this.running = undefined
    await quit()
  }

  async stay(): Promise<void> {
    if (!this.running) return // It quits.
    this.running = undefined
    await stay()
  }
}

/** Says what quitting cuts off. nameOf names a session, if it is known. */
export function describeRunning(
  { agents, sandboxes, terminals }: Running,
  nameOf: (sessionId: string) => string | undefined
): string[] {
  const list = (ids: string[]) => {
    const names = ids.map(nameOf).filter((name) => name !== undefined)
    const shown = names.slice(0, 3)
    const more = ids.length - shown.length
    if (!shown.length) return more === 1 ? 'a session' : `${more} sessions`
    return new Intl.ListFormat('en').format(more ? [...shown, `${more} more`] : shown)
  }
  const commands = terminals.reduce((sum, { commands }) => sum + commands, 0)
  const said: string[] = []
  if (agents.length) said.push(`Claude is working in ${list(agents)}.`)
  if (sandboxes.length) {
    const one = sandboxes.length === 1
    said.push(
      `The ${one ? 'sandbox' : 'sandboxes'} of ${list(sandboxes)} ${one ? 'is' : 'are'} being set up.`
    )
  }
  if (commands) {
    const where = list(terminals.map(({ sessionId }) => sessionId))
    said.push(
      commands === 1
        ? `1 command is running in a terminal of ${where}.`
        : `${commands} commands are running in terminals of ${where}.`
    )
  }
  const ends: string[] = []
  if (agents.length) ends.push('Claude stops where it is')
  if (sandboxes.length) ends.push('the setup is cut off')
  if (commands) ends.push(commands === 1 ? 'the command ends' : 'the commands end')
  const last = ends.pop()!
  const all = ends.length ? `${ends.join(', ')}, and ${last}` : last
  said.push(`${all[0]!.toUpperCase()}${all.slice(1)}.`)
  return said
}
