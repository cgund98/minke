// Stands in for git and GitHub, sped up: commits, pushes, hooks, checks, and reviewers. It also says
// what the next step on a branch is and drafts its messages, which the API will do.
import type { Branch, Row, Writing } from '../state/branch.svelte'
import { many } from '../state/status'
import type { Commit, CommitMessage, FileChange, PullItem, SampleSession } from '../state/types'
import { DELIVER, DOCS, FIXES, MIGRATION, REPLAY, RETRY, RETRY_TEST } from './changes'

export const STEP_MS = 700
export const CHECKS_MS = 4_000
export const REVIEW_MS = 6_000

export interface Reply {
  text: string
  files?: FileChange[]
}

/** What will happen to a sample session. */
export interface Script {
  /** What Claude does with the next message. */
  reply?: Reply
  /** What Claude does when it is sent feedback. */
  fix?: Reply
  /** Arrives once the checks of the first push are done. */
  feedback?: PullItem[]
  /** What the commit hook prints when it stops a commit. */
  hook?: string
  /** A commit that someone else pushed, and the next push finds. */
  theirs?: Commit
}

/** Steps done in order, up to the first problem. */
export interface Ship {
  /** One new commit, the changes folded into the last commit, or everything in one commit. */
  shape?: 'add' | 'into' | 'one'
  message?: CommitMessage
  push?: boolean
  pr?: CommitMessage & { draft: boolean }
}

export type Step = Ship | 'fix' | 'bring' | 'skip'

/** A button in Branch. It does something, or opens a message to do it with. */
export interface Action {
  label: string
  step?: Step
  open?: Row
}

/** What sending the branch does, said beforehand, and the button that does it. */
export interface Foot {
  words: string
  main: Action
  other?: Action
}

const isOurs = ({ commits }: Branch) => commits.length > 0 && commits.every(({ by }) => !by)

/** Changes on top of what is on origin, which one button can put into the same commit. */
const isQuick = (branch: Branch) =>
  !!branch.files.length && !!branch.remote?.length && !branch.problem && isOurs(branch)

/** Whether changes can be folded in and commits squashed. Never with someone else's commit. */
export const canRewrite = (branch: Branch): boolean => !branch.problem && isOurs(branch)

/** Whether there is nothing left to push, and no pull request yet. */
export const canOpenPr = ({ files, unpushed, replaced, remote, pr, problem }: Branch): boolean =>
  !!remote?.length && !pr && !files.length && !unpushed.length && !replaced.length && !problem

/** What is open in Branch. Until the person picks something, it is what the next step needs. */
export function rowOf(branch: Branch): Row {
  if (branch.opened !== undefined) return branch.opened
  if (branch.files.length) return isQuick(branch) ? 'squash' : 'files'
  return canOpenPr(branch) ? 'pr' : ''
}

/** What a commit's row opens. The newest one has the message for squashing, if that comes next. */
export const rowFor = (branch: Branch, commit: Commit): Row =>
  isQuick(branch) && commit === branch.commits.at(-1) ? 'squash' : commit.sha

/** Whether a new commit is being written. It gives way to the other messages. */
export function isCommitting(branch: Branch): boolean {
  const row = rowOf(branch)
  if (!branch.files.length || branch.problem) return false
  return row === 'files' || (!isQuick(branch) && row !== 'squash' && row !== 'edit')
}

/** What a step from outside Branch opens there first. Nothing if it can be done at once. */
export function opens(branch: Branch, step: 'commit' | 'push' | 'pr'): Row | undefined {
  if (step === 'pr') return 'pr'
  if (step === 'commit') return isQuick(branch) ? 'squash' : 'files'
  return branch.commits.length > 1 && !branch.remote && isOurs(branch) ? 'squash' : undefined
}

export function squashLabel({ files, commits }: Branch): string {
  if (files.length) return 'Squash everything'
  return commits.length === 2 ? 'Squash both' : `Squash all ${commits.length}`
}

