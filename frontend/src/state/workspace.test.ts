import { afterEach, beforeEach, expect, test, vi } from 'vitest'
import { searchSessions } from '../mock/rules'
import { NewSession } from './draft.svelte'
import type { Session } from './types'
import { NAVBAR_LIMIT, REPLY_MS, SETUP_MS, Workspace } from './workspace.svelte'

let workspace: Workspace
const get = (id: string): Session => workspace.find(id)!

beforeEach(() => {
  vi.useFakeTimers()
  workspace = new Workspace()
})
afterEach(() => void vi.useRealTimers())

function start(name: string): Session {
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

test('commits, pushes, and opens a pull request with a new number', () => {
  const session = get('harbor-api/HAR-142')
  workspace.advance(session)
  workspace.advance(session)
  workspace.advance(session)

  expect(session.state).toEqual({ kind: 'review', pr: 218 })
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
