import { afterEach, beforeEach, expect, test, vi } from 'vitest'
import type { SampleSession } from '../state/types'
import { REPLY_MS, SampleWorkspace } from './workspace.svelte'
import { footOf, opens, rowOf, type Ship } from '../state/branch-steps'
import { CHECKS_MS, drafted, REVIEW_MS, STEP_MS } from './git'

let workspace: SampleWorkspace
const get = (id: string): SampleSession => workspace.find(id)!

beforeEach(() => {
  vi.useFakeTimers()
  workspace = new SampleWorkspace()
})
afterEach(() => void vi.useRealTimers())

async function ship(session: SampleSession, steps: Ship) {
  const done = workspace.git.ship(session, steps)
  await vi.advanceTimersByTimeAsync(3 * STEP_MS)
  return done
}
/** The first commit has no button at the bottom, only the one under its message. */
const next = async (session: SampleSession) =>
  ship(session, (footOf(session.branch)?.main?.step ?? { shape: 'add' }) as Ship)
const subjects = ({ branch }: SampleSession) => branch.commits.map(({ subject }) => subject)

test('three commits become one, and undo brings them back', async () => {
  const session = get('tidepool-web/TID-57')
  const before = subjects(session)
  expect(footOf(session.branch)).toMatchObject({
    main: { label: 'Squash and push' },
    other: { label: 'Push 3 commits' }
  })

  await ship(session, { shape: 'one' })
  expect(subjects(session)).toEqual(['TID-57: Load charts when they scroll into view'])
  expect(session.branch.commits[0]!.files).toHaveLength(5)
  expect(session.branch.commits[0]!.body).toContain('- Test the loading order')

  workspace.git.undo(session)
  expect(subjects(session)).toEqual(before)
})

test('squashing what is on origin needs a force push, and says what it replaces', async () => {
  const session = get('tidepool-web/TID-56')
  const old = session.branch.commits[0]!
  expect(footOf(session.branch)).toMatchObject({
    words: `Makes 1 commit and replaces \`${old.sha}\` on origin. It stops if someone else has pushed.`,
    main: { label: 'Squash and force push' },
    other: { label: 'Commit separately' }
  })

  await ship(session, { shape: 'one' })

  expect(session.branch.replaced).toEqual([old])
  expect(session.state).toMatchObject({ kind: 'committed', replaces: 1 })
  expect(footOf(session.branch)!.main!.label).toBe('Force push')
})

test("a push stops at someone else's commit, which is then kept", async () => {
  const session = get('tidepool-web/TID-56')
  expect(await next(session)).toBe(false)
  expect(session.state).toEqual({ kind: 'moved', by: 'priya-n' })
  const { remote } = session.branch

  void workspace.git.bringIn(session)
  await vi.advanceTimersByTimeAsync(STEP_MS)
  expect(remote).toHaveLength(1)
  expect(session.branch.commits.map(({ by }) => by)).toEqual([undefined, 'priya-n'])
  // It is not ours to squash.
  expect(footOf(session.branch)!.main!.label).toBe('Force push')

  expect(await next(session)).toBe(true)
  expect(session.branch.remote).toEqual(session.branch.commits)
  expect(session.branch.replaced).toEqual([])
})

test('a hook stops the commit, until Claude fixes it or it is skipped', async () => {
  const skipping = get('tidepool-web/TID-55')
  expect(await next(skipping)).toBe(false)
  expect(skipping.state.kind).toBe('hook')
  expect(skipping.branch.commits).toEqual([])
  void workspace.git.skipHook(skipping)
  await vi.advanceTimersByTimeAsync(STEP_MS)
  expect(skipping.branch.commits).toHaveLength(1)

  workspace = new SampleWorkspace()
  const fixing = get('tidepool-web/TID-55')
  await next(fixing)
  workspace.askToFix(fixing)
  await vi.advanceTimersByTimeAsync(REPLY_MS)
  expect(fixing.state.kind).toBe('uncommitted')
  expect(await next(fixing)).toBe(true)
})

test('from the first change through feedback to a merge', async () => {
  const session = get('harbor-api/HAR-142')
  await next(session)
  await next(session)
  await ship(session, { review: { ...session.branch.messageOf('review'), draft: false } })
  expect(session.branch.review).toMatchObject({ checks: { running: 6 }, state: 'open' })

  await vi.advanceTimersByTimeAsync(CHECKS_MS + REVIEW_MS)
  expect(session.state).toMatchObject({ kind: 'review', comments: 2, failed: 1 })

  workspace.sendFeedback(session, ['1', '2', '3'])
  await vi.advanceTimersByTimeAsync(REPLY_MS)
  expect(footOf(session.branch)!.main!.label).toBe('Squash and force push')
  await next(session)
  await vi.advanceTimersByTimeAsync(CHECKS_MS + REVIEW_MS)
  expect(session.state.kind).toBe('ready')

  void workspace.git.mergeOnHost(session)
  await vi.advanceTimersByTimeAsync(STEP_MS)
  expect(session.state).toMatchObject({ kind: 'merged' })
  expect(footOf(session.branch)).toBeUndefined()
})

test('typed text replaces the draft, and is used once', async () => {
  const session = get('harbor-api/HAR-142')
  const { branch } = session
  branch.typed.add = { subject: 'Mine' }
  expect(branch.messageOf('add')).toEqual({ ...drafted(branch, 'add'), subject: 'Mine' })

  await next(session)
  expect(subjects(session)).toEqual(['Mine'])
  expect(branch.typed.add).toBeUndefined()
})

test('a new message for a pushed commit replaces it on origin', () => {
  const session = get('harbor-api/HAR-131')
  const [old] = session.branch.commits
  workspace.git.reword(session, { subject: '  ', body: '' })
  expect(session.branch.commits).toEqual([old])

  workspace.git.reword(session, { subject: 'Better', body: '' })
  expect(subjects(session)).toEqual(['Better'])
  expect(session.branch.replaced).toEqual([old])
})

test('what is open follows the branch, until the person picks something', async () => {
  const { branch } = get('tidepool-web/TID-56')
  expect(rowOf(branch)).toBe('squash')
  branch.open('files')
  expect(rowOf(branch)).toBe('files')
  expect(footOf(branch)).toMatchObject({
    words: 'Adds 1 commit to origin and replaces nothing.',
    main: { label: 'Commit and push' },
    other: { label: 'Squash instead' }
  })

  const first = get('harbor-api/HAR-142')
  expect(rowOf(first.branch)).toBe('files')
  first.branch.open('')
  await next(first)
  await next(first)
  // A step was done, so what was picked before it no longer counts.
  expect(rowOf(first.branch)).toBe('review')
})

test('only steps that need a message open Branch first', () => {
  expect(opens(get('harbor-api/HAR-142').branch, 'commit')).toBe('files')
  expect(opens(get('tidepool-web/TID-56').branch, 'commit')).toBe('squash')
  expect(opens(get('tidepool-web/TID-57').branch, 'push')).toBe('squash')
  expect(opens(get('harbor-api/HAR-131').branch, 'push')).toBeUndefined()
})
