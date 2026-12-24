import type { Answer } from '../api/request'
// What can be done next on a branch, and the words for it. Both live sessions and the sample data
// use it. The API checks each step again.
import { shortSha, type Branch, type Row } from './branch.svelte'
import { many } from './status'
import type { Commit, CommitMessage, Paused } from './types'

/** Steps done in order, up to the first problem. */
export interface Ship {
  /** One new commit, the changes folded into the last commit, or everything in one commit. */
  shape?: 'add' | 'into' | 'one'
  message?: CommitMessage
  push?: boolean
  review?: CommitMessage & { draft: boolean }
}

/** A change to one commit that is there already. */
export type Edit =
  /** Puts it into `target`, which keeps its place and message. */
  | { action: 'squash_into'; commit: string; target: string }
  /** `position` counts from the newest commit, which is 0. */
  | { action: 'move'; commit: string; position: number }
  /** Puts what is not committed into it, takes it apart, or removes it with its changes. */
  | { action: 'fold_into' | 'uncommit' | 'drop'; commit: string }

export type Step = Ship | 'fix' | 'bring' | 'skip' | 'resolve' | 'continue' | 'cancel'

/** What Claude can write the text of: a new commit, all commits as one, the newest commit, or the code review. */
export type Written = 'add' | 'one' | 'edit' | 'review'

/** What does the steps on a session's branch: the API, or the sample data's pretend git. */
export interface BranchGit {
  /** While git runs or Claude may be changing files, no button acts. */
  readonly locked: boolean
  ship(steps: Ship): Promise<unknown>
  reword(commit: string, message: CommitMessage): Promise<unknown>
  /** What follows is not there for the sample data. */
  edit?(edit: Edit): Promise<unknown>
  /** Puts the branch on what is new on its source branch, or on another one. */
  rebase?(base?: string): Promise<unknown>
  continueRebase?(): Promise<unknown>
  cancelRebase?(): Promise<unknown>
  /** Sends the conflict to Claude. */
  askToResolve?(): void
  /** The branches that can be the source. */
  sources?(): Promise<string[]>
  /** Lets Claude write a message from the changes, if it can. Nothing is committed. */
  writeMessage?(what: Written, signal: AbortSignal): Promise<Answer<CommitMessage>>
  undo(): Promise<unknown>
  bringIn(): Promise<unknown>
  /** Does the stopped steps again, without hooks. */
  skipHook(): Promise<unknown>
  /** Sends what the hook printed to Claude. */
  askToFix(): void
}

/** A button in Branch. It does something, or opens a message to do it with. */
export interface Action {
  label: string
  /** What the words say is in the way. */
  disabled?: boolean
  step?: Step
  open?: Row
}

/** What sending the branch does, said beforehand, and the button that does it. */
export interface Foot {
  words: string
  main?: Action
  other?: Action
}

/** Whether there is something to say about the branch while Claude rests, or something to do. */
export function hasNews(branch: Branch): boolean {
  const { busy, blocked, problem, rest, hasOrigin, hasCodeReviews, review } = branch
  if (busy || blocked || problem || branch.paused) return true
  return (
    rest.kind === 'uncommitted' ||
    (rest.kind === 'committed' && hasOrigin) ||
    (rest.kind === 'pushed' && (hasCodeReviews || !!review)) ||
    ['review', 'ready', 'merged'].includes(rest.kind)
  )
}

/** Whether the problem has to be dealt with before anything else. */
const isStuck = ({ problem }: Branch) => problem?.kind === 'hook' || problem?.kind === 'moved'

const isOurs = ({ commits }: Branch) => commits.length > 0 && commits.every(({ by }) => !by)

/** Changes on top of what is on origin, which one button can put into the same commit. */
const isQuick = (branch: Branch) =>
  !!branch.files.length && !!branch.remote?.length && canRewrite(branch)

/** Whether changes can be folded in and commits squashed. Never with someone else's commit. */
export const canRewrite = (branch: Branch): boolean =>
  branch.rewritable && !isStuck(branch) && isOurs(branch)

/** Whether there is nothing left to push, and no code review yet. */
export const canOpenReview = (branch: Branch): boolean => {
  const { files, unpushed, replaced, remote, review, hasCodeReviews } = branch
  const isUnderReview = !!review && review.state !== 'closed'
  const isPushed = !files.length && !unpushed.length && !replaced.length
  const isFree = !isStuck(branch) && !branch.paused
  return hasCodeReviews && !!remote?.length && !isUnderReview && isPushed && isFree
}

/** What is open in Branch. Until the person picks something, it is what the next step needs. */
export function rowOf(branch: Branch): Row {
  if (branch.opened !== undefined) return branch.opened
  if (branch.files.length) return isQuick(branch) ? 'squash' : 'files'
  return canOpenReview(branch) ? 'review' : ''
}

/** What a commit's row opens. The newest one has the message for squashing, if that comes next. */
export const rowFor = (branch: Branch, commit: Commit): Row =>
  isQuick(branch) && commit === branch.commits.at(-1) ? 'squash' : commit.sha

