import { SvelteSet } from 'svelte/reactivity'
import type {
  CommitMessage,
  Commit,
  FileChange,
  GitProblem,
  PullItem,
  PullRequest,
  RestingState
} from './types'

/** Which message is being written: for a new commit, for all commits as one, or for the pull request. */
export type Writing = 'add' | 'one' | 'pr'

/**
 * What is open in Branch: the message of a new commit, of all commits as one, of the newest commit,
 * or of the pull request, or else a commit by its hash. Empty for nothing.
 */
export type Row = 'files' | 'squash' | 'edit' | 'pr' | '' | (string & {})

/**
 * A session's branch, what origin has of it, and its pull request. It only holds and reads them:
 * what changes them is in mock/git.ts until the API does it.
 */
export class Branch {
  readonly name: string
  readonly base = 'main'
  /** Changes that are not committed. */
  files = $state.raw<FileChange[]>([])
  /** Commits that `base` does not have, the oldest first. */
  commits = $state.raw<Commit[]>([])
  /** What origin has of them, or nothing if the branch was never pushed. */
  remote = $state.raw<Commit[]>()
  pr = $state.raw<PullRequest>()
  problem = $state.raw<GitProblem>()
  /** What git is doing, such as "Pushing". */
  busy = $state('')
  /** What Undo would take back, such as "squash". */
  undoable = $state('')
  /** What the person typed in place of a drafted message. */
  typed = $state<Partial<Record<Writing, Partial<CommitMessage>>>>({})
  /** Whether the pull request being written is a draft. */
  draft = $state(false)
  /** Feedback the person does not want to send. */
  skipped = new SvelteSet<number>()
  #opened = $state.raw<{ row: Row; at: string }>()

  constructor(name: string) {
    this.name = name
  }

  /** Changes with every step on the branch. */
  #at = $derived(
    [
      ...this.files.map(({ path, added }) => path + added),
      '|',
      ...this.commits.map(({ sha }) => sha),
      '|',
      ...(this.remote ?? []).map(({ sha }) => sha),
      this.problem?.kind,
      this.pr?.number
    ].join()
  )

  /** What the person opened, until the branch changes. */
  get opened(): Row | undefined {
    return this.#opened?.at === this.#at ? this.#opened.row : undefined
  }

  open(row: Row): void {
    this.#opened = { row, at: this.#at }
  }

  /** Commits origin does not have. */
  unpushed = $derived(this.commits.filter((commit) => !this.remote?.includes(commit)))
  /** Commits a push would remove from origin. Any of them makes it a force push. */
  replaced = $derived((this.remote ?? []).filter((commit) => !this.commits.includes(commit)))
  /** Feedback that Claude has not been sent. */
  fresh = $derived<PullItem[]>(
    this.pr?.state === 'open' ? this.pr.items.filter((item) => !item.sent) : []
  )
  /** Everything the branch changes, committed or not. */
  all = $derived(fold([...filesOf(this.commits), ...this.files]))
  sinceLastPush = $derived.by(() => {
    const seen = filesOf(this.remote ?? [])
    return fold([...filesOf(this.commits), ...this.files].filter((file) => !seen.includes(file)))
  })

  /** What a session on this branch shows while nobody works on it. */
  rest = $derived.by<RestingState>(() => {
    const { problem, files, unpushed, replaced, remote, pr, fresh } = this
    if (problem?.kind === 'hook') return { kind: 'hook' }
    if (problem?.kind === 'moved') return { kind: 'moved', by: problem.commit.by ?? 'Someone' }
    if (files.length) return { kind: 'uncommitted', files: files.length, ...sum(files) }
    if (unpushed.length || replaced.length)
      return { kind: 'committed', commits: this.commits.length, replaces: replaced.length }
    if (remote?.length && !pr) return { kind: 'pushed' }
    if (pr?.state === 'merged') return { kind: 'merged', pr: pr.number }
    if (pr?.state === 'approved') return { kind: 'approved', pr: pr.number }
    if (pr) {
      const failed = fresh.filter((item) => item.kind === 'check').length
      return { kind: 'review', pr: pr.number, comments: fresh.length - failed, failed }
    }
    return { kind: 'idle' }
  })
}

export const filesOf = (commits: Commit[]): FileChange[] => commits.flatMap(({ files }) => files)

export function sum(files: FileChange[]): { added: number; removed: number } {
  return files.reduce(
    (total, file) => ({
      added: total.added + file.added,
      removed: total.removed + file.removed
    }),
    { added: 0, removed: 0 }
  )
}

/** One entry for each path. The counts add up, and the lines are those of the first change. */
export function fold(files: FileChange[]): FileChange[] {
  const paths = files
    .map(({ path }) => path)
    .filter((path, index, all) => all.indexOf(path) === index)
  return paths.map((path) => {
    const same = files.filter((file) => file.path === path)
    return same.length === 1 ? same[0]! : { ...same[0]!, ...sum(same) }
  })
}