/** Nothing when there is nothing to send. */
export function footOf(branch: Branch): Foot | undefined {
  const { files, commits, remote, unpushed, replaced, problem, pr } = branch
  const force = replaced.length > 0
  if (problem?.kind === 'moved')
    return {
      words: `${problem.commit.by} pushed 1 commit after your last push, so the ${force ? 'force push' : 'push'} stopped. Bring it in to keep both.`,
      main: { label: 'Bring it in', step: 'bring' }
    }
  if (problem || pr?.state === 'merged') return undefined

  const replaces = (list: Commit[]) =>
    `replaces ${list.length === 1 ? `\`${list[0]!.sha}\`` : many(list.length, 'commit')} on origin. It stops if someone else has pushed.`
  const squash = { shape: 'one', push: true } as const

  if (files.length) {
    if (!remote) return undefined
    const quick = isQuick(branch)
    if (quick && rowOf(branch) !== 'files')
      return {
        words: `Makes 1 commit and ${replaces(remote)}`,
        main: { label: 'Squash and force push', step: squash },
        other: { label: 'Commit separately', open: 'files' }
      }
    return {
      words: force
        ? `Adds 1 commit and ${replaces(replaced)}`
        : 'Adds 1 commit to origin and replaces nothing.',
      main: {
        label: force ? 'Commit and force push' : 'Commit and push',
        step: { shape: 'add', push: true }
      },
      other: quick ? { label: 'Squash instead', open: 'squash' } : undefined
    }
  }
  if (force)
    return {
      words: `This ${replaces(replaced)}`,
      main: { label: 'Force push', step: { push: true } }
    }
  if (unpushed.length && !remote && commits.length > 1 && isOurs(branch))
    return {
      words: 'Nothing is on origin yet.',
      main: { label: 'Squash and push', step: squash },
      other: { label: `Push ${commits.length} commits`, step: { push: true } }
    }
  if (unpushed.length)
    return {
      words: remote
        ? `Adds ${many(unpushed.length, 'commit')} to origin and replaces nothing.`
        : 'Nothing is on origin yet.',
      main: { label: 'Push', step: { push: true } }
    }
  if (!canOpenPr(branch)) return undefined
  const open = rowOf(branch) === 'pr'
  return {
    words: `From ${branch.name} into ${branch.base}.`,
    main: {
      label: open && branch.draft ? 'Create draft PR' : 'Create PR',
      ...(open
        ? { step: { pr: { ...messageOf(branch, 'pr'), draft: branch.draft } } }
        : { open: 'pr' })
    }
  }
}

const ROUNDS: { files: FileChange[]; subject: string; body: string; line: string }[] = [
  {
    files: [DELIVER, RETRY, MIGRATION, RETRY_TEST, REPLAY],
    subject: 'Retry failed webhook deliveries',
    body: 'Failed deliveries were only logged. Retry them up to five times with\nbackoff, and record each attempt in delivery_attempts.\n\nAdd pnpm replay-failed, which is dry-run by default.',
    line: 'Add pnpm replay-failed, which is dry-run by default.'
  },
  {
    files: [DOCS],
    subject: 'Document webhook retries',
    body: '',
    line: 'Document the retry schedule.'
  },
  {
    files: FIXES,
    subject: 'Honor Retry-After and index attempts',
    body: 'Wait as long as the endpoint asks when that is longer than our delay.\nIndex delivery_attempts by event, and log through the logger.',
    line: 'Honor Retry-After, and index attempts by event.'
  }
]

function describe(files: FileChange[]) {
  const round = ROUNDS.find((each) => each.files.some((file) => files.includes(file)))
  if (round) return round
  const subject = `Update ${files.length === 1 ? files[0]!.path : many(files.length, 'file')}`
  return { subject, body: '', line: `${subject}.` }
}

/** The message Claude would write. */
export function drafted(branch: Branch, writing: Writing): CommitMessage {
  const { commits, files, name } = branch
  // A ticket is named first. Any other name says no more than the subject.
  const ticket = /^[a-z]+-\d+$/.test(name) ? `${name.toUpperCase()}: ` : ''
  const [first, ...rest] = commits
  if (writing === 'add' || !first) {
    const { subject, body } = describe(files)
    return { subject: ticket + subject, body }
  }
  const short = ({ subject }: CommitMessage) => subject.replace(ticket, '')
  if (writing === 'pr') {
    const what = commits.map((commit) => `- ${short(commit)}`).join('\n')
    return {
      subject: first.subject,
      body: `${first.body ? `## Why\n${first.body}\n\n` : ''}## What\n${what}`
    }
  }
  const more = [...rest.map(short), ...(files.length ? [describe(files).line] : [])]
  const lines = more.length > 1 ? more.map((line) => `- ${line}`).join('\n') : (more[0] ?? '')
  return { subject: first.subject, body: [first.body, lines].filter(Boolean).join('\n\n') }
}

