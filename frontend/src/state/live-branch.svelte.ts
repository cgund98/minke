import type { ApiClient } from '../api/client'
import type { Schemas } from '../api/events'
import { answerOf, type Answer } from '../api/request'
import { Branch, type Writing } from './branch.svelte'
import { replacesOrigin, type BranchGit, type Ship, type Written } from './branch-steps'
import type { Commit, CommitMessage, FileChange } from './types'

type State = Schemas['BranchState']
type Scope = 'all' | 'uncommitted' | 'push' | (string & {})

/** How long to wait before looking again, while something else is still at work in the worktree. */
const AGAIN_MS = 1_500

/** What a branch needs of its session. */
interface Host {
  readonly client: ApiClient
  readonly sessionId: string
  /** Whether Claude is at work. */
  readonly working: boolean
  /** Sends a message to Claude. */
  tell: (text: string) => void
}

type Steps = Omit<Schemas['BranchSteps'], 'expected'>

const SHAPES = { add: 'commit', into: 'fold', one: 'squash' } as const
/** What of the person's texts a step uses up, or makes pointless. */
const USED = { commit: ['add'], fold: ['add'], squash: ['add', 'one'], reword: [] } as const
const DOING = {
  commit: 'Committing',
  fold: 'Folding in',
  squash: 'Squashing',
  reword: 'Saving the message'
} as const

/** The branch of a live session, as the API has read it, and the steps on it. */
export class LiveBranch extends Branch implements BranchGit {
  override readonly hasPullRequests = false
  /** False until it was read once. */
  known = $state(false)
  /** Counts how often it was read. What else depends on the files is out of date then. */
  reads = $state(0)
  /** Why it could not be read. */
  unreadable = $state('')

  #state = $state.raw<State>()
  /** What this window has asked for. */
  #doing = $state('')
  #reading = 0
  #again?: ReturnType<typeof setTimeout>
  /** The steps that a commit hook has stopped. */
  #stopped?: Steps
  readonly #host: Host

  constructor(name: string, base: string, host: Host) {
    super(name, base)
    this.#host = host
  }

  get locked(): boolean {
    return !!this.busy || !!this.blocked || !!this.#state?.agentWorks || this.#host.working
  }

  drafted(writing: Writing): CommitMessage {
    const draft = writing === 'one' ? this.#state?.squashDraft : this.#state?.commitDraft
    return draft ?? { subject: '', body: '' }
  }

