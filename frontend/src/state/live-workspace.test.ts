import { afterEach, beforeEach, expect, test, vi } from 'vitest'
import { createApiClient } from '../api/client'
import type { Schemas } from '../api/events'
import { FakeApi } from '../api/fake-api'
import { LiveWorkspace } from './live-workspace.svelte'

const AT = '2026-01-02T03:04:05Z'
const CHAT = 'GET /sessions/s1/chat'

const session = (id: string, projectId = 'p1'): Schemas['Session'] => ({
  id,
  projectId,
  name: id,
  folder: '/work/app',
  archived: false,
  createdAt: AT
})
const project = (id: string, folder: string): Schemas['Project'] => ({
  id,
  name: folder.split('/').pop()!,
  folder,
  createdAt: AT,
  lastUsedAt: AT
})
const row = (id: string, status: Schemas['SessionSummary']['status'], revision = 1) => ({
  key: id,
  revision,
  session: { id, status, since: AT }
})
const said = (key: string, order: number, text: string, revision = 1): Schemas['ChatRow'] => ({
  key,
  order,
  revision,
  item: { kind: 'text', text }
})

let api: FakeApi
let workspace: LiveWorkspace
let stop: () => void

beforeEach(async () => {
  api = new FakeApi()
  api.projects = [project('p1', '/work/app')]
  api.sessions = [session('s1')]
  api.overview = { listId: 'o', revision: 1, rows: [row('s1', 'idle')] }
  api.chat = { listId: 'c', revision: 1, rows: [said('a', 1, 'One')] }
  vi.stubGlobal('fetch', api.fetch)
  workspace = new LiveWorkspace()
  stop = workspace.follow(createApiClient({ origin: 'http://127.0.0.1:5000', token: 'secret' }))
  await vi.waitUntil(() => workspace.ready)
})
afterEach(() => stop())

const texts = () =>
  workspace
    .find('s1')!
    .messages.flatMap((message) => (message.kind === 'agent' ? message.parts : []))
    .map((part) => 'text' in part && part.text)

test('opens the events before it gets the lists', () => {
  expect(api.requests[0]).toBe('GET /events/stream')
  expect(workspace.projects).toEqual(['app'])
  expect(workspace.find('s1')?.project).toBe('app')
})

test('follows the overview, and gets sessions that it does not know', async () => {
  const known = workspace.find('s1')!
  known.draft.text = 'Half a thought'
  api.sessions = [session('s1'), session('s2', 'p2')]
  api.projects = [project('p2', '/work/other'), ...api.projects]

  api.send('minke.overview.v1.changed', {
    listId: 'o',
    previousRevision: 1,
    revision: 2,
    rows: [row('s1', 'needs_you', 2), row('s2', 'working', 2)]
  })

  await vi.waitUntil(() => workspace.find('s2')?.project)
  expect(workspace.status(workspace.find('s1')!).mark).toBe('needs')
  expect(workspace.status(workspace.find('s2')!).mark).toBe('working')
  expect(workspace.find('s2')!.project).toBe('other')
  expect(workspace.find('s1')).toBe(known)
  expect(known.draft.text).toBe('Half a thought')
})

test('a change that comes while a chat loads is not lost', async () => {
  api.before = async (request) => {
    if (request !== CHAT) return
    api.before = () => {}
    api.send('minke.chat.v1.changed', {
      sessionId: 's1',
      listId: 'c',
      previousRevision: 1,
      revision: 2,
      rows: [said('b', 2, 'Two', 2)]
    })
    // The overview comes on the same stream, after the change.
    api.send('minke.overview.v1.changed', {
      listId: 'o',
      previousRevision: 1,
      revision: 2,
      rows: [row('s1', 'working', 2)]
    })
    await vi.waitUntil(() => workspace.status(workspace.find('s1')!).mark === 'working')
  }

  workspace.show(workspace.find('s1')!)

  await vi.waitUntil(() => texts().length)
  expect(texts()).toEqual(['One', 'Two'])
  expect(api.count(CHAT)).toBe(1)
})

test('gets the chat again when it missed a change or the connection was lost', async () => {
  workspace.show(workspace.find('s1')!)
  await vi.waitUntil(() => texts().length)

  api.chat = { listId: 'c', revision: 5, rows: [said('a', 1, 'Five', 5)] }
  api.send('minke.chat.v1.changed', {
    sessionId: 's1',
    listId: 'c',
    previousRevision: 4,
    revision: 5
  })
  await vi.waitUntil(() => texts()[0] === 'Five')

  api.chat = { listId: 'after a restart', revision: 1, rows: [said('a', 1, 'Again')] }
  api.disconnect()
  await vi.waitUntil(() => texts()[0] === 'Again', { timeout: 3_000 })
})

test('a message that could not be sent is back in the box, and keeps its ID', async () => {
  const known = workspace.find('s1')!
  known.draft.text = 'Go'
  await workspace.send(known)
  expect(known.draft.text).toBe('Go')
  expect(known.problem).toMatch(/fake API/)

  await workspace.send(known)
  const sent = api.requests.filter((request) => request.startsWith('PUT'))
  expect(sent).toHaveLength(2)
  expect(sent[0]).toBe(sent[1])
})
