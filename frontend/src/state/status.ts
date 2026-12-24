import type { Schemas } from '../api/events'
import { shortError, shortWorktreeError } from './session-error'
import type { Changes, CodeReview, SessionState } from './types'

export type Mark = 'needs' | 'working' | 'done'

/** A session's state in a few words, for the navbar and search. */
export interface Status {
  mark?: Mark
  /** The mark in words, for screen readers. */
  label?: string
  changes?: Changes
  text?: string
}

export function statusOf(state: SessionState, sandbox: string): Status {
  switch (state.kind) {
    case 'setup':
      return { mark: 'working', label: 'Setting up', text: 'Setting up environment' }
    case 'working':
      return { mark: 'working', label: 'Working', text: `Working · ${sandbox}` }
    case 'approval':
      return { mark: 'needs', label: 'Needs you', text: 'Approve a command' }
    case 'idle':
      return { text: 'No changes' }
    case 'stopped':
      return { text: 'Stopped' }
    case 'uncommitted':
      return { changes: state }
    case 'committed':
      return { text: 'Committed, not pushed' }
    case 'pushed':
      return { text: 'Pushed, no review' }
    case 'hook':
      return { mark: 'needs', label: 'Needs you', text: 'Lint hook failed' }
    case 'moved':
      return { mark: 'needs', label: 'Needs you', text: 'Push stopped' }
    case 'broken':
      return {
        mark: 'needs',
        label: 'Needs you',
        text: state.problem === 'setup' ? 'Setup failed' : `${sandbox} ran out of memory`
      }
    case 'review': {
      const news = feedback(state)
      return news
        ? { mark: 'needs', label: 'Needs you', text: `${news} · review ${state.reference}` }
        : { text: `Review ${state.reference} open` }
    }
    case 'ready':
      return { text: `Review ${state.reference} ${state.approved ? 'approved' : 'open'}` }
    case 'merged':
      return { mark: 'done', label: 'Done', text: `Review ${state.reference} merged` }
  }
}

/** "3 files". The plural adds an s. */
export const many = (count: number, one: string): string =>
  `${count} ${count === 1 ? one : `${one}s`}`

/** What is new on a code review, or nothing: "2 new comments, 1 failed check". */
export function feedback({ comments = 0, failed = 0 }: { comments?: number; failed?: number }) {
  return [comments && many(comments, 'new comment'), failed && many(failed, 'failed check')]
    .filter(Boolean)
    .join(', ')
}

/** What an open code review waits for, or nothing. */
export function waitsFor({ awaited, checks }: Pick<CodeReview, 'awaited' | 'checks'>): string {
  if (checks.waiting) return 'waiting for checks'
  if (checks.running) return 'checks running'
  if (checks.failed) return many(checks.failed, 'failed check')
  if (awaited) return 'waiting for review'
  return checks.passed ? 'checks passed' : ''
}

const MINUTE = 60_000
const HOUR = 60 * MINUTE
const DAY = 24 * HOUR

/** "3h", "2d", or nothing for something that just happened. */
export function age(since: number, now = Date.now()): string {
  const past = now - since
  if (past < HOUR) return ''
  if (past < DAY) return `${Math.round(past / HOUR)}h`
  if (past < 7 * DAY) return `${Math.floor(past / DAY)}d`
  if (past < 60 * DAY) return `${Math.floor(past / (7 * DAY))}w`
  return `${Math.floor(past / (30 * DAY))}mo`
}

/** "38s" or "6m 12s". */
export function elapsed(since: number, now = Date.now()): string {
  const seconds = Math.max(0, Math.floor((now - since) / 1000))
  return seconds < 60 ? `${seconds}s` : `${Math.floor(seconds / 60)}m ${seconds % 60}s`
}

/** The words to search for. */
export const terms = (text: string): string[] => text.toLowerCase().split(/\s+/).filter(Boolean)

/** The same for a session of the API. */
export function liveStatus(
  summary?: Schemas['SessionSummary'],
  issue?: Schemas['AppIssue'],
  worktree?: Schemas['WorktreeStatus'],
  review?: Schemas['CodeReviewSummary']
): Status {
  const needs = (text: string): Status => ({ mark: 'needs', label: 'Needs you', text })
  const gone = shortWorktreeError(worktree)
  if (gone) return needs(gone)
  if (!summary) return { text: 'Idle' }
  if (summary.openRequests) return needs('Waiting for your answer')
  const error = shortError(summary, issue)
  if (error) return needs(error)
  switch (summary.status) {
    case 'needs_you':
      return needs('Message not delivered')
    case 'working':
      return {
        mark: 'working',
        label: 'Working',
        text: summary.retrying ? 'Trying again' : 'Working'
      }
    case 'setting_up':
      return { mark: 'working', label: 'Starting', text: summary.activity ?? 'Starting' }
  }
  const branch = worktree?.summary
  if (branch?.paused) return needs('Rebase paused')
  if (branch?.problem) return needs('Git stopped')
  if (branch?.files) return { changes: branch }
  if (review?.status === 'merged')
    return { mark: 'done', label: 'Done', text: `Review ${review.reference} merged` }
  if (branch?.toPush || branch?.replaced)
    return { text: branch.rebased ? 'Rebased · not pushed' : 'Committed, not pushed' }
  if (review && review.status !== 'closed' && !summary.hold) {
    const { reference, status, approved, comments, failed } = review
    const news = feedback({ comments, failed })
    if (news) return needs(`${news} · review ${reference}`)
    return { text: `Review ${reference} ${approved && status === 'open' ? 'approved' : status}` }
  }
  if (branch?.pushed && !summary.hold) return { text: 'Pushed, no review' }
  return { text: summary.hold ? 'Stopped' : 'Idle' }
}
