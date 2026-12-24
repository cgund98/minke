import type { Answer } from '../api/request'
// What can be done next on a branch, and the words for it. Both live sessions and the sample data
// use it. The API checks each step again.
import { shortSha, type Branch, type Row } from './branch.svelte'
import { many } from './status'
import type { Commit, CommitMessage } from './types'

/** Steps done in order, up to the first problem. */
export interface Ship {
  /** One new commit, the changes folded into the last commit, or everything in one commit. */
  shape?: 'add' | 'into' | 'one'
  message?: CommitMessage
  push?: boolean
  pr?: CommitMessage & { draft: boolean }
}

export type Step = Ship | 'fix' | 'bring' | 'skip'

/** What Claude can write the message of: a new commit, all commits as one, or the newest commit. */
export type Written = 'add' | 'one' | 'edit'

/** What does the steps on a session's branch: the API, or the sample data's pretend git. */
export interface BranchGit {
  /** While git runs or Claude may be changing files, no button acts. */
  readonly locked: boolean
  ship(steps: Ship): Promise<unknown>
  /** Changes the message of the newest commit. */
  reword(message: CommitMessage): Promise<unknown>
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
  const { busy, blocked, problem, rest, hasOrigin, hasPullRequests } = branch
  if (busy || blocked || problem) return true
  return (
    rest.kind === 'uncommitted' ||
    (rest.kind === 'committed' && hasOrigin) ||
    (rest.kind === 'pushed' && hasPullRequests)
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

/** Whether there is nothing left to push, and no pull request yet. */
export const canOpenPr = (branch: Branch): boolean => {
  const { files, unpushed, replaced, remote, pr, hasPullRequests } = branch
  const isPushed = !files.length && !unpushed.length && !replaced.length
  return hasPullRequests && !!remote?.length && !pr && isPushed && !isStuck(branch)
}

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
  if (!branch.files.length || branch.problem?.kind === 'hook') return false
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

/** Nothing when there is nothing to send. */
export function footOf(branch: Branch): Foot | undefined {
  const { files, commits, remote, unpushed, replaced, problem, pr } = branch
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
  if (isStuck(branch) || pr?.state === 'merged') return undefined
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
  if (!canOpenPr(branch)) return undefined
  const open = rowOf(branch) === 'pr'
  return {
    words: `From ${branch.name} into ${branch.base}.`,
    main: {
      label: open && branch.draft ? 'Create draft PR' : 'Create PR',
      ...(open
        ? { step: { pr: { ...branch.messageOf('pr'), draft: branch.draft } } }
        : { open: 'pr' })
    }
  }
}
