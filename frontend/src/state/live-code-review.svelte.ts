import type { ApiClient } from '../api/client'
import type { Schemas } from '../api/events'
import { answerOf } from '../api/request'
import type { Branch } from './branch.svelte'
import { age } from './status'
import type { CodeReview, CommitMessage, ReviewItem } from './types'

type State = Schemas['CodeReviewState']

/** What a code review needs of its session. */
interface Host {
  readonly client: ApiClient
  readonly sessionId: string
}

/** The code review of a live session, as its host has described it. It fills in the branch's. */
export class LiveCodeReview {
  /** Where it is in the browser. */
  url = $state('')
  /** Feedback is on its way. */
  sending = $state(false)
  /** What the API says about the host. Every answer brings it again. */
  #hostProblem = $state('')
  /** These are told once, so they stay until the person does the next thing. */
  #sendProblem = $state('')
  #retargetProblem = $state('')
  /** Why the last thing asked did not work. */
  readonly problem = $derived(this.#sendProblem || this.#retargetProblem || this.#hostProblem)
  /** Whether the problem is that it goes into another branch, which can be tried again. */
  readonly canRetarget = $derived(!!this.#hostProblem && !this.#sendProblem)

  /** The page that a person looks at asks the host. The first answer may be from before. */
  #loads = 0
  /** Items from outside the project whose tick was taken away once. */
  readonly #unticked: string[] = []
  readonly #branch: Branch
  readonly #host: Host

  constructor(branch: Branch, host: Host) {
    this.#branch = branch
    this.#host = host
  }

  /** Reads what the API knows. With `ask`, it asks the host first. */
  async load(ask = false): Promise<void> {
    const load = ++this.#loads
    const { data } = await answerOf(
      this.#host.client.GET('/api/v1/sessions/{sessionId}/code-review', {
        params: { ...this.#params(), query: { ask } }
      })
    )
    // Without an answer, what is shown stays. Branch says it if it cannot be read either.
    if (load === this.#loads && data) this.#take(data)
  }

  /** Opens one for exactly what is on the screen. Returns the problem. */
  create(
    { subject, body, draft }: CommitMessage & { draft: boolean },
    expected: Schemas['ExpectedBranch']
  ): Promise<string> {
    return this.#do(
      this.#host.client.POST('/api/v1/sessions/{sessionId}/code-review', {
        params: this.#params(),
        body: { title: subject, body, draft, expected }
      })
    )
  }

  /** Sends feedback to Claude. */
  async send(itemIds: string[]): Promise<void> {
    if (this.sending) return
    this.sending = true
    this.#sendProblem = await this.#do(
      this.#host.client.POST('/api/v1/sessions/{sessionId}/code-review/feedback', {
        params: this.#params(),
        body: { messageId: crypto.randomUUID(), itemIds }
      })
    )
    this.sending = false
  }

  /** Tries again to let it go into the source branch. */
  async retarget(): Promise<void> {
    this.#retargetProblem = await this.#do(
      this.#host.client.POST('/api/v1/sessions/{sessionId}/code-review/retarget', {
        params: this.#params()
      })
    )
  }

  async #do(call: Parameters<typeof answerOf<State>>[0]): Promise<string> {
    this.#sendProblem = this.#retargetProblem = ''
    const { data, problem = '' } = await answerOf(call)
    this.#loads++ // Whatever was read in the meantime is older than this answer.
    if (data) this.#take(data)
    else void this.load() // Such as after somebody has changed it.
    return problem
  }

  #take(state: State): void {
    const branch = this.#branch
    const outside = state.feedback.filter(({ outside }) => outside)
    for (const { id } of outside.filter(({ id }) => !this.#unticked.includes(id))) {
      this.#unticked.push(id)
      branch.skipped.add(id)
    }
    this.url = state.codeReview?.url ?? ''
    this.#hostProblem = state.problem ?? ''
    branch.hasCodeReviews = ['ready', 'unreachable'].includes(state.availability)
    branch.reviewHint = hintOf(state)
    branch.reviewDraft = { subject: state.draftText.title, body: state.draftText.body }
    branch.baseMissing = state.baseMissing
    branch.retargets = state.retargets ?? ''
    branch.review = reviewFrom(state)
  }

  #params() {
    return { path: { sessionId: this.#host.sessionId } }
  }
}

function hintOf({ availability, host, checkedAt }: State): string {
  if (availability === 'ready') return ''
  const hint = host.hint ?? ''
  if (availability !== 'unreachable' || !checkedAt) return hint
  const time = new Date(checkedAt).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' })
  return `${hint} What is shown is from ${time}.`
}

function reviewFrom({ codeReview, host, checks, feedback }: State): CodeReview | undefined {
  if (!codeReview) return undefined
  const { reference, title, draft, status, decision, needsRebase } = codeReview
  return {
    reference,
    host: host.name,
    title,
    draft,
    state: status === 'open' && decision === 'approved' ? 'approved' : status,
    awaited: decision === 'awaited' || decision === 'changes_requested',
    checks,
    needsRebase,
    items: feedback.map(itemFrom)
  }
}

function itemFrom({ at, ...item }: Schemas['ReviewFeedback']): ReviewItem {
  const since = age(Date.parse(at))
  return { ...item, when: since ? `${since} ago` : 'just now' }
}
