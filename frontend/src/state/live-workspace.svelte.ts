import { SvelteMap } from 'svelte/reactivity'
import type { ApiClient } from '../api/client'
import { openEvents, type ApiEvent, type Schemas } from '../api/events'
import { answerOf, sentence } from '../api/request'
import type { NewSession } from './draft.svelte'
import { deletionStatus } from './deletion'
import { applyChange, type LiveList } from './live-list'
import { LiveSkills } from './live-skills.svelte'
import { LiveSession } from './live-session.svelte'
import { projectNames } from './project-names'
import type { RuntimeChoice } from './runtimes'
import { liveStatus, terms, type Status } from './status'
import type { Model, ModelChoice } from './types'
import {
  isLeaving,
  Workspace,
  type BranchChoice,
  type FolderAnswer,
  type Found,
  type SettingProblems,
  type SandboxConfig,
  type SandboxSettings
} from './workspace.svelte'

/** How long to wait before the next try after the connection was lost. */
const RETRY_MS = 1_000
/** How long the person has to stop typing before the chats are searched. */
const SEARCH_MS = 150

const wait = (ms: number) => new Promise((resolve) => setTimeout(resolve, ms))

/** The projects and sessions of the API, kept up to date by its events. */
/** The paths of skills and agents that a request refused, each with its reason. */
function refusedFolders(
  errors: Schemas['ErrorDetail'][] | null | undefined
): SettingProblems | undefined {
  const skills: Record<number, string> = {}
  const agents: Record<number, string> = {}
  for (const { location, message } of errors ?? []) {
    const found = /^body\.settings\.(skills|agents)\[(\d+)\]$/.exec(location ?? '')
    if (found && message)
      (found[1] === 'skills' ? skills : agents)[Number(found[2])] = sentence(message)
  }
  const problems: SettingProblems = {}
  if (Object.keys(skills).length) problems.skills = skills
  if (Object.keys(agents).length) problems.agents = agents
  return Object.keys(problems).length ? problems : undefined
}

export class LiveWorkspace extends Workspace<LiveSession> {
  ready = $state(false)
  /** Why the projects and sessions could not be loaded. It is tried again by itself. */
  problem = $state('')
  models = $state.raw<Model[]>([])
  readonly choice: ModelChoice = { model: '', effort: '' }

  #projects = $state.raw<Schemas['Project'][]>([])
  #sessions = new SvelteMap<string, LiveSession>()
  #overview = $state.raw<LiveList<Schemas['OverviewRow']>>()
  #client?: ApiClient
  /** The session whose chat is on the screen. */
  #shown?: LiveSession

