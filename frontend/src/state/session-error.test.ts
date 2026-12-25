import { expect, test } from 'vitest'
import type { Schemas } from '../api/events'
import { clock, errorOf, issueWords, shortWorktreeError, worktreeError } from './session-error'

const head = (more: Partial<Schemas['ChatHead']>): Schemas['ChatHead'] => ({
  status: 'needs_you',
  since: '2026-01-01T00:00:00Z',
  ...more
})
const session: Schemas['Session'] = {
  id: 's',
  projectId: 'p',
  name: 'one',
  branch: 'one',
  baseBranch: 'main',
  location: 'worktree',
  folder: '/work/app/.minke/worktrees/one',
  isolated: false,
  archived: false,
  terminals: [],
  createdAt: '2026-01-01T00:00:00Z',
  worktree: { condition: 'ready' }
}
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

test.each([
  ['missing', 'The worktree was deleted', 'Restore worktree'],
  ['disconnected', 'The worktree lost its connection to Git', 'Restore worktree'],
  ['unrecognized', 'Another folder is in the worktree’s place', 'Check again'],
  ['project_missing', 'The repository was not found', 'Check again'],
  ['create_failed', 'The worktree could not be created', 'Try again']
] as const)('a worktree that is %s says so', (condition, title, label) => {
  const error = worktreeError({ ...session, worktree: { condition } })
  expect(error).toMatchObject({ title, button: { label, does: 'restore' } })
  expect(shortWorktreeError({ condition })).toBeTruthy()
})

test('a worktree that can be used is no error, and one without a branch has no button', () => {
  expect(worktreeError({ ...session, worktree: { condition: 'ready' } })).toBeUndefined()
  expect(worktreeError(session)).toBeUndefined()
  const gone = worktreeError({ ...session, worktree: { condition: 'missing', nothingLeft: true } })
  expect(gone?.button).toBeUndefined()
})

test('names the worktree from the project, and keeps what Git said apart', () => {
  const error = (condition: 'missing' | 'create_failed', failure?: string) =>
    worktreeError({ ...session, worktree: { condition, failure } })
  expect(error('missing')?.text).toContain('`.minke/worktrees/one` is gone')
  expect(error('create_failed', 'Git refused.\nfatal: no')).toMatchObject({
    text: 'Git refused.',
    output: 'fatal: no'
  })
})

test('a project folder that is gone needs nothing pressed: Minke sees it come back', () => {
  const worktree = { condition: 'project_missing' as const }
  const error = worktreeError({ ...session, folder: '/work/app', location: 'project', worktree })
  expect(error?.title).toBe('The project folder was not found')
  expect(error?.text).toContain('`/work/app`')
  expect(error?.button).toBeUndefined()
})
