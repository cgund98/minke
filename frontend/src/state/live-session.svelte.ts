import type { ApiClient } from '../api/client'
import type { Schemas } from '../api/events'
import { answerOf } from '../api/request'
import { messagesFrom } from './chat-messages'
import { Draft } from './draft.svelte'
import { errorOf } from './session-error'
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
  info = $state.raw<Schemas['Session']>()!
  /** What the agent does, from the overview. */
  summary = $state.raw<Schemas['SessionSummary']>()
  /** Why the last thing that the person asked for did not work. */
  problem = $state('')

  #chat = $state.raw<Chat>()
  /** Changes that came while the chat was being loaded. */
  #waiting?: Schemas['ChatChangedPayload'][]
  #loads = 0
  /** A message that may have arrived although sending it failed. */
  #unsure?: { id: string; text: string }
  readonly #host: Host

  constructor(info: Schemas['Session'], host: Host) {
    this.id = info.id
    this.info = info
    this.#host = host
  }

  readonly project = $derived.by(() => this.#host.projectName(this.info.projectId))
  readonly name = $derived(this.info.name)
  readonly archived = $derived(this.info.archived)
  readonly updatedAt = $derived(Date.parse(this.summary?.since ?? this.info.createdAt))

  readonly loaded = $derived(!!this.#chat)
  readonly head = $derived(this.#chat?.rows.find((row) => row.head)?.head)
  readonly #waitingRows = $derived((this.#chat?.rows ?? []).filter(({ item }) => item?.delivery))
  /** What went wrong and is not solved yet. */
  readonly error = $derived(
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
    return messagesFrom(said)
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

  async loadOlder(): Promise<void> {
    const before = this.#chat?.older
    if (!before) return
    const { data, problem } = await answerOf(
      this.#host.client.GET('/api/v1/sessions/{sessionId}/chat', {
        params: { ...this.#params(), query: { before } }
      })
    )
    if (this.#chat?.older !== before) return
    if (data)
      this.#chat = {
        ...this.#chat,
        rows: inOrder(mergeRows(data.rows, this.#chat.rows)),
        older: data.olderCursor
      }
    else {
      this.problem = problem ?? ''
      void this.load() // The conversation may have gone on from an earlier point.
    }
  }

  /** Sends what is in the message box. When that fails, the text is back in the box. */
  async send(): Promise<void> {
    const text = this.draft.text.trim()
    if (!text) return
    this.draft.text = ''
    const id = this.#unsure?.text === text ? this.#unsure.id : crypto.randomUUID()
    this.#unsure = undefined
    const sent = await this.#do(
      this.#host.client.PUT('/api/v1/sessions/{sessionId}/messages/{messageId}', {
        params: { path: { sessionId: this.id, messageId: id } },
        body: { text }
      })
    )
    if (sent) return
    this.#unsure = { id, text }
    this.draft.text = [text, this.draft.text].filter(Boolean).join('\n')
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

  async remove(): Promise<boolean> {
    return this.#do(
      this.#host.client.DELETE('/api/v1/sessions/{sessionId}', { params: this.#params() })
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
