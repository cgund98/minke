import { SAMPLE_SKILLS } from './skills'
import type { SkillSource } from '../state/skills'
import { Activity } from '../state/activity.svelte'
import type { BranchGit } from '../state/branch-steps'
import { Draft, type NewSession } from '../state/draft.svelte'
import { Environment } from '../state/environment.svelte'
import { Sidebar } from '../state/sidebar.svelte'
import { statusOf, type Status } from '../state/status'
import type { Attachment, Message, RestingState, SampleSession } from '../state/types'
import {
  Workspace,
  type BranchChoice,
  type FolderAnswer,
  type Found
} from '../state/workspace.svelte'
import { callGroupsIn } from '../state/chat-messages'
import { detailOf, innerOf, keysWith } from './calls'
import { FakeGit, SampleBranch, type Reply } from './git'
import {
  branches,
  checkFolder,
  CHOICE,
  folderName,
  MODELS,
  nameProblem,
  said,
  searchSessions
} from './rules'
import { sample } from './sample'
import { FakeSandboxes } from './sandbox'

/** How long the pretend sandbox and the pretend Claude take. */
export const SETUP_MS = 2_500
export const REPLY_MS = 4_000

const sent = ({ files }: Draft): Attachment[] =>
  files.map(({ id, name, content }) => ({
    id,
    name,
    isImage: content.type.startsWith('image/'),
    content
  }))

/**
 * Sample projects and sessions, for the parts that the API does not have yet: code reviews, files,
 * terminals, and sandboxes that isolate. It plays out what the API will do: nothing here runs an agent or git, and everything
 * is gone after a reload. `?sample` in the address shows it.
 */
export class SampleWorkspace extends Workspace<SampleSession> {
  readonly ready = true
  override readonly isSample = true
  readonly models = MODELS
  readonly choice = CHOICE
  projects = $state<string[]>([])
  sessions = $state<SampleSession[]>([])
  readonly git: FakeGit
  readonly #sandboxes = new FakeSandboxes()
  // eslint-disable-next-line svelte/prefer-svelte-reactivity -- nothing on screen reads it
  #timers = new Map<string, ReturnType<typeof setTimeout>>()

  // eslint-disable-next-line svelte/prefer-svelte-reactivity -- each one is reactive itself
  readonly #activities = new Map<string, Activity>()

