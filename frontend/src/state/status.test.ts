import { expect, test } from 'vitest'
import type { Schemas } from '../api/events'
import { liveStatus } from './status'

const base = { id: 's', since: '2026-01-01T00:00:00Z' }

test.each<[Partial<Schemas['SessionSummary']>, string, string?]>([
  [{ status: 'setting_up', activity: 'Starting the sandbox' }, 'Starting the sandbox', 'working'],
  [{ status: 'needs_you', openRequests: 1 }, 'Waiting for your answer', 'needs'],
  [{ status: 'needs_you', hold: 'start_failed' }, 'Claude Code could not start', 'needs'],
  [{ status: 'needs_you', hold: 'setup_failed' }, 'The sandbox could not start', 'needs'],
  [{ status: 'needs_you' }, 'Message not delivered', 'needs'],
  [{ status: 'needs_you', hold: 'turn_failed', problem: 'busy' }, 'Stopped, servers busy', 'needs'],
  [{ status: 'working', retrying: true }, 'Trying again', 'working'],
  [{ status: 'stopped', hold: 'minke_quit' }, 'Stopped'],
  [{ status: 'stopped' }, 'Idle']
])('%o reads "%s"', (summary, text, mark) => {
  expect(liveStatus({ ...base, status: 'idle', ...summary })).toMatchObject({ text })
  expect(liveStatus({ ...base, status: 'idle', ...summary }).mark).toBe(mark)
})

test('says what a code review needs, once everything is pushed', () => {
  const summary = { ...base, status: 'idle' } as Schemas['SessionSummary']
  const review = { reference: '#12', status: 'open', approved: false, comments: 0, failed: 0 }
  const words = (more: object, worktree?: object) =>
    liveStatus(
      summary,
      undefined,
      { condition: 'ready', summary: worktree } as Schemas['WorktreeStatus'],
      { ...review, ...more } as Schemas['CodeReviewSummary']
    )
  expect(words({}).text).toBe('Review #12 open')
  expect(words({ approved: true }).text).toBe('Review #12 approved')
  expect(words({ comments: 1, failed: 2 })).toMatchObject({
    text: '1 new comment, 2 failed checks · review #12',
    mark: 'needs'
  })
  expect(words({ comments: 1 }, { toPush: 1 }).text).toBe('Committed, not pushed')
  expect(words({}, { toPush: 1, rebased: true }).text).toBe('Rebased · not pushed')
  expect(words({}, { paused: true, files: 2 })).toMatchObject({
    text: 'Rebase paused',
    mark: 'needs'
  })
  expect(words({ status: 'closed' }, { pushed: true }).text).toBe('Pushed, no review')
  expect(words({ status: 'merged' })).toMatchObject({ text: 'Review #12 merged', mark: 'done' })
})