  /** Reads the branch. Call it when something may have changed. */
  async load(): Promise<void> {
    if (this.#doing) return // The step's answer is newer.
    const read = ++this.#reading
    const answer = await answerOf(
      this.#host.client.GET('/api/v1/sessions/{sessionId}/branch', { params: this.#params() })
    )
    if (read !== this.#reading) return // Another one, or a step, has begun since.
    this.unreadable = answer.problem ?? ''
    if (answer.data) this.#take(answer.data)
  }

  /** Stops looking again by itself. */
  leave(): void {
    clearTimeout(this.#again)
  }

  async diff(scope: Scope): Promise<Answer<Schemas['BranchDiff']>> {
    return answerOf(
      this.#host.client.GET('/api/v1/sessions/{sessionId}/changes', {
        params: { ...this.#params(), query: { scope } }
      })
    )
  }

  ship(steps: Ship): Promise<boolean> {
    return this.#do(this.#stepsOf(steps))
  }

  #stepsOf({ shape, message, push }: Ship): Steps {
    const text = message ?? this.messageOf(shape === 'one' ? 'one' : 'add')
    return {
      shape: shape && SHAPES[shape],
      message: shape && shape !== 'into' ? text : undefined,
      push: push ? (replacesOrigin(this, shape) ? 'force' : 'normal') : undefined
    }
  }

  reword(message: CommitMessage): Promise<boolean> {
    return this.#do({ shape: 'reword', message })
  }

  writeMessage(what: Written, signal: AbortSignal): Promise<Answer<CommitMessage>> {
    return answerOf(
      this.#host.client.POST('/api/v1/sessions/{sessionId}/branch/message', {
        params: this.#params(),
        body: { shape: what === 'edit' ? 'reword' : SHAPES[what] },
        signal
      })
    )
  }

  skipHook(): Promise<boolean> {
    if (this.problem?.kind !== 'hook') return Promise.resolve(false)
    // When the push was stopped, the commit is already made. After a reload, the steps are unknown.
    const steps = this.problem.push
      ? this.#stepsOf({ push: true })
      : (this.#stopped ?? this.#stepsOf({ shape: 'add' }))
    return this.#do({ ...steps, skipHooks: true })
  }

  askToFix(): void {
    if (this.problem?.kind !== 'hook' || this.locked) return
    const what = this.problem.push ? 'push' : 'commit'
    const fence = this.problem.output.includes('```') ? '~~~~' : '```'
    this.#host.tell(`A hook stopped the ${what}:\n\n${fence}\n${this.problem.output}\n${fence}`)
  }

  undo(): Promise<boolean> {
    return this.#run('Undoing', (body) =>
      this.#host.client.POST('/api/v1/sessions/{sessionId}/branch/undo', {
        params: this.#params(),
        body
      })
    )
  }

  bringIn(): Promise<boolean> {
    return this.#run('Bringing it in', (body) =>
      this.#host.client.POST('/api/v1/sessions/{sessionId}/branch/bring-in', {
        params: this.#params(),
        body
      })
    )
  }

  #do(steps: Steps): Promise<boolean> {
    this.#stopped = steps
    const doing = steps.shape
      ? DOING[steps.shape]
      : steps.push === 'force'
        ? 'Force pushing'
        : 'Pushing'
    return this.#run(
      doing,
      (expected) =>
        this.#host.client.POST('/api/v1/sessions/{sessionId}/branch/steps', {
          params: this.#params(),
          body: { ...steps, expected }
        }),
      steps.shape && USED[steps.shape]
    )
  }

  /** Does something to exactly what is on the screen. Returns whether all of it was done. */
  async #run(
    doing: string,
    call: (expected: Schemas['ExpectedBranch']) => Parameters<typeof answerOf<State>>[0],
    used: readonly Writing[] = []
  ): Promise<boolean> {
    const from = this.#state
    if (!from || this.locked) return false
    this.#reading++
    this.#doing = this.busy = doing
    const { data, problem } = await answerOf(call({ head: from.head, origin: from.origin }))
    this.#doing = this.busy = ''
    if (data) {
      this.#take(data)
      // After a problem with the commit, what was typed is still needed. A push comes later.
      if (data.head !== from.head) for (const writing of used) delete this.typed[writing]
      return !data.problem && !data.theirs.length
    }
    await this.load() // Such as after a commit in a terminal, which the person has to see first.
    this.problem = { kind: 'failed', message: problem ?? '' }
    return false
  }

  #take(state: State): void {
    this.#state = state
    const ours = state.commits.map(commitFrom).toReversed()
    this.files = state.files.map(fileFrom)
    this.commits = ours
    this.remote =
      state.origin === undefined
        ? undefined
        : [
            ...ours.filter((_, index) => !state.commits.at(-1 - index)!.ahead),
            ...state.replaced.map(commitFrom).toReversed()
          ]
    this.hasOrigin = state.hasOrigin
    this.blocked = state.blocked ?? ''
    this.rewritable = state.canRewrite
    this.rewordable = state.canReword
    this.undoable = state.undoable ?? ''
    this.busy = state.busy ?? ''
    this.problem = problemFrom(state)
    this.known = true
    this.reads++
    clearTimeout(this.#again)
    // No event says when another window's step ends, or what Claude has left running.
    if (state.busy || (state.agentWorks && !this.#host.working))
      this.#again = setTimeout(() => void this.load(), AGAIN_MS)
  }

  #params() {
    return { path: { sessionId: this.#host.sessionId } }
  }
}

// The lines come only with the diff.
const fileFrom = ({ path, added, removed }: Schemas['ChangedFile']): FileChange => ({
  path,
  added,
  removed,
  from: 1,
  lines: []
})

const commitFrom = ({
  sha,
  subject,
  body,
  author,
  ours,
  files
}: Schemas['BranchCommit']): Commit => ({
  sha,
  subject,
  body,
  by: ours ? undefined : author,
  files: files.map(fileFrom)
})

function problemFrom({ problem, theirs }: State): Branch['problem'] {
  if (problem?.kind === 'commit_hook' || problem?.kind === 'push_hook')
    return { kind: 'hook', output: problem.output, push: problem.kind === 'push_hook' }
  if (theirs.length)
    return {
      kind: 'moved',
      // Pushed from the person's other computer, perhaps.
      commits: theirs.map(commitFrom).map((commit) => ({ ...commit, by: commit.by ?? 'You' })),
      conflict: problem?.message
    }
  return problem && { kind: 'failed', message: problem.message, output: problem.output }
}