/** Whether a new commit is being written. It gives way to the other messages. */
export function isCommitting(branch: Branch): boolean {
  const row = rowOf(branch)
  if (!branch.files.length || branch.problem?.kind === 'hook' || branch.paused) return false
  return row === 'files' || (!isQuick(branch) && row !== 'squash' && !row.startsWith('edit:'))
}

/** What a step from outside Branch opens there first. Nothing if it can be done at once. */
export function opens(branch: Branch, step: 'commit' | 'push' | 'review'): Row | undefined {
  if (step === 'review') return 'review'
  if (step === 'commit') return isQuick(branch) ? 'squash' : 'files'
  return branch.commits.length > 1 && !branch.remote && isOurs(branch) ? 'squash' : undefined
}

export function squashLabel({ files, commits }: Branch): string {
  if (files.length) return 'Squash everything'
  return commits.length === 2 ? 'Squash both' : `Squash all ${commits.length}`
}

/** Who has pushed how much, in words. */
export function theirsOf(commits: Commit[]) {
  const authors = [...new Set(commits.map(({ by }) => by ?? 'Someone'))]
  return {
    by: authors.join(' and '),
    count: many(commits.length, 'commit'),
    them: commits.length === 1 ? 'it' : 'them'
  }
}

/** Whether doing the steps and then pushing removes something from origin. */
export function replacesOrigin(branch: Branch, shape: Ship['shape']): boolean {
  const { commits, remote = [], replaced } = branch
  const changed = shape === 'one' ? commits : shape === 'into' ? commits.slice(-1) : []
  return replaced.length > 0 || changed.some((commit) => remote.includes(commit))
}

/** What a paused step is called: "Rebase", or "Move" and so on for a change of one commit. */
export const pausedName = ({ what }: Paused): string =>
  what === 'new message' ? 'Change' : what[0]!.toUpperCase() + what.slice(1)

/** The buttons of a paused step. For a change of one commit, nobody speaks of a rebase. */
export const pausedLabels = ({ what }: Paused) =>
  what === 'rebase'
    ? { goOn: 'Continue rebase', cancel: 'Cancel rebase' }
    : { goOn: 'Continue', cancel: 'Cancel' }

function pausedFoot(paused: Paused): Foot {
  const { files, number, total } = paused
  const { goOn, cancel } = pausedLabels(paused)
  const name = pausedName(paused)
  const place = total > 1 ? ` at commit ${number} of ${total}` : ''
  const other: Action = { label: cancel, step: 'cancel' }
  return files.length
    ? {
        words: `${name} paused${place}. Until it finishes, your branch is unchanged.`,
        main: { label: 'Ask Claude to resolve', step: 'resolve' },
        other
      }
    : {
        words: `Look at the result, then go on with the ${name.toLowerCase()}.`,
        main: { label: goOn, step: 'continue' },
        other
      }
}

/** Nothing when there is nothing to send. */
export function footOf(branch: Branch): Foot | undefined {
  if (branch.pauseLost)
    return {
      words: 'Forgetting the rebase changes no file.',
      main: { label: 'Forget the rebase', step: 'cancel' }
    }
  if (branch.paused) return pausedFoot(branch.paused)
  const foot = sendingFoot(branch)
  const { retargets, review } = branch
  const step = foot?.main?.step
  // The push is what tells the host.
  if (foot && retargets && review && typeof step === 'object' && step.push)
    foot.words += ` Points review ${review.reference} at \`${retargets}\`.`
  return foot
}

function sendingFoot(branch: Branch): Foot | undefined {
  const { files, commits, remote, unpushed, replaced, problem, review } = branch
  const force = replaced.length > 0
  if (problem?.kind === 'moved') {
    const { by, count, them } = theirsOf(problem.commits)
    const pushed = `${by} pushed ${count} after your last push`
    if (files.length)
      return {
        words: `${pushed}. Commit your changes, then bring ${them} in to keep both.`,
        main: { label: 'Commit', step: { shape: 'add' } }
      }
    return {
      words: `${pushed}, so the ${force ? 'force push' : 'push'} stopped. Bring ${them} in to keep both.`,
      main: { label: `Bring ${them} in`, step: 'bring' }
    }
  }
  if (isStuck(branch) || review?.state === 'merged') return undefined
  if (!branch.hasOrigin)
    return unpushed.length && !files.length
      ? { words: 'The repository has no remote called `origin`, so there is nowhere to push to.' }
      : undefined

  const replaces = (list: Commit[]) =>
    `replaces ${list.length === 1 ? `\`${shortSha(list[0]!)}\`` : many(list.length, 'commit')} on origin. It stops if someone else has pushed.`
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
  if (!canOpenReview(branch)) return undefined
  if (branch.baseMissing)
    return {
      words: `\`${branch.base}\` is not on origin yet, so nothing can go into it.`,
      main: { label: 'Create review', disabled: true }
    }
  const open = rowOf(branch) === 'review'
  return {
    words: `From ${branch.name} into ${branch.base}.`,
    main: {
      label: open && branch.draft ? 'Create draft review' : 'Create review',
      ...(open
        ? { step: { review: { ...branch.messageOf('review'), draft: branch.draft } } }
        : { open: 'review' })
    }
  }
}