/** The drafted message, with what the person typed in place of it. */
export const messageOf = (branch: Branch, writing: Writing): CommitMessage => ({
  ...drafted(branch, writing),
  ...branch.typed[writing]
})

let made = 0
/** Looks like a hash. */
export const newSha = (): string =>
  ((++made * 0x9e3779b1) >>> 0).toString(16).padStart(8, '0').slice(0, 7)

const wait = (ms: number) => new Promise<void>((done) => setTimeout(done, ms))

export class FakeGit {
  #scripts: Record<string, Script>
  /** Called when a branch changes, so that its session's state follows. */
  #changed: (session: SampleSession) => void
  #before = new WeakMap<Branch, Pick<Branch, 'commits' | 'files'>>()
  #tried = new WeakMap<Branch, Ship>()

  constructor(scripts: Record<string, Script>, changed: (session: SampleSession) => void) {
    this.#scripts = scripts
    this.#changed = changed
  }

  /** While git runs or Claude may be changing files, no git button acts. */
  locked({ branch, state }: SampleSession): boolean {
    return !!branch.busy || 'next' in state || state.kind === 'setup'
  }

  /** What Claude answers, once. */
  reply({ id }: SampleSession, to: 'message' | 'feedback' | 'hook'): Reply {
    const script = this.#scripts[id] ?? {}
    const none: Reply = { text: 'This is a sample reply. No agent is connected yet.' }
    if (to === 'hook') {
      delete script.hook
      return { text: 'The command now logs through the logger. Lint passes.' }
    }
    const key = to === 'feedback' ? 'fix' : 'reply'
    const reply = script[key]
    delete script[key]
    return reply ?? none
  }

  /** Resolves to whether every step was done. */
  async ship(session: SampleSession, steps: Ship, hooks = true): Promise<boolean> {
    const { branch } = session
    if (this.locked(session)) return false
    const script = this.#scripts[session.id]
    const { files, commits } = branch
    const { shape, push, pr } = steps
    branch.problem = undefined
    this.#tried.set(branch, steps)

    if (shape && (files.length || (shape === 'one' && commits.length > 1))) {
      const message = steps.message ?? messageOf(branch, shape === 'one' ? 'one' : 'add')
      await this.#step(session, shape === 'one' ? 'Squashing' : 'Committing')
      if (files.length && script?.hook && hooks) {
        branch.problem = { kind: 'hook', output: script.hook }
        this.#changed(session)
        return false
      }
      const last = commits.at(-1)
      if (shape === 'add' || !last) {
        branch.commits = [...commits, { sha: newSha(), ...message, files }]
        branch.undoable = ''
      } else {
        this.#remember(branch, shape === 'one' ? 'squash' : 'fold')
        const kept = shape === 'one' ? commits : [last]
        const all = [...kept.flatMap((commit) => commit.files), ...files]
        // Folding keeps the last commit's message.
        const text = shape === 'one' ? message : { subject: last.subject, body: last.body }
        branch.commits = [
          ...commits.slice(0, commits.length - kept.length),
          { sha: newSha(), ...text, files: all }
        ]
      }
      branch.files = []
      this.#forget(branch)
    }

    if ((push || pr) && (branch.unpushed.length || branch.replaced.length)) {
      await this.#step(session, branch.replaced.length ? 'Force pushing' : 'Pushing')
      if (script?.theirs) {
        branch.problem = { kind: 'moved', commit: script.theirs }
        this.#changed(session)
        return false
      }
      branch.remote = branch.commits
      branch.undoable = ''
      if (branch.pr) this.#check(session)
    }

    if (pr && !branch.pr) {
      await this.#step(session, 'Opening the pull request')
      branch.pr = {
        number: this.#nextNumber(session),
        title: pr.subject,
        draft: pr.draft,
        state: 'open',
        checks: 'running',
        items: []
      }
      branch.typed = {}
      this.#check(session)
    }
    this.#changed(session)
    return true
  }

