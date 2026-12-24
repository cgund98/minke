import { afterEach, beforeEach, expect, test, vi } from 'vitest'
import type { Ship } from '../state/branch-steps'
import { STEP_MS } from './git'
import { searchSessions } from './rules'
import { NewSession } from '../state/draft.svelte'
import type { SampleSession } from '../state/types'
import { NAVBAR_LIMIT } from '../state/workspace.svelte'
import { REPLY_MS, SETUP_MS, SampleWorkspace } from './workspace.svelte'

const text = { subject: 'Retry webhooks', body: '', draft: false }

let workspace: SampleWorkspace
const get = (id: string): SampleSession => workspace.find(id)!

beforeEach(() => {
  vi.useFakeTimers()
  workspace = new SampleWorkspace()
})
afterEach(() => void vi.useRealTimers())

function start(name: string): SampleSession {
  const starting = new NewSession()
  starting.name = name
  starting.draft.text = 'Do it'
  return workspace.start('harbor-api', starting)
}

test('a new session is set up, works, replies, and rests', () => {
  const session = start('HAR-200')
  expect(session.state.kind).toBe('setup')

  vi.advanceTimersByTime(SETUP_MS)
  expect(session.state.kind).toBe('working')

  vi.advanceTimersByTime(REPLY_MS)
  expect(session.state.kind).toBe('idle')
  expect(session.messages.map(({ kind }) => kind)).toEqual(['user', 'agent'])
})

test('stopping keeps uncommitted changes, and no reply comes later', () => {
  const session = get('harbor-api/HAR-142')
  session.draft.text = 'One more thing'
  workspace.send(session)
  expect(session.draft.text).toBe('')

  workspace.stop(session)
  const said = session.messages.length
  vi.advanceTimersByTime(REPLY_MS * 2)

  expect(session.state).toMatchObject({ kind: 'uncommitted', files: 5 })
  expect(session.messages).toHaveLength(said)
})

test('a message sent during an approval does not answer it', () => {
  const session = get('harbor-api/HAR-147')
  session.draft.text = 'Wait'
  workspace.send(session)

  expect(session.state.kind).toBe('approval')
})

test('commits, pushes, and opens a code review with a new number', async () => {
  const session = get('harbor-api/HAR-142')
  const { git } = workspace
  for (const steps of [{ shape: 'add' }, { push: true }, { review: text }] as Ship[]) {
    const done = git.ship(session, steps)
    await vi.advanceTimersByTimeAsync(STEP_MS)
    expect(await done).toBe(true)
  }

  expect(session.state).toMatchObject({ kind: 'review', reference: '#218' })
})

test('every sample session shows what its branch and sandbox say', () => {
  for (const { id, state, branch, environment } of workspace.sessions) {
    if (state.kind === 'broken') expect(environment.condition, id).toMatch(/failed|crashed/)
    else if (state.kind !== 'setup')
      expect('next' in state ? state.next : state, id).toEqual(
        expect.objectContaining({ kind: branch.rest.kind })
      )
    if (state.kind === 'uncommitted') expect(state, id).toEqual(branch.rest)
  }
})

test('feedback goes to Claude once, and its fix is what changed since the last push', () => {
  const session = get('harbor-api/HAR-138')
  workspace.sendFeedback(session, ['1'])
  expect(session.messages.at(-1)).toMatchObject({
    kind: 'feedback',
    text: 'Address this feedback on review #214',
    items: [{ id: '1' }]
  })
  expect(session.branch.fresh.map(({ id }) => id)).toEqual(['2'])

  vi.advanceTimersByTime(REPLY_MS)

  expect(session.state.kind).toBe('uncommitted')
  expect(session.branch.sinceLastPush).toEqual(session.branch.files)
})

test('git does nothing while Claude works', async () => {
  const session = get('harbor-api/HAR-142')
  session.draft.text = 'Go on'
  workspace.send(session)

  expect(await workspace.git.ship(session, { shape: 'add' })).toBe(false)
  expect(session.branch.commits).toEqual([])
})

test('a message starts a stopped sandbox', () => {
  const session = get('tidepool-web/TID-60')
  expect(session.environment.condition).toBe('stopped')
  session.draft.text = 'One more thing'
  workspace.send(session)

  vi.advanceTimersByTime(REPLY_MS)
  expect(session.environment.condition).toBe('running')
})

test('a sandbox that broke comes back, and the session rests again', async () => {
  const crashed = get('tidepool-web/TID-51')
  const failed = get('tidepool-web/TID-53')
  workspace.startSandbox(crashed)
  workspace.startSandbox(failed)
  expect(failed.environment.condition).toBe('setup')

  await vi.advanceTimersByTimeAsync(SETUP_MS)

  for (const { environment, state } of [crashed, failed]) {
    expect(environment.condition).toBe('running')
    expect(state.kind).toBe('idle')
  }
})

test('stopping the sandbox stops Claude', () => {
  const session = get('harbor-api/HAR-151')
  workspace.stopSandbox(session)

  expect(session.environment.condition).toBe('stopped')
  expect(session.state).toMatchObject({ kind: 'uncommitted', files: 19 })
})

test('the navbar keeps the most recent sessions, and any that is running or open', () => {
  const open = get('harbor-api/HAR-97')
  get('harbor-api/HAR-104').state = { kind: 'setup', since: 0 }

  const { shown, older } = workspace.listed('harbor-api', open)

  expect(shown.slice(NAVBAR_LIMIT).map(({ name }) => name)).toEqual(['HAR-104', 'HAR-97'])
  expect(older).not.toContain(open)
  expect([...shown, ...older].some(({ archived }) => archived)).toBe(false)
})

test('a renamed session still holds the name of its worktree', () => {
  workspace.rename(get('harbor-api/HAR-142'), 'Retry webhooks')

  const other = get('harbor-api/HAR-138')
  expect(workspace.renameProblem(other, 'har-142')).toBe('Already in use')
  expect(workspace.renameProblem(other, 'retry WEBHOOKS')).toBe('Already in use')
  expect(workspace.renameProblem(other, 'HAR-138')).toBe('')
})

test('after a session is gone, the next one is in the same project', () => {
  expect(workspace.after(get('tidepool-web/TID-60'))?.id).toBe('tidepool-web/reports-dark-theme')
  expect(workspace.after(get('fieldnotes/FLD-12'))?.project).toBe('harbor-api')
})

test('search needs every word, and puts matching names first', () => {
  const names = (text: string, project?: string) =>
    searchSessions(workspace.sessions, text, project).map(({ name }) => name)

  expect(names('retry webhook')).toContain('HAR-142')
  expect(names('reports')[0]).toBe('reports-dark-theme')
  expect(names('reports', 'harbor-api')).toEqual([])
  expect(names('invoice.paid')).toEqual(['HAR-52'])
})
