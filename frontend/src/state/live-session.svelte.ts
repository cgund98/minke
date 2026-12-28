import { untrack } from 'svelte'
import type { ApiClient } from '../api/client'
import type { Schemas } from '../api/events'
import { answerOf, type Answer } from '../api/request'
import { openIn, type AppId } from '../infra/shell'
import { Activity, type SubagentWork } from './activity.svelte'
import { callFrom, type Call, type CallDetail } from './calls'
import { callGroupsIn, messagesFrom } from './chat-messages'
import { Draft, type DraftFile } from './draft.svelte'
import { LiveBranch } from './live-branch.svelte'
import { LiveEnvironment } from './live-environment.svelte'
import { LiveFile } from './live-file.svelte'
import { LiveFiles } from './live-files.svelte'
import { LiveSkills } from './live-skills.svelte'
import { errorOf, worktreeError } from './session-error'
import { LiveTerminal } from './live-terminal.svelte'
import {
  isTerminal,
  Sidebar,
  terminalOf,
  terminalWindow,
  type TerminalWindow
} from './sidebar.svelte'
import { applyChange, mergeRows, type LiveList } from './live-list'
import type { ModelChoice, Session } from './types'

interface Chat extends LiveList<Schemas['ChatRow']> {
  /** Where the page before the first row ends. */
  older?: string
}

/** What becomes of the worktree of a session that is deleted. */
type Removal = 'remove' | 'discard' | 'keep'

/** What a session needs of the workspace. */
interface Host {
  readonly client: ApiClient
  /** What the project is called. */
  projectName: (id: string) => string
}

