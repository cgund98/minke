import { untrack } from 'svelte'
import type { ApiClient } from '../api/client'
import type { Schemas } from '../api/events'
import { answerOf } from '../api/request'
import { Activity, type SubagentWork } from './activity.svelte'
import { callFrom, type Call, type CallDetail } from './calls'
import { callGroupsIn, messagesFrom } from './chat-messages'
import { Draft } from './draft.svelte'
import { LiveBranch } from './live-branch.svelte'
import { LiveEnvironment } from './live-environment.svelte'
import { LiveFile } from './live-file.svelte'
import { LiveFiles } from './live-files.svelte'
import { errorOf, worktreeError } from './session-error'
import { Sidebar } from './sidebar.svelte'
import { applyChange, mergeRows, type LiveList } from './live-list'
import type { Model, ModelChoice, Session } from './types'

interface Chat extends LiveList<Schemas['ChatRow']> {
  /** Where the page before the first row ends. */
  older?: string
}

/** What a session needs of the workspace. */
interface Host {
  readonly client: ApiClient
  /** What the project is called. */
  projectName: (id: string) => string
}

/** A session of the API, with its chat while a screen shows it. */
export class LiveSession implements Session {
  readonly id: string
  readonly draft = new Draft()
  readonly sidebar = new Sidebar()
  readonly branch: LiveBranch
  readonly environment: LiveEnvironment
  readonly activity: Activity
  readonly files = new LiveFiles((folder) =>
    answerOf(
      this.#host.client.GET('/api/v1/sessions/{sessionId}/files', {
        params: { ...this.#params(), query: { folder } }
      })
    )
  )
  info = $state.raw<Schemas['Session']>()!
  /** What the agent does, from the overview. */
  summary = $state.raw<Schemas['SessionSummary']>()
  /** Why the last thing that the person asked for did not work. */
  problem = $state('')
  /** What the API has refused to delete, because it is more than the person was told. */
  losses = $state.raw<{ files: number; commits: number }>()

  #chat = $state.raw<Chat>()
  /** Changes that came while the chat was being loaded. */
  #waiting?: Schemas['ChatChangedPayload'][]
  #loads = 0
  /** The files that have a window. */
  // eslint-disable-next-line svelte/prefer-svelte-reactivity -- each file is reactive itself
  readonly #openFiles = new Map<string, LiveFile>()
  /** A message that may have arrived although sending it failed. */
  #unsure?: { id: string; text: string }
  readonly #host: Host

  constructor(info: Schemas['Session'], host: Host) {
    this.id = info.id
    this.info = info
    this.#host = host
    // eslint-disable-next-line @typescript-eslint/no-this-alias -- for the getters
    const session = this
    this.branch = new LiveBranch(info.branch, info.baseBranch, {
      sessionId: info.id,
      get client() {
        return host.client
      },
      get working() {
        return session.working
      },
      tell: (text) => void session.say(text),
      branches: async () => {
        const path = { projectId: session.info.projectId }
        const { data } = await answerOf(
          host.client.GET('/api/v1/projects/{projectId}/branches', { params: { path } })
        )
        return data?.branches ?? []
      }
    })
    this.environment = new LiveEnvironment({
      sessionId: info.id,
      get client() {
        return host.client
      }
    })
    this.activity = new Activity(
      {
        get groups() {
          return callGroupsIn(session.messages)
        },
        get hasOlder() {
          return session.hasOlder
        },
        get working() {
          return session.#mayWork
        },
        loadOlder: () => session.loadOlder(),
        detail: (call) => session.#detail(call),
        inner: (call) => session.#callsInside(call),
        find: (text) => session.#findCalls(text)
      },
      this.sidebar
    )
  }

  readonly project = $derived.by(() => this.#host.projectName(this.info.projectId))
  readonly name = $derived(this.info.name)
  readonly archived = $derived(this.info.archived)
  readonly updatedAt = $derived(Date.parse(this.summary?.since ?? this.info.createdAt))

  readonly working = $derived(['working', 'setting_up'].includes(this.summary?.status ?? ''))
  /** Subagents in the background go on while Claude waits for an answer. */
  readonly #mayWork = $derived.by(() => this.working || !!this.head?.requests?.length)
  readonly worktree = $derived(this.info.worktree)

  /** What deleting the session would lose, as far as it is known. */
  readonly atRisk = $derived(
    this.losses ?? { files: this.worktree.summary?.files ?? 0, commits: 0 }
  )

  readonly loaded = $derived(!!this.#chat)
  readonly head = $derived(this.#chat?.rows.find((row) => row.head)?.head)
  readonly #waitingRows = $derived((this.#chat?.rows ?? []).filter(({ item }) => item?.delivery))
  /** What went wrong and is not solved yet. */
  readonly error = $derived(
    worktreeError(this.info) ??
      errorOf(
        this.head,
        this.#waitingRows.flatMap(({ item }) => item ?? [])
      )
  )
  /** What Claude has. */
  readonly messages = $derived.by(() => {
    const said = (this.#chat?.rows ?? []).filter(({ item }) => item && !item.delivery)
    // The newest error is in the conversation too. While it is open, it is shown once.
    if (this.head?.problem && this.error && said.at(-1)?.item?.kind === 'error') said.pop()
    return messagesFrom(said, this.info.folder)
  })
  /** What Claude does not have yet. */
  readonly waiting = $derived(messagesFrom(this.#waitingRows))
  readonly hasOlder = $derived(!!this.#chat?.older)
  /** Some messages do not get to Claude by themselves. */
  readonly held = $derived(this.#waitingRows.some(({ item }) => item?.delivery === 'held'))
  readonly models = $derived.by((): Model[] =>
    (this.head?.models ?? []).map(({ id, name, efforts }) => ({ id, name, efforts: efforts ?? [] }))
  )
  readonly choice = $derived.by((): ModelChoice => ({
    model: this.head?.model ?? '',
    effort: this.head?.effort ?? ''
  }))

  /** Gets the newest part of the chat. From then on, apply keeps it up to date. */
  async load(): Promise<void> {
    const load = ++this.#loads
    this.#waiting = []
    const { data, problem } = await answerOf(
      this.#host.client.GET('/api/v1/sessions/{sessionId}/chat', { params: this.#params() })
    )
    if (load !== this.#loads) return // Another one has begun, or the chat was closed.
    const waiting = this.#waiting
    this.#waiting = undefined
    if (!data) {
      this.problem = problem ?? ''
      return
    }
    const older = data.rows.find((row) => row.head)?.head?.olderCursor
    this.#chat = {
      listId: data.listId ?? '',
      revision: data.revision ?? 0,
      rows: inOrder(data.rows),
      older
    }
    for (const change of waiting) this.apply(change)
  }

  /** Forgets the chat, which nobody looks at. */
  unload(): void {
    this.#loads++
    this.#waiting = undefined
    this.#chat = undefined
  }

  /** Follows a change of the chat. */
  apply(change: Schemas['ChatChangedPayload']): void {
    if (this.#waiting) this.#waiting.push(change)
    else if (this.#chat) {
      const next = applyChange(this.#chat, change)
      if (next) this.#chat = { ...next, rows: inOrder(next.rows) }
      else void this.load()
    }
  }

  /** Returns whether there is more of the conversation now. */
  async loadOlder(): Promise<boolean> {
    const before = this.#chat?.older
    if (!before) return false
    const { data, problem } = await answerOf(
      this.#host.client.GET('/api/v1/sessions/{sessionId}/chat', {
        params: { ...this.#params(), query: { before } }
      })
    )
    if (this.#chat?.older !== before) return false
    if (!data) {
      this.problem = problem ?? ''
      void this.load() // The conversation may have gone on from an earlier point.
      return false
    }
    this.#chat = {
      ...this.#chat,
      rows: inOrder(mergeRows(data.rows, this.#chat.rows)),
      older: data.olderCursor
    }
    return true
  }

  async #detail({ key, inside }: Call): Promise<CallDetail | undefined> {
    const { data } = await answerOf(
      this.#host.client.GET('/api/v1/sessions/{sessionId}/chat/{key}', {
        params: { path: { sessionId: this.id, key }, query: { inside } }
      })
    )
    return data?.item && { input: data.item.tool?.input ?? '', result: data.item.result }
  }

  async #callsInside(agent: Call): Promise<SubagentWork | undefined> {
    const { data } = await answerOf(
      this.#host.client.GET('/api/v1/sessions/{sessionId}/chat/{key}/calls', {
        params: { path: { sessionId: this.id, key: agent.key } }
      })
    )
    if (!data) return undefined
    const goesOn = this.activity.goesOn(agent)
    const calls = data.rows.flatMap((row): Call[] => {
      const call = callFrom(row, this.info.folder)
      if (!call) return []
      const state = call.state === 'stopped' && goesOn ? 'running' : call.state
      return [{ ...call, inside: agent.key, state }]
    })
    return { calls, said: data.said }
  }

  async #findCalls(text: string): Promise<string[] | undefined> {
    const { data } = await answerOf(
      this.#host.client.GET('/api/v1/sessions/{sessionId}/calls', {
        params: { ...this.#params(), query: { text } }
      })
    )
    return data?.calls.map(({ key }) => key)
  }

  /** Sends what is in the message box. When that fails, the text is back in the box. */
  async send(): Promise<void> {
    const text = this.draft.text.trim()
    if (!text) return
    this.draft.text = ''
    const id = this.#unsure?.text === text ? this.#unsure.id : crypto.randomUUID()
    this.#unsure = undefined
    if (await this.say(text, id)) return
    this.#unsure = { id, text }
    this.draft.text = [text, this.draft.text].filter(Boolean).join('\n')
  }

  /** Sends a text, whatever is in the message box. */
  say(text: string, id: string = crypto.randomUUID()): Promise<boolean> {
    return this.#do(
      this.#host.client.PUT('/api/v1/sessions/{sessionId}/messages/{messageId}', {
        params: { path: { sessionId: this.id, messageId: id } },
        body: { text }
      })
    )
  }

  /** Looks at the worktree again, brings it back if it can, and then sends what waited for it. */
  async restoreWorktree(): Promise<void> {
    this.problem = ''
    const { data, problem = '' } = await answerOf(
      this.#host.client.POST('/api/v1/sessions/{sessionId}/worktree/restore', {
        params: this.#params()
      })
    )
    this.problem = problem
    if (!data) return
    this.info = data
    if (data.worktree.condition !== 'ready') return
    this.readBranch()
    if (this.head?.hold === 'setup_failed') await this.release()
  }

  stop(): Promise<boolean> {
    return this.#do(
      this.#host.client.POST('/api/v1/sessions/{sessionId}/turn/stop', { params: this.#params() })
    )
  }

  /** Asks Claude to go on with a turn that was cut. */
  goOn(): Promise<boolean> {
    return this.#do(
      this.#host.client.POST('/api/v1/sessions/{sessionId}/turn/continue', {
        params: this.#params()
      })
    )
  }

  /** Sends the messages that are held. */
  release(): Promise<boolean> {
    return this.#do(
      this.#host.client.POST('/api/v1/sessions/{sessionId}/messages/release', {
        params: this.#params()
      })
    )
  }

  answer(requestId: string, answer: Schemas['RequestAnswer']): Promise<boolean> {
    return this.#do(
      this.#host.client.PUT('/api/v1/sessions/{sessionId}/requests/{requestId}/answer', {
        params: { path: { sessionId: this.id, requestId } },
        body: answer
      })
    )
  }

  choose({ model, effort }: ModelChoice): Promise<boolean> {
    return this.#do(
      this.#host.client.PATCH('/api/v1/sessions/{sessionId}/agent', {
        params: this.#params(),
        body: { model, effort }
      })
    )
  }

  /** Changes the name, or moves the session to or from the archive. Returns the problem. */
  async change(changes: Schemas['SessionChanges']): Promise<string> {
    const { data, problem = '' } = await answerOf(
      this.#host.client.PATCH('/api/v1/sessions/{sessionId}', {
        params: this.#params(),
        body: changes
      })
    )
    if (data) this.info = data
    return problem
  }

  /**
   * Reads the branch again, if there is one to read. With `ask`, also asks the host of its code
   * review, because the person may come from there.
   */
  readBranch(ask = false): void {
    if (this.worktree.condition !== 'ready') return
    void this.branch.load(this.sidebar.shows('branch'))
    if (ask) void this.branch.codeReview.load(true)
  }

  /** A file of the worktree. What was read of it is kept as long as it has a window. */
  file(path: string): LiveFile {
    const known = this.#openFiles.get(path)
    if (known) return known
    for (const other of this.#openFiles.keys())
      if (!untrack(() => this.sidebar.paneOf(`file:${other}`))) this.#openFiles.delete(other)
    const file = new LiveFile((unless) =>
      answerOf(
        this.#host.client.GET('/api/v1/sessions/{sessionId}/files/content', {
          params: { ...this.#params(), query: { path, unless } }
        })
      )
    )
    this.#openFiles.set(path, file)
    return file
  }

  /**
   * Deletes the session and its worktree. If that would lose more than `atRisk` has said, nothing
   * is deleted, and `losses` says how much it is.
   */
  async remove(): Promise<boolean> {
    this.problem = ''
    const told = this.atRisk
    this.losses = undefined
    // Minke does not touch a folder that is not its own, or that it cannot reach.
    const leaves = ['unrecognized', 'project_missing'].includes(this.worktree.condition)
    const { problem = '', kind, errors } = await this.#delete(leaves ? 'keep' : 'remove')
    this.problem = problem
    if (kind === 'worktree-has-changes') {
      const count = (what: string) =>
        Number(errors?.find(({ location }) => location === what)?.value ?? 0)
      const losses = { files: count('files'), commits: count('commits') }
      if (losses.files !== told.files || losses.commits !== told.commits) {
        this.problem = ''
        this.losses = losses
        return false
      }
      this.problem = (await this.#delete('discard')).problem ?? ''
    }
    return !this.problem
  }

  #delete(worktree: 'remove' | 'discard' | 'keep') {
    return answerOf(
      this.#host.client.DELETE('/api/v1/sessions/{sessionId}', {
        params: { ...this.#params(), query: { worktree } }
      })
    )
  }

  async #do(call: Parameters<typeof answerOf>[0]): Promise<boolean> {
    this.problem = ''
    const { problem = '' } = await answerOf(call)
    this.problem = problem
    return !problem
  }

  #params() {
    return { path: { sessionId: this.id } }
  }
}

const inOrder = (rows: Schemas['ChatRow'][]) => rows.toSorted((a, b) => a.order - b.order)