  /** Changes the message of the newest commit. */
  reword(session: SampleSession, message: CommitMessage): void {
    const { branch } = session
    const last = branch.commits.at(-1)
    if (!last || !message.subject.trim() || this.locked(session)) return
    if (message.subject === last.subject && message.body === last.body) return
    this.#remember(branch, 'new message')
    branch.commits = [...branch.commits.slice(0, -1), { ...last, ...message, sha: newSha() }]
    this.#forget(branch)
    this.#changed(session)
  }

  undo(session: SampleSession): void {
    const { branch } = session
    const before = this.#before.get(branch)
    if (!before || !branch.undoable || this.locked(session)) return
    // Claude may have changed more since.
    const newer = branch.files.filter((file) => !before.files.includes(file))
    branch.commits = before.commits
    branch.files = [...before.files, ...newer]
    branch.undoable = ''
    branch.problem = undefined
    this.#forget(branch)
    this.#changed(session)
  }

  /** Does the stopped commit again, without its hook. */
  skipHook(session: SampleSession): Promise<boolean> {
    return this.ship(session, this.#tried.get(session.branch) ?? { shape: 'add' }, false)
  }

  /** Puts someone else's commit on top of ours. */
  async bringIn(session: SampleSession): Promise<void> {
    const { branch } = session
    const { problem } = branch
    if (problem?.kind !== 'moved' || this.locked(session)) return
    branch.problem = undefined
    await this.#step(session, 'Bringing in 1 commit')
    branch.remote = [...(branch.remote ?? []), problem.commit]
    branch.commits = [...branch.commits, problem.commit]
    branch.undoable = ''
    delete this.#scripts[session.id]?.theirs
    this.#changed(session)
  }

  async merge(session: SampleSession): Promise<void> {
    const { branch } = session
    if (branch.pr?.state !== 'approved' || this.locked(session)) return
    await this.#step(session, 'Merging')
    branch.pr = { ...branch.pr, state: 'merged' }
    this.#changed(session)
  }

  /** Marks feedback as sent, and returns it. */
  take({ branch }: SampleSession, ids: number[]): PullItem[] {
    const taken = branch.fresh.filter(({ id }) => ids.includes(id))
    if (branch.pr && taken.length) {
      const items = branch.pr.items.map((item) =>
        taken.includes(item) ? { ...item, sent: true } : item
      )
      branch.pr = { ...branch.pr, items }
    }
    return taken
  }

  async #step({ branch }: SampleSession, words: string): Promise<void> {
    branch.busy = words
    await wait(STEP_MS)
    branch.busy = ''
  }

  #remember(branch: Branch, what: string): void {
    this.#before.set(branch, { commits: branch.commits, files: branch.files })
    branch.undoable = what
  }

  /** Typed messages are used up. A pull request's text is not. */
  #forget(branch: Branch): void {
    branch.typed = branch.typed.pr ? { pr: branch.typed.pr } : {}
  }

  /** Checks run after a push. Then the reviewers of a scripted session answer. */
  #check(session: SampleSession): void {
    const { branch, id } = session
    const pushed = branch.remote
    // A later push starts over.
    const current = () => branch.remote === pushed && branch.pr?.state === 'open'
    branch.pr = { ...branch.pr!, checks: 'running' }
    void (async () => {
      await wait(CHECKS_MS)
      if (!current()) return
      branch.pr = { ...branch.pr!, checks: 'passed' }
      const script = this.#scripts[id]
      const { items } = branch.pr
      if (!script?.feedback && !items.length) return
      await wait(REVIEW_MS)
      if (!current() || branch.fresh.length) return
      if (script?.feedback) {
        branch.pr = { ...branch.pr!, items: [...items, ...script.feedback], checks: 'failed' }
        delete script.feedback
      } else branch.pr = { ...branch.pr!, state: 'approved' }
      this.#changed(session)
    })()
  }

  /** Set by the workspace, which knows the project's other pull requests. */
  numbers: (project: string) => number[] = () => []

  #nextNumber({ project }: SampleSession): number {
    return Math.max(0, ...this.numbers(project)) + 1
  }
}
