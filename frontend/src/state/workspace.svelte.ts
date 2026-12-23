import { FakeGit, type Reply } from '../mock/git'
import { sameName } from '../mock/rules'
import { sample } from '../mock/sample'
import { FakeSandboxes } from '../mock/sandbox'
import { Branch } from './branch.svelte'
import { Draft, type NewSession } from './draft.svelte'
import { Environment } from './environment.svelte'
import { Sidebar } from './sidebar.svelte'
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
  readonly git: FakeGit
  readonly #sandboxes = new FakeSandboxes()
  // eslint-disable-next-line svelte/prefer-svelte-reactivity -- nothing on screen reads it
  #timers = new Map<string, ReturnType<typeof setTimeout>>()

  constructor({ projects, sessions, scripts } = sample()) {
    this.projects = projects
    this.sessions = sessions
    this.git = new FakeGit(scripts, (session) => this.#settle(session))
    this.git.numbers = (project) =>
      this.sessions
        .filter((session) => session.project === project)
        .map(({ branch }) => branch.pr?.number ?? 0)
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
    const environment = new Environment(sandbox)
    environment.condition = 'setup'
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
      draft: next,
      branch: new Branch(name.toLowerCase()),
      environment,
      sidebar: new Sidebar()
    })
    // Not the object above: changes to that one would go unnoticed.
    const session = this.find(id)!
    this.#setUp(session, () => this.#work(session, 'Reading your message', { kind: 'idle' }))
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

  /** Sends feedback on the pull request to Claude. */
  sendFeedback(session: Session, ids: number[]): void {
    if (this.git.locked(session)) return
    const items = this.git.take(session, ids)
    if (!items.length) return
    this.#say(session, { kind: 'feedback', pr: session.branch.pr!.number, items })
    this.#work(session, 'Reading the feedback', session.branch.rest, 'feedback')
  }

  /** Sends what the commit hook printed to Claude. */
  askToFix(session: Session): void {
    const { problem } = session.branch
    if (problem?.kind !== 'hook' || this.git.locked(session)) return
    session.branch.problem = undefined
    const text = `The lint hook stopped the commit:\n${problem.output}`
    this.#say(session, { kind: 'user', text, files: [] })
    this.#work(session, 'Reading what the hook said', session.branch.rest, 'hook')
  }

  stop(session: Session): void {
    const { state } = session
    if (state.kind !== 'setup' && state.kind !== 'working') return
    this.#cancel(session)
    this.#say(session, { kind: 'record', text: 'You stopped Claude.' })
    if (state.kind === 'setup') this.#sandboxes.stop(session.environment)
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

  /** Starts a sandbox that is not running, or restarts one. Claude is stopped if it was working. */
  startSandbox(session: Session, doing = 'Starting'): void {
    const { environment } = session
    this.#interrupt(session)
    if (environment.condition === 'failed') {
      this.#setUp(session, () => this.#settle(session))
      return
    }
    if (session.state.kind === 'broken') session.state = { kind: 'setup', since: Date.now() }
    void this.#sandboxes.start(environment, doing).then(() => this.#settle(session))
  }

  stopSandbox(session: Session): void {
    this.#interrupt(session)
    this.#sandboxes.stop(session.environment)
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
    this.#sandboxes.cancel(session.environment)
    this.sessions = this.sessions.filter((other) => other.id !== session.id)
  }

  /** Where to go when a session is gone: the same project if it has one, else the most recent. */
  after(session: Session): Session | undefined {
    const rest = (project?: string) => this.recent(project).filter(({ id }) => id !== session.id)
    return rest(session.project)[0] ?? rest()[0]
  }

  #work(
    session: Session,
    activity: string,
    next: RestingState,
    on: Parameters<FakeGit['reply']>[1] = 'message'
  ): void {
    session.state = { kind: 'working', since: Date.now(), activity, next }
    // Work needs a sandbox, so this brings back one that was stopped.
    if (!['running', 'starting'].includes(session.environment.condition))
      void this.#sandboxes.start(session.environment)
    this.#later(session, REPLY_MS, () => {
      const { text, files = [] }: Reply = this.git.reply(session, on)
      this.#say(session, { kind: 'agent', parts: [{ kind: 'text', text }] })
      const { branch } = session
      branch.files = [...branch.files, ...files]
      if (files.length && branch.remote) session.sidebar.scope = 'push'
      session.state = branch.rest
    })
  }

  #setUp(session: Session, then: () => void): void {
    session.environment.condition = 'setup'
    session.state = { kind: 'setup', since: Date.now() }
    this.#later(session, SETUP_MS, () => {
      this.#sandboxes.up(session.environment)
      then()
    })
  }

  /** Follows a change to the branch or the sandbox. While Claude works, it waits until the end. */
  #settle(session: Session): void {
    const { state, branch } = session
    if ('next' in state) state.next = branch.rest
    else if (state.kind !== 'broken') session.state = branch.rest
  }

  #interrupt(session: Session): void {
    const { state } = session
    if (state.kind === 'approval') session.state = state.next
    else this.stop(session)
  }

  #say(session: Session, message: Message): void {
    session.messages.push(message)
    session.updatedAt = Date.now()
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