/** A session of the API, with its chat while a screen shows it. */
export class LiveSession implements Session {
  readonly id: string
  readonly draft = new Draft(undefined, {
    copy: (file, signal) => this.#copy(file, signal),
    forget: ({ id }) =>
      void answerOf(
        this.#host.client.DELETE('/api/v1/sessions/{sessionId}/attachments/{attachmentId}', {
          params: { path: { sessionId: this.id, attachmentId: id } }
        })
      )
  })
  readonly sidebar = new Sidebar((id) => {
    if (isTerminal(id)) void this.#closeTerminal(id)
  })
  /** What a message can ask for. Read when the list is opened. */
  readonly skills = new LiveSkills(() =>
    answerOf(
      this.#host.client.GET('/api/v1/sessions/{sessionId}/skills', { params: this.#params() })
    )
  )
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
  // eslint-disable-next-line svelte/prefer-svelte-reactivity -- each file is reactive itself
  readonly #skillFiles = new Map<string, LiveFile>()
  /** The terminals that have a window. */
  // eslint-disable-next-line svelte/prefer-svelte-reactivity -- each terminal is reactive itself
  readonly #terminals = new Map<string, LiveTerminal>()
  /** A message that may have arrived although sending it failed. */
  #unsure?: { id: string; content: string }
  readonly #host: Host

  constructor(info: Schemas['Session'], host: Host) {
    this.id = info.id
    this.info = info
    this.#host = host
    // eslint-disable-next-line @typescript-eslint/no-this-alias -- for the getters
    const session = this
    this.branch = new LiveBranch(info.branch ?? '', info.baseBranch ?? '', {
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
    this.#restoreTerminals()
  }

  /** Shells that run without a tab would go on unseen, so after a reload each gets its own back. */
  #restoreTerminals(): void {
    if (!this.info.terminals.length) return
    const windows = this.info.terminals.map(terminalWindow)
    for (const { id } of this.info.terminals) this.#terminals.set(id, this.#newTerminal(id, true))
    this.sidebar.top.tabs = windows
    this.sidebar.top.active = windows[0]
    this.sidebar.open = true
  }

  readonly project = $derived.by(() => this.#host.projectName(this.info.projectId))
  readonly name = $derived(this.info.name)
  readonly archived = $derived(this.info.archived)
  readonly deletion = $derived(this.info.deletion)
  readonly updatedAt = $derived(Date.parse(this.summary?.since ?? this.info.createdAt))

  readonly working = $derived(['working', 'setting_up'].includes(this.summary?.status ?? ''))
  /** Subagents in the background go on while Claude waits for an answer. */
  readonly #mayWork = $derived.by(() => this.working || !!this.head?.requests?.length)
  /** Whether the folder is there. Of a session in the project's folder, this says no more. */
  readonly worktree = $derived(this.info.worktree)
  /**
   * Otherwise it works in the project's own folder. The branch there is the person's, so Minke shows
   * neither that nor a code review, and the API refuses to be asked. It does not follow from where
   * the session runs: one on this computer can have a worktree.
   */
  readonly hasWorktree = $derived(this.info.location === 'worktree')
  /** Counts how often something may have changed the files. */
  looks = $state(0)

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
  readonly choice = $derived.by((): ModelChoice => ({
    model: this.head?.model ?? '',
    effort: this.head?.effort ?? ''
  }))

  /** What fills the context, as Claude said last. */
  readonly usage = $derived(this.head?.contextUsage)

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

  /** Sends what is in the message box. When that fails, it is back in the box. */
  async send(): Promise<void> {
    const { files, blocked, skill } = this.draft
    const text = this.draft.text.trim()
    if ((!text && !files.length && !skill) || blocked) return
    this.draft.text = ''
    this.draft.files = []
    this.draft.skill = undefined
    const attachments = files.map((file) => file.id)
    const content = JSON.stringify([text, attachments, skill?.name])
    const id = this.#unsure?.content === content ? this.#unsure.id : crypto.randomUUID()
    this.#unsure = undefined
    const { problem = '', kind } = await this.#put(id, text, attachments, skill?.name)
    this.problem = problem
    if (!problem) return
    this.#unsure = { id, content }
    this.draft.skill ??= skill
    this.draft.text = [text, this.draft.text].filter(Boolean).join('\n')
    this.draft.files = [...files, ...this.draft.files]
    if (kind !== 'attachment-not-found') return
    // Copies that wait for long are deleted. The files are still here.
    for (const file of files) {
      file.state = 'failed'
      file.problem = problem
    }
  }

  /** Sends a text, whatever is in the message box. */
  async say(text: string): Promise<boolean> {
    const { problem = '' } = await this.#put(crypto.randomUUID(), text)
    this.problem = problem
    return !problem
  }

  #put(messageId: string, text: string, attachments?: string[], skill?: string) {
    this.problem = ''
    return answerOf(
      this.#host.client.PUT('/api/v1/sessions/{sessionId}/messages/{messageId}', {
        params: { path: { sessionId: this.id, messageId } },
        body: { text, attachments, skill }
      })
    )
  }

  async #copy({ id, name, content }: DraftFile, signal: AbortSignal): Promise<string> {
    const { problem = '' } = await answerOf(
      this.#host.client.PUT('/api/v1/sessions/{sessionId}/attachments/{attachmentId}', {
        params: { path: { sessionId: this.id, attachmentId: id }, query: { name } },
        headers: { 'Content-Type': 'application/octet-stream' },
        body: content as unknown as string, // OpenAPI has no type for a file.
        bodySerializer: (body) => body,
        signal
      })
    )
    return problem
  }

  /** Returns a picture that was sent, or why there is none, or nothing when that is unclear. */
  async picture(id: string): Promise<Blob | string | undefined> {
    const { data, kind } = await answerOf(
      this.#host.client.GET('/api/v1/sessions/{sessionId}/attachments/{attachmentId}/picture', {
        params: { path: { sessionId: this.id, attachmentId: id } },
        parseAs: 'blob'
      })
    )
    return data ?? (kind === 'attachment-not-found' ? 'No longer there' : undefined)
  }

  /** The same for a picture as it is in the worktree now. */
  async worktreePicture(path: string): Promise<Blob | string | undefined> {
    const { data, kind } = await answerOf(
      this.#host.client.GET('/api/v1/sessions/{sessionId}/files/picture', {
        params: { ...this.#params(), query: { path } },
        parseAs: 'blob'
      })
    )
    return data ?? (kind === 'picture-not-found' ? 'No longer there' : undefined)
  }

  /** Reads a file that was sent. */
  attachment(id: string): Promise<Answer<Schemas['AttachmentContent']>> {
    return answerOf(
      this.#host.client.GET('/api/v1/sessions/{sessionId}/attachments/{attachmentId}', {
        params: { path: { sessionId: this.id, attachmentId: id } }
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

  /** Opens the worktree, or a file in it, in another app. */
  async openIn(app: AppId, file?: string): Promise<void> {
    this.problem = ''
    try {
      await openIn(app, this.info.folder, file)
    } catch (error) {
      this.problem = String(error)
    }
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
    this.looks++
    if (!this.hasWorktree) return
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

  /** The SKILL.md of a skill, as it is now. */
  skillFile(name: string): LiveFile {
    const known = this.#skillFiles.get(name)
    if (known) return known
    const file = new LiveFile(async () => {
      const { data, problem } = await answerOf(
        this.#host.client.GET('/api/v1/sessions/{sessionId}/skills/{name}/file', {
          params: { path: { sessionId: this.id, name } }
        })
      )
      if (!data) return { problem }
      // Without a version of its own, the text says whether it changed.
      return { data: { kind: 'text', text: data.text, version: data.text } }
    })
    this.#skillFiles.set(name, file)
    return file
  }

  terminal(window: TerminalWindow): LiveTerminal {
    const { id } = terminalOf(window)
    const known = this.#terminals.get(id)
    if (known) return known
    const terminal = untrack(() => this.#newTerminal(id))
    this.#terminals.set(id, terminal)
    return terminal
  }

  #newTerminal(id: string, opened = false): LiveTerminal {
    const host = this.#host
    return new LiveTerminal(
      id,
      {
        sessionId: this.id,
        get client() {
          return host.client
        }
      },
      opened
    )
  }

  async #closeTerminal(window: TerminalWindow): Promise<void> {
    const { id } = terminalOf(window)
    const terminal = this.#terminals.get(id)
    this.#terminals.delete(id)
    const problem = await terminal?.close()
    if (problem) this.problem = `A terminal could not be closed. ${problem}`
  }

  /**
   * Begins to delete the session and its worktree. If that would lose more than `atRisk` has said,
   * nothing is deleted, and `losses` says how much it is. Events tell the rest.
   */
  async remove(signal?: AbortSignal): Promise<boolean> {
    this.problem = ''
    const told = this.atRisk
    this.losses = undefined
    // Minke does not touch a folder that is not its own, or that it cannot reach.
    const leaves = ['unrecognized', 'project_missing'].includes(this.worktree.condition)
    const { problem = '', kind, errors } = await this.#delete(leaves ? 'keep' : 'remove', signal)
    if (signal?.aborted) return false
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
      const { problem = '' } = await this.#delete('discard', signal)
      if (signal?.aborted) return false
      this.problem = problem
    }
    // An event may have said more already.
    if (!this.problem && !this.deletion) this.setDeletion({ state: 'working', canCancel: false })
    return !this.problem
  }

  setDeletion(deletion?: Schemas['Deletion']): void {
    this.info = { ...this.info, deletion }
  }

  /** Tries again to delete the session, or says what is to become of its worktree now. */
  async goOnDeleting(worktree: Removal): Promise<void> {
    this.problem = ''
    const { problem = '', kind } = await this.#delete(worktree)
    // With more changes than the page has named, nothing is deleted. An event brings the new ones.
    if (kind !== 'worktree-has-changes') this.problem = problem
  }

  /** Makes a session that is being deleted an ordinary one again, if that is still possible. */
  keep(): Promise<boolean> {
    return this.#do(
      this.#host.client.POST('/api/v1/sessions/{sessionId}/deletion/cancel', {
        params: this.#params()
      })
    )
  }

  #delete(worktree: Removal, signal?: AbortSignal) {
    return answerOf(
      this.#host.client.DELETE('/api/v1/sessions/{sessionId}', {
        params: { ...this.#params(), query: { worktree } },
        signal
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