  constructor({ projects, sessions, scripts } = sample()) {
    super()
    this.projects = projects
    this.sessions = sessions
    this.git = new FakeGit(scripts, (session) => this.#settle(session))
    this.git.numbers = (project) =>
      this.sessions
        .filter((session) => session.project === project)
        .map(({ branch }) => Number(branch.review?.reference.slice(1) ?? 0))
  }

  status(session: SampleSession): Status {
    return statusOf(session.state, session.sandbox)
  }

  openFolder(path: string): FolderAnswer {
    const { problem, root } = checkFolder(path)
    if (problem) return { problem, repository: root }
    const project = folderName(path)
    this.addProject(project)
    return { project }
  }

  addProject(name: string): void {
    this.projects = [name, ...this.projects.filter((project) => project !== name)]
  }

  skillsOf(): SkillSource {
    return { list: SAMPLE_SKILLS, refresh: () => {} }
  }

  start(project: string, { name, runtime, draft }: NewSession): SampleSession {
    const sandbox = runtime === 'microvm' ? 'VM' : 'Container'
    const id = `${project}/${name}`
    const next = new Draft(draft.choice)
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
      messages: [
        { kind: 'user', text: draft.text.trim(), files: sent(draft), skill: draft.skill?.name }
      ],
      tokens: 0,
      draft: next,
      branch: new SampleBranch(name.toLowerCase()),
      environment,
      sidebar: new Sidebar()
    })
    // Not the object above: changes to that one would go unnoticed.
    const session = this.find(id)!
    this.#setUp(session, () => this.#work(session, 'Reading your message', { kind: 'idle' }))
    return session
  }

  /** Sends what is in the session's message box. */
  send(session: SampleSession): void {
    const { text, files, skill } = session.draft
    if (!text.trim() && !files.length && !skill) return
    this.#say(session, {
      kind: 'user',
      text: text.trim(),
      files: sent(session.draft),
      skill: skill?.name
    })
    session.draft.text = ''
    session.draft.files = []
    session.draft.skill = undefined
    session.archived = false
    const { state } = session
    // While Claude works or waits for an answer, the message is only added to the chat.
    if (state.kind === 'setup' || state.kind === 'working' || state.kind === 'approval') return
    this.#work(session, 'Reading your message', state.kind === 'stopped' ? { kind: 'idle' } : state)
  }

  /** Sends feedback on the code review to Claude. */
  sendFeedback(session: SampleSession, ids: string[]): void {
    if (this.git.locked(session)) return
    const items = this.git.take(session, ids)
    if (!items.length) return
    this.#say(session, {
      kind: 'feedback',
      text: `Address this feedback on review ${session.branch.review!.reference}`,
      items,
      files: []
    })
    this.#work(session, 'Reading the feedback', session.branch.rest, 'feedback')
  }

  /** What a session's calls look like in the chat and in Activity. */
  activityOf({ id, sidebar }: SampleSession): Activity {
    const known = this.#activities.get(id)
    if (known) return known
    const find = () => this.find(id)
    const activity = new Activity(
      {
        get groups() {
          return callGroupsIn(find()?.messages ?? [])
        },
        get working() {
          return find()?.state.kind === 'working'
        },
        hasOlder: false,
        loadOlder: async () => false,
        detail: async (call) => detailOf(call),
        inner: async (call) => ({ calls: innerOf(call) ?? [] }),
        find: async (text) => keysWith(text)
      },
      sidebar
    )
    this.#activities.set(id, activity)
    return activity
  }

  /** The steps on a session's branch, for the Branch window. */
  gitOf(session: SampleSession): BranchGit {
    const { git } = this
    return {
      get locked() {
        return git.locked(session)
      },
      ship: (steps) => git.ship(session, steps),
      reword: async (_, message) => git.reword(session, message),
      undo: async () => git.undo(session),
      bringIn: () => git.bringIn(session),
      skipHook: () => git.skipHook(session),
      askToFix: () => this.askToFix(session)
    }
  }

  /** Sends what the commit hook printed to Claude. */
  askToFix(session: SampleSession): void {
    const { problem } = session.branch
    if (problem?.kind !== 'hook' || this.git.locked(session)) return
    session.branch.problem = undefined
    const text = `The lint hook stopped the commit:\n${problem.output}`
    this.#say(session, { kind: 'user', text, files: [] })
    this.#work(session, 'Reading what the hook said', session.branch.rest, 'hook')
  }

  stop(session: SampleSession): void {
    const { state } = session
    if (state.kind !== 'setup' && state.kind !== 'working') return
    this.#cancel(session)
    for (const call of callGroupsIn(session.messages).flatMap(({ calls }) => calls))
      if (call.state === 'running') call.state = 'stopped'
    this.#say(session, { kind: 'record', text: 'You stopped Claude.' })
    if (state.kind === 'setup') this.#sandboxes.stop(session.environment)
    const next: RestingState = state.kind === 'working' ? state.next : { kind: 'idle' }
    session.state = next.kind === 'idle' ? { kind: 'stopped' } : next
  }

  answer(session: SampleSession, answer: 'once' | 'session' | 'deny'): void {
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
  startSandbox(session: SampleSession, doing = 'Starting'): void {
    const { environment } = session
    this.#interrupt(session)
    if (environment.condition === 'failed') {
      this.#setUp(session, () => this.#settle(session))
      return
    }
    if (session.state.kind === 'broken') session.state = { kind: 'setup', since: Date.now() }
    void this.#sandboxes.start(environment, doing).then(() => this.#settle(session))
  }

  stopSandbox(session: SampleSession): void {
    this.#interrupt(session)
    this.#sandboxes.stop(session.environment)
  }

  rename(session: SampleSession, name: string): string {
    session.name = name
    return ''
  }

  sandboxConfig(): undefined {
    return undefined // The sample lets the person choose instead.
  }

  whyUnavailable(): string {
    return ''
  }

  approveSandboxConfig(): string {
    return ''
  }

  changeSandboxConfig(): string {
    return ''
  }

  sandboxDefaults(): undefined {
    return undefined
  }

  changeSandboxDefaults(): string {
    return ''
  }

  branches(project: string): BranchChoice {
    return { names: branches(this.sessions, project), byDefault: 'main' }
  }

  nameProblem(name: string): string {
    return nameProblem(name)
  }

  search(text: string, project: string): Found<SampleSession>[] {
    return searchSessions(this.sessions, text, project).map((session) => ({
      session,
      lines: said(session)
    }))
  }

  lines(session: SampleSession): string[] {
    return said(session)
  }

  archive(session: SampleSession): boolean {
    session.archived = true
    return true
  }

  restore(session: SampleSession): boolean {
    session.archived = false
    return true
  }

  remove(session: SampleSession): boolean {
    this.#cancel(session)
    this.#sandboxes.cancel(session.environment)
    this.#activities.delete(session.id)
    this.sessions = this.sessions.filter((other) => other.id !== session.id)
    return true
  }

  // A renamed session still holds the name of its worktree.
  protected override namesOf(session: SampleSession): string[] {
    return [session.name, session.worktree]
  }

  #work(
    session: SampleSession,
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

  #setUp(session: SampleSession, then: () => void): void {
    session.environment.condition = 'setup'
    session.state = { kind: 'setup', since: Date.now() }
    this.#later(session, SETUP_MS, () => {
      this.#sandboxes.up(session.environment)
      then()
    })
  }

  /** Follows a change to the branch or the sandbox. While Claude works, it waits until the end. */
  #settle(session: SampleSession): void {
    const { state, branch } = session
    if ('next' in state) state.next = branch.rest
    else if (state.kind !== 'broken') session.state = branch.rest
  }

  #interrupt(session: SampleSession): void {
    const { state } = session
    if (state.kind === 'approval') session.state = state.next
    else this.stop(session)
  }

  #say(session: SampleSession, message: Message): void {
    session.messages.push(message)
    session.updatedAt = Date.now()
  }

  #later(session: SampleSession, ms: number, run: () => void): void {
    this.#cancel(session)
    this.#timers.set(session.id, setTimeout(run, ms))
  }

  #cancel(session: SampleSession): void {
    clearTimeout(this.#timers.get(session.id))
    this.#timers.delete(session.id)
  }
}
