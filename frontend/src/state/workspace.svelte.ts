import { sameName } from '../mock/rules'
import { sample } from '../mock/sample'
import { Draft, type NewSession } from './draft.svelte'
import { isPressing } from './status'
import type { Message, RestingState, Session } from './types'

/** Sessions a project shows in the navbar. Search finds the others. */
export const NAVBAR_LIMIT = 8

/** How long the pretend sandbox and the pretend Claude take. */
export const SETUP_MS = 2_500
export const REPLY_MS = 4_000

/**
 * Projects and their sessions. It holds sample data and plays out what the API will do: nothing
 * here runs an agent or git, and everything is gone after a reload.
 */
export class Workspace {
  projects = $state<string[]>([])
  sessions = $state<Session[]>([])
  // eslint-disable-next-line svelte/prefer-svelte-reactivity -- nothing on screen reads it
  #timers = new Map<string, ReturnType<typeof setTimeout>>()

  constructor({ projects, sessions } = sample()) {
    this.projects = projects
    this.sessions = sessions
  }

  find(id: string): Session | undefined {
    return this.sessions.find((session) => session.id === id)
  }

  /** The project's sessions, the most recent first, without archived ones. */
  recent(project?: string): Session[] {
    return this.sessions
      .filter((session) => !session.archived && (!project || session.project === project))
      .sort((a, b) => b.updatedAt - a.updatedAt)
  }

  /** What the navbar shows of a project, and what it leaves to search. */
  listed(project: string, current?: Session): { shown: Session[]; older: Session[] } {
    const all = this.recent(project)
    const stays = (session: Session, index: number) =>
      index < NAVBAR_LIMIT || isPressing(session) || session.id === current?.id
    const shown = all.filter(stays)
    if (current?.archived && current.project === project) shown.push(current)
    return { shown, older: all.filter((session, index) => !stays(session, index)) }
  }

  addProject(name: string): void {
    this.projects = [name, ...this.projects.filter((project) => project !== name)]
  }

  start(project: string, { name, sandbox, draft }: NewSession): Session {
    const id = `${project}/${name}`
    const next = new Draft()
    next.choice = draft.choice
    this.sessions.push({
      id,
      project,
      worktree: name,
      name,
      sandbox,
      state: { kind: 'setup', since: Date.now() },
      archived: false,
      updatedAt: Date.now(),
      messages: [{ kind: 'user', text: draft.text.trim(), files: draft.files }],
      tokens: 0,
      draft: next
    })
    // Not the object above: changes to that one would go unnoticed.
    const session = this.find(id)!
    this.#later(session, SETUP_MS, () =>
      this.#work(session, 'Reading your message', { kind: 'idle' })
    )
    return session
  }

  /** Sends what is in the session's message box. */
  send(session: Session): void {
    const { text, files } = session.draft
    if (!text.trim() && !files.length) return
    this.#say(session, { kind: 'user', text: text.trim(), files })
    session.draft.text = ''
    session.draft.files = []
    session.archived = false
    const { state } = session
    // While Claude works or waits for an answer, the message is only added to the chat.
    if (state.kind === 'setup' || state.kind === 'working' || state.kind === 'approval') return
    this.#work(session, 'Reading your message', state.kind === 'stopped' ? { kind: 'idle' } : state)
  }

  stop(session: Session): void {
    const { state } = session
    if (state.kind !== 'setup' && state.kind !== 'working') return
    this.#cancel(session)
    this.#say(session, { kind: 'record', text: 'You stopped Claude.' })
    const next: RestingState = state.kind === 'working' ? state.next : { kind: 'idle' }
    session.state = next.kind === 'idle' ? { kind: 'stopped' } : next
  }

  answer(session: Session, answer: 'once' | 'session' | 'deny'): void {
    const { state } = session
    if (state.kind !== 'approval') return
    const text = {
      once: 'You allowed once:',
      session: 'You allowed for this session:',
      deny: 'You denied:'
    }[answer]
    this.#say(session, { kind: 'record', text, code: state.command })
    this.#work(
      session,
      answer === 'deny' ? 'Continuing without it' : 'Running the command',
      state.next
    )
  }

  /** Commit, push, or open a pull request, whichever is next. */
  advance(session: Session): void {
    const { kind } = session.state
    if (kind === 'uncommitted') session.state = { kind: 'committed' }
    else if (kind === 'committed') session.state = { kind: 'pushed' }
    else if (kind === 'pushed')
      session.state = { kind: 'review', pr: this.#nextPr(session.project) }
  }

  rename(session: Session, name: string): void {
    session.name = name
  }

  /** Why a session cannot have this name, or nothing. */
  renameProblem(session: Session, name: string): string {
    if (!name) return 'Enter a name'
    return sameName(this.sessions, session.project, name, session) ? 'Already in use' : ''
  }

  archive(session: Session): void {
    session.archived = true
  }

  restore(session: Session): void {
    session.archived = false
  }

  remove(session: Session): void {
    this.#cancel(session)
    this.sessions = this.sessions.filter((other) => other.id !== session.id)
  }

  /** Where to go when a session is gone: the same project if it has one, else the most recent. */
  after(session: Session): Session | undefined {
    const rest = (project?: string) => this.recent(project).filter(({ id }) => id !== session.id)
    return rest(session.project)[0] ?? rest()[0]
  }

  #work(session: Session, activity: string, next: RestingState): void {
    session.state = { kind: 'working', since: Date.now(), activity, next }
    this.#later(session, REPLY_MS, () => {
      const text = 'This is a sample reply. No agent is connected yet.'
      this.#say(session, { kind: 'agent', parts: [{ kind: 'text', text }] })
      session.state = next
    })
  }

  #say(session: Session, message: Message): void {
    session.messages.push(message)
    session.updatedAt = Date.now()
  }

  #nextPr(project: string): number {
    const used = this.sessions.map(({ project: owner, state }) =>
      owner === project && 'pr' in state ? state.pr : 0
    )
    return Math.max(...used) + 1
  }

  #later(session: Session, ms: number, run: () => void): void {
    this.#cancel(session)
    this.#timers.set(session.id, setTimeout(run, ms))
  }

  #cancel(session: Session): void {
    clearTimeout(this.#timers.get(session.id))
    this.#timers.delete(session.id)
  }
}
