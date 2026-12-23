import { expect, test } from 'vitest'
import type { Schemas } from '../api/events'
import { clock, errorOf, issueWords } from './session-error'

const head = (more: Partial<Schemas['ChatHead']>): Schemas['ChatHead'] => ({
  status: 'needs_you',
  since: '2026-01-01T00:00:00Z',
  ...more
})
const held: Schemas['ChatItem'] = { kind: 'user', delivery: 'held' }

test('a session without a problem has no error', () => {
  expect(errorOf(undefined)).toBeUndefined()
  expect(errorOf(head({ status: 'idle' }))).toBeUndefined()
  expect(errorOf(head({ status: 'stopped', hold: 'stopped' }), [held])).toBeUndefined()
  expect(errorOf(head({ status: 'working', hold: 'turn_failed' }))).toBeUndefined()
})

test('a cut turn continues, above the messages that wait', () => {
  const problem = { kind: 'busy', message: '529' } as const
  expect(errorOf(head({ hold: 'turn_failed', problem, canContinue: true }), [held])).toMatchObject({
    title: 'Claude’s servers are busy',
    output: '529',
    button: { label: 'Try again', does: 'continue' },
    afterWaiting: false
  })
})

test.each([
  ['setup_failed', 'setup', 'The sandbox could not start'],
  ['start_failed', 'setup', 'Claude Code could not start'],
  ['start_failed', 'not_installed', 'Claude Code was not found'],
  ['start_failed', undefined, 'Claude Code could not start'],
  ['turn_failed', undefined, 'The last turn failed']
] as const)('%s because of %s reads "%s"', (hold, kind, title) => {
  const problem = kind && { kind, message: 'exit 1' }
  const error = errorOf(head({ hold, problem }), [held])
  expect(error).toMatchObject({ title, button: { does: 'release' }, afterWaiting: true })
  expect(error?.output).toBe(kind && 'exit 1')
})

test('a message that was not delivered says why', () => {
  const failed: Schemas['ChatItem'] = { kind: 'user', delivery: 'failed', failureReason: 'Lost.' }
  expect(errorOf(head({}), [failed])).toMatchObject({
    text: 'Lost.',
    button: { label: 'Send again' }
  })
})

test('a usage limit says how many sessions it stops, and until when', () => {
  const now = Date.now()
  const resetsAt = new Date(now + 60_000).toISOString()
  const issue = {
    id: 'i',
    since: resetsAt,
    problem: { kind: 'usage_limit', message: '', resetsAt }
  } as const
  expect(issueWords(issue, 3).text).toBe(
    `It stopped 3 sessions, and resets at ${clock(now + 60_000)}.`
  )
  expect(clock(now + 3 * 24 * 60 * 60_000, now)).toMatch(/[A-Z][a-z]{2}/)
})