  readonly #names = $derived(projectNames(this.#projects))
  readonly projects = $derived(this.#projects.map(({ id }) => this.#names.get(id)!))
  readonly sessions = $derived([...this.#sessions.values()])
  /** What keeps every agent from working, such as a usage limit. */
  readonly issue = $derived(this.#overview?.rows.find((row) => row.issue)?.issue)
  /** The issue whose popup the person has closed. */
  #closed = $state('')
  readonly popup = $derived(this.issue?.id === this.#closed ? undefined : this.issue)
  /** How many sessions cannot go on because of the issue. */
  readonly stoppedByIssue = $derived(
    this.sessions.filter((session) => this.isStopped(session)).length
  )

  readonly #host = (() => {
    // eslint-disable-next-line @typescript-eslint/no-this-alias -- for the getter
    const workspace = this
    return {
      get client() {
        return workspace.client
      },
      projectName: (id: string) => workspace.#names.get(id) ?? ''
    }
  })()

  get client(): ApiClient {
    if (!this.#client) throw new Error('not connected')
    return this.#client
  }

  /** Follows the API until the returned function is called. */
  follow(client: ApiClient): () => void {
    this.#client = client
    const stopped = new AbortController()
    void this.#follow(client, stopped.signal)
    return () => stopped.abort()
  }

  async #follow(client: ApiClient, signal: AbortSignal): Promise<void> {
    while (!signal.aborted) {
      try {
        // First, so that no change is lost between the lists and the events.
        const events = await openEvents(client, signal)
        await this.#refresh()
        for await (const event of events) {
          if (signal.aborted) return
          await this.#apply(event)
        }
      } catch (error) {
        if (signal.aborted) return
        this.problem = error instanceof Problem ? error.message : 'The local API does not answer.'
      }
      await wait(RETRY_MS)
    }
  }

  /** Gets everything again that is on the screen. */
  async #refresh(): Promise<void> {
    const [projects, overview, models] = await Promise.all([
      answerOf(this.client.GET('/api/v1/projects')),
      answerOf(this.client.GET('/api/v1/overview')),
      answerOf(this.client.GET('/api/v1/models'))
    ])
    if (!projects.data || !overview.data || !models.data)
      throw new Problem(projects.problem ?? overview.problem ?? models.problem ?? '')
    this.models = models.data.models.map(({ id, name, efforts, older }) => ({
      id,
      name,
      efforts: efforts ?? [],
      older
    }))
    this.#projects = projects.data.projects
    this.#overview = overview.data
    await this.#loadSessions()
    for (const session of this.sessions) if (session !== this.#shown) session.unload()
    void this.#shown?.load()
    this.#shown?.readBranch()
    void this.#shown?.environment.load()
    this.problem = ''
    this.ready = true
  }

  async #loadSessions(): Promise<void> {
    const { data, problem } = await answerOf(this.client.GET('/api/v1/sessions'))
    if (!data) throw new Problem(problem ?? '')
    const known = data.sessions.map(({ id }) => id)
    if (data.sessions.some(({ projectId }) => !this.#names.has(projectId)))
      await this.#loadProjects() // Another window has opened one.
    for (const id of [...this.#sessions.keys()]) if (!known.includes(id)) this.#sessions.delete(id)
    for (const info of data.sessions) this.#keep(info)
    this.#summarize()
  }

  async #loadProjects(): Promise<void> {
    const { data } = await answerOf(this.client.GET('/api/v1/projects'))
    if (data) this.#projects = data.projects
  }

  /** Adds a session, or changes the one that is known, whose message box stays. */
  #keep(info: Schemas['Session']): LiveSession {
    const known = this.#sessions.get(info.id)
    if (known) {
      known.info = info
      return known
    }
    const session = new LiveSession(info, this.#host)
    this.#sessions.set(info.id, session)
    return session
  }

  #summarize(): void {
    for (const { session } of this.#overview?.rows ?? []) {
      const known = session && this.#sessions.get(session.id)
      if (!known) continue
      const wasWorking = known.working
      known.summary = session
      // No other event says so when Claude has changed nothing.
      if (wasWorking && !known.working && known === this.#shown) known.readBranch()
    }
  }

  async #apply(event: ApiEvent): Promise<void> {
    if (event.type === 'minke.events.v1.missed') return this.#refresh()
    if (event.type === 'minke.chat.v1.changed') {
      const change = event.data as Schemas['ChatChangedPayload']
      const session = this.#sessions.get(change.sessionId)
      session?.apply(change)
    }
    if (event.type === 'minke.worktree.v1.changed') {
      const session = this.#sessions.get(event.subject ?? '')
      if (!session) return
      session.info = { ...session.info, worktree: event.data as Schemas['WorktreeChangedPayload'] }
      if (session === this.#shown) session.readBranch()
    }
    if (event.type === 'minke.sandbox.v1.changed') {
      const session = this.#sessions.get(event.subject ?? '')
      if (!session) return
      const state = event.data as Schemas['SandboxChangedPayload']
      const { runtime, isolated } = state
      if (runtime !== session.info.runtime) session.info = { ...session.info, runtime, isolated }
      session.environment.apply(state)
    }
    if (event.type === 'minke.deletion.v1.changed')
      this.#sessions
        .get(event.subject ?? '')
        ?.setDeletion((event.data as Schemas['DeletionChangedPayload']).deletion)
    if (event.type === 'minke.code_review.v1.changed') {
      const session = this.#sessions.get(event.subject ?? '')
      if (!session) return
      const { codeReview } = event.data as Schemas['CodeReviewChangedPayload']
      session.info = { ...session.info, codeReview }
      if (session === this.#shown && session.hasWorktree) void session.branch.codeReview.load()
    }
    if (event.type === 'minke.overview.v1.changed') {
      const change = event.data as Schemas['OverviewChangedPayload']
      const next = this.#overview && applyChange(this.#overview, change)
      if (!next) return this.#refresh()
      this.#overview = next
      const ids = next.rows.flatMap(({ session }) => session?.id ?? [])
      // Another window has added or deleted one.
      if (ids.length !== this.#sessions.size || ids.some((id) => !this.#sessions.has(id)))
        await this.#loadSessions()
      else this.#summarize()
    }
  }

  /** Keeps the chat of a session up to date until the returned function is called. */
  show(session: LiveSession): () => void {
    this.#shown = session
    session.readBranch(true)
    void session.environment.load()
    void session.load()
    return () => {
      if (this.#shown === session) this.#shown = undefined
      session.unload()
      session.branch.leave()
    }
  }

  status(session: LiveSession): Status {
    return (
      deletionStatus(session.info) ??
      liveStatus(session.summary, this.issue, session.worktree, session.info.codeReview)
    )
  }

  /** The issue keeps this session from going on. */
  isStopped({ summary }: LiveSession): boolean {
    if (!this.issue || !summary || summary.status === 'working') return false
    return summary.problem === this.issue.problem.kind || !!summary.waitingMessages
  }

  closePopup(): void {
    this.#closed = this.issue?.id ?? ''
  }

  async openFolder(path: string): Promise<FolderAnswer> {
    if (!path) return { problem: 'Enter a folder path.' }
    const { data, problem, kind, errors } = await answerOf(
      this.client.POST('/api/v1/projects', { body: { folder: path } })
    )
    if (!data) {
      const repository = kind === 'repository-elsewhere' ? String(errors?.[0]?.value) : undefined
      return { problem, repository }
    }
    this.#projects = [data, ...this.#projects.filter(({ id }) => id !== data.id)]
    return { project: this.#names.get(data.id) }
  }

  #idOf(project: string): string | undefined {
    return [...this.#names].find(([, label]) => label === project)?.[0]
  }

  /** The lists are kept, so that the screen shows the last one while it asks again. */
  // eslint-disable-next-line svelte/prefer-svelte-reactivity -- each list is reactive itself
  readonly #skills = new Map<string, LiveSkills>()

  skillsOf(project: string): LiveSkills {
    const known = this.#skills.get(project)
    if (known) return known
    const skills = new LiveSkills(async () => {
      const projectId = this.#idOf(project)
      if (!projectId) return {}
      return answerOf(
        this.client.GET('/api/v1/projects/{projectId}/skills', { params: { path: { projectId } } })
      )
    })
    this.#skills.set(project, skills)
    return skills
  }

  async branches(project: string): Promise<BranchChoice> {
    const projectId = this.#idOf(project)
    if (!projectId) return { names: [], byDefault: '' }
    const { data } = await answerOf(
      this.client.GET('/api/v1/projects/{projectId}/branches', { params: { path: { projectId } } })
    )
    return { names: data?.branches ?? [], byDefault: data?.default ?? '' }
  }

  async sandboxConfig(
    project: string,
    runtime?: RuntimeChoice
  ): Promise<SandboxConfig | undefined> {
    const projectId = this.#idOf(project)
    if (!projectId) return undefined
    const { data } = await answerOf(
      this.client.GET('/api/v1/projects/{projectId}/sandbox-config', {
        params: { path: { projectId }, query: { runtime } }
      })
    )
    return data
  }

  async whyUnavailable(runtime: string): Promise<string> {
    const { data } = await answerOf(this.client.GET('/api/v1/sandbox-runtimes'))
    const found = data?.runtimes.find((one) => one.runtime === runtime)
    return found && !found.available ? (found.reason ?? 'it does not answer') : ''
  }

  async approveSandboxConfig(
    project: string,
    { revision }: SandboxConfig
  ): Promise<SandboxConfig | string> {
    const { data, problem } = await answerOf(
      this.client.POST('/api/v1/projects/{projectId}/sandbox-config/approve', {
        params: { path: { projectId: this.#idOf(project) ?? '' } },
        body: { revision }
      })
    )
    if (data) this.sandboxChanges++
    return data ?? problem ?? ''
  }

  async changeSandboxConfig(
    project: string,
    { revision }: SandboxConfig,
    settings: SandboxSettings
  ): Promise<SandboxConfig | SettingProblems | string> {
    const { data, problem, errors } = await answerOf(
      this.client.PUT('/api/v1/projects/{projectId}/sandbox-config', {
        params: { path: { projectId: this.#idOf(project) ?? '' } },
        body: { expectedRevision: revision, settings }
      })
    )
    if (data) this.sandboxChanges++
    return data ?? refusedFolders(errors) ?? problem ?? ''
  }

  async sandboxDefaults(): Promise<SandboxConfig | undefined> {
    const { data } = await answerOf(this.client.GET('/api/v1/sandbox-defaults'))
    return data && { ...data, approved: true }
  }

  async changeSandboxDefaults(
    { revision }: SandboxConfig,
    { image, runtime, memoryMb, cpus, hostClaudePath, skills, agents }: SandboxSettings
  ): Promise<SandboxConfig | SettingProblems | string> {
    const { data, problem, errors } = await answerOf(
      this.client.PUT('/api/v1/sandbox-defaults', {
        body: {
          expectedRevision: revision,
          settings: { image, runtime, memoryMb, cpus, hostClaudePath, skills, agents }
        }
      })
    )
    if (data) this.sandboxChanges++
    const path = errors?.find(({ location }) => location === 'body.settings.hostClaudePath')
    if (path?.message) return { hostClaudePath: sentence(path.message) }
    const refused = refusedFolders(errors)
    if (refused) return refused
    return data ? { ...data, approved: true } : (problem ?? '')
  }

  async start(
    project: string,
    { name, inProject, base, runtime, draft }: NewSession
  ): Promise<LiveSession | string> {
    const projectId = this.#idOf(project)
    if (!projectId) return 'Choose a project.'
    const { data, problem } = await answerOf(
      this.client.PUT('/api/v1/sessions/{sessionId}', {
        params: { path: { sessionId: crypto.randomUUID() } },
        body: inProject
          ? { projectId, name: name.trim(), location: 'project' }
          : {
              projectId,
              name,
              location: 'worktree',
              baseBranch: base,
              runtime: runtime || undefined
            }
      })
    )
    if (!data) return problem ?? ''
    const session = this.#keep(data)
    this.#projects = [
      ...this.#projects.filter(({ id }) => id === projectId),
      ...this.#projects.filter(({ id }) => id !== projectId)
    ]
    // From here on there is a session. What fails is shown in it.
    session.draft.text = draft.text
    session.draft.skill = draft.skill
    session.draft.adopt(draft.files)
    void this.#sendFirst(session, draft.choice)
    return session // Copying can take long, and the message can be changed there.
  }

  /** Sends the first message once its files are copied, unless something is wrong with one. */
  async #sendFirst(session: LiveSession, choice: ModelChoice): Promise<void> {
    const { text } = session.draft
    if ((choice.model || choice.effort) && !(await session.choose(choice))) return
    await session.draft.settled()
    // Whoever has begun to change the text sends it when it is done.
    if (session.draft.text === text) await session.send()
  }

  nameProblem(name: string, inProject = false): string {
    // The API knows the other rules.
    return name ? '' : `Enter a ${inProject ? 'session' : 'worktree'} name to start.`
  }

  async send(session: LiveSession): Promise<void> {
    if (session.archived && !(await this.restore(session))) return
    await session.send()
  }

  rename(session: LiveSession, name: string): Promise<string> {
    return session.change({ name })
  }

  archive(session: LiveSession): Promise<boolean> {
    return this.#setArchived(session, true)
  }

  restore(session: LiveSession): Promise<boolean> {
    return this.#setArchived(session, false)
  }

  async #setArchived(session: LiveSession, archived: boolean): Promise<boolean> {
    session.problem = await session.change({ archived })
    return !session.problem
  }

  /** The session stays until the list does not have it any more. */
  remove(session: LiveSession, signal?: AbortSignal): Promise<boolean> {
    return session.remove(signal)
  }

  /** Goes on in spite of the issue. */
  async retryIssue(): Promise<void> {
    if (!this.issue) return
    await answerOf(
      this.client.POST('/api/v1/issues/{issueId}/retry', {
        params: { path: { issueId: this.issue.id } }
      })
    )
  }

  // A renamed session still holds the name of its branch.
  protected override namesOf(session: LiveSession): string[] {
    return [session.name, session.info.branch ?? session.name]
  }

  async search(text: string, project: string, signal: AbortSignal): Promise<Found<LiveSession>[]> {
    const words = terms(text)
    await wait(SEARCH_MS)
    if (signal.aborted) return []
    const { data } = await answerOf(
      this.client.GET('/api/v1/search', { params: { query: { q: text.trim() } }, signal })
    )
    const has = (value: string) => words.every((word) => value.toLowerCase().includes(word))
    return this.sessions
      .filter((session) => !isLeaving(session) && (!project || session.project === project))
      .map((session) => ({
        session,
        lines: (data?.matches ?? [])
          .filter(({ sessionId }) => sessionId === session.id)
          .map((match) => match.text)
      }))
      .filter(({ session, lines }) => lines.length || has(`${session.name} ${session.project}`))
      .sort(
        (a, b) =>
          Number(has(b.session.name)) - Number(has(a.session.name)) ||
          b.session.updatedAt - a.session.updatedAt
      )
  }

  lines(session: LiveSession): string[] {
    return [this.status(session).text ?? '']
  }
}

/** A failure that already has words for people. */
class Problem extends Error {}
