import { afterEach, beforeEach, expect, test, vi } from 'vitest'
import { createApiClient } from '../api/client'
import type { Schemas } from '../api/events'
import { FakeApi } from '../api/fake-api'
import { NewSession } from './draft.svelte'
import { LiveWorkspace } from './live-workspace.svelte'

const AT = '2026-01-02T03:04:05Z'
const CHAT = 'GET /sessions/s1/chat'

const session = (id: string, projectId = 'p1'): Schemas['Session'] => ({
  id,
  projectId,
  name: id,
  folder: '/work/app',
  isolated: false,
  archived: false,
  terminals: [],
  createdAt: AT,
  branch: id,
  baseBranch: 'main',
  location: 'worktree',
  worktree: { condition: 'ready' }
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

test('reads the branch again when Claude is done, also when nothing changed', async () => {
  const BRANCH = 'GET /sessions/s1/branch'
  workspace.show(workspace.find('s1')!)
  await vi.waitUntil(() => texts().length)
  const overview = (status: 'working' | 'idle', revision: number) =>
    api.send('minke.overview.v1.changed', {
      listId: 'o',
      previousRevision: revision - 1,
      revision,
      rows: [row('s1', status, revision)]
    })
  overview('working', 2)
  await vi.waitUntil(() => workspace.find('s1')!.working)
  const before = api.count(BRANCH)
  overview('idle', 3)
  await vi.waitUntil(() => !workspace.find('s1')!.working)
  expect(api.count(BRANCH)).toBe(before + 1)
})

test('deletes nothing that the person was not told of', async () => {
  const known = workspace.find('s1')!
  const queries: string[] = []
  api.answer = ({ method, url }) => {
    if (method !== 'DELETE') return undefined
    const { search } = new URL(url)
    queries.push(search)
    if (search === '?worktree=discard') return new Response(null, { status: 202 })
    const errors = [
      { location: 'files', value: 2 },
      { location: 'commits', value: 1 }
    ]
    const type = 'https://example.com/problems#worktree-has-changes'
    return Response.json({ type, detail: 'no', errors }, { status: 409 })
  }

  expect(await workspace.remove(known)).toBe(false)
  expect(known.atRisk).toEqual({ files: 2, commits: 1 })
  expect(queries).toEqual(['?worktree=remove'])

  expect(await workspace.remove(known)).toBe(true)
  expect(queries).toEqual(['?worktree=remove', '?worktree=remove', '?worktree=discard'])
  // Only the list of the API says that it is gone.
  expect(workspace.find('s1')).toBe(known)
  expect(workspace.status(known).text).toBe('Deleting')

  api.sessions = []
  api.send('minke.overview.v1.changed', {
    listId: 'o',
    previousRevision: 1,
    revision: 2,
    removed: ['s1']
  })
  await vi.waitUntil(() => !workspace.find('s1'))
})

const deletionEvent = (deletion?: Schemas['Deletion']) =>
  api.send('minke.deletion.v1.changed', { deletion }, 's1')
const asks: Schemas['Deletion'] = {
  state: 'needs_you',
  canCancel: true,
  problem: { kind: 'changes', message: 'Changes.', files: 1 }
}

test('an event that is faster than the answer to the deletion is not lost', async () => {
  const known = workspace.find('s1')!
  known.draft.text = 'Half a thought'
  api.answer = ({ method }) =>
    method === 'DELETE' ? new Response(null, { status: 202 }) : undefined
  api.before = async (request) => {
    if (!request.startsWith('DELETE')) return
    deletionEvent(asks)
    await vi.waitUntil(() => known.deletion)
  }
  expect(await workspace.remove(known)).toBe(true)
  expect(known.deletion).toEqual(asks)

  deletionEvent() // Canceled, perhaps in another window.
  await vi.waitUntil(() => !known.deletion)
  expect(workspace.find('s1')).toBe(known)
  expect(known.draft.text).toBe('Half a thought')
})

test('a deletion that was given up says nothing', async () => {
  const known = workspace.find('s1')!
  const given = new AbortController()
  api.before = (request) => {
    if (request.startsWith('DELETE')) given.abort()
  }
  expect(await workspace.remove(known, given.signal)).toBe(false)
  expect(known.problem).toBe('')
  expect(known.deletion).toBeUndefined()
})

test('a session that is being deleted is listed, but not gone to', async () => {
  api.sessions = [
    { ...session('s1'), deletion: { state: 'working', canCancel: false } },
    { ...session('old'), archived: true, deletion: { state: 'working', canCancel: false } },
    { ...session('stuck'), archived: true, deletion: asks },
    session('s2')
  ]
  api.overview = {
    listId: 'o',
    revision: 2,
    rows: api.sessions.map(({ id }) => row(id, 'idle', 2))
  }
  api.send('minke.events.v1.missed', {})
  await vi.waitUntil(() => workspace.find('s2'))

  const ids = (sessions: { id: string }[]) => sessions.map(({ id }) => id).sort()
  expect(ids(workspace.recent())).toEqual(['s2'])
  expect(ids(workspace.listed('app').shown)).toEqual(['s1', 's2', 'stuck'])
  expect(workspace.after(workspace.find('s2')!)).toBeUndefined()
  expect(workspace.after(workspace.find('s1')!)?.id).toBe('s2')
  const found = await workspace.search('s', '', new AbortController().signal)
  expect(ids(found.map((one) => one.session))).toEqual(['s2', 'stuck'])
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

test('a skill is sent with the message, alone too, and is back in the box when it failed', async () => {
  const known = workspace.find('s1')!
  const skill = {
    name: 'write-pr',
    group: 'project' as const,
    hasFile: true,
    available: true,
    problems: [],
    warnings: []
  }
  const bodies: unknown[] = []
  api.answer = (request) => {
    if (!request.url.includes('/messages/')) return undefined
    void request
      .clone()
      .json()
      .then((body) => bodies.push(body))
    return undefined // The fake API refuses it.
  }
  known.draft.skill = skill
  await workspace.send(known)
  expect(known.draft.skill).toBe(skill)
  expect(known.draft.text).toBe('')
  await vi.waitUntil(() => bodies.length)
  expect(bodies[0]).toMatchObject({ skill: 'write-pr', text: '' })
})

test('a subagent in the background goes on while Claude waits for an answer', async () => {
  const tool = { kind: 'command' as const, name: 'Bash', title: 'make' }
  const requests = [{ id: 'r', toolKey: 'other', tool }]
  const agent: Schemas['ChatRow'] = {
    key: 'agent',
    order: 2,
    revision: 1,
    item: {
      kind: 'tool',
      tool: { kind: 'agent', name: 'Agent', title: 'Look' },
      result: { output: 'Async agent launched successfully.', background: true }
    }
  }
  const head = { status: 'needs_you' as const, since: AT, requests }
  api.overview = { listId: 'o', revision: 1, rows: [row('s1', 'needs_you')] }
  api.chat = {
    listId: 'c',
    revision: 1,
    rows: [agent, { key: 'head', order: 0, revision: 1, head }]
  }
  const { activity } = workspace.find('s1')!
  workspace.show(workspace.find('s1')!)
  await vi.waitUntil(() => activity.all.length)
  expect(activity.goesOn(activity.all[0]!)).toBe(true)
})

/** Starts a session with three files, of which only the first can be copied before `go`. */
async function startWithFiles() {
  let go = () => {}
  const mayGo = new Promise<void>((done) => (go = done))
  let copies = 0
  const sent: { text: string; attachments: string[] }[] = []
  api.before = async (request) => {
    if (/^PUT .*attachments/.test(request) && ++copies === 2) await mayGo
  }
  api.answer = (request) => {
    if (request.url.includes('/messages/')) {
      void request.json().then((body) => sent.push(body))
      return new Response(null, { status: 202 })
    }
    if (request.url.includes('/attachments/'))
      return request.method === 'PUT' ? Response.json({}) : new Response(null, { status: 204 })
    return request.method === 'PUT' ? Response.json(session('new')) : undefined
  }
  const starting = new NewSession()
  Object.assign(starting, { name: 'new', base: 'main' })
  starting.draft.text = 'Look'
  starting.draft.attach(['one', 'two', 'three'].map((name) => new File(['x'], name)))
  const started = await workspace.start('app', starting)
  if (typeof started === 'string') throw new Error(started)
  const { draft } = started
  await vi.waitUntil(() => draft.files[0]!.state === 'copied' && copies === 2)
  return { draft, sent, go }
}

test('a file can be taken out while the first message waits for its files', async () => {
  const { draft, sent, go } = await startWithFiles()
  const [one, two, three] = draft.files
  expect(sent).toEqual([])
  draft.remove(one!)
  draft.remove(three!)
  go()
  await vi.waitUntil(() => sent.length)
  expect(sent).toEqual([{ text: 'Look', attachments: [two!.id] }])
  expect(api.requests).toContain(`DELETE /sessions/new/attachments/${one!.id}`)
  expect(draft.files).toEqual([])
})

test('a first message that is being changed does not go by itself', async () => {
  const { draft, sent, go } = await startWithFiles()
  draft.text = 'Look at'
  go()
  await draft.settled()
  await new Promise((done) => setTimeout(done))
  expect(sent).toEqual([])
  expect(draft.text).toBe('Look at')
  expect(draft.blocked).toBe(false)
})

test('asks nothing about a branch without a worktree, and still sees that files changed', async () => {
  const { branch, baseBranch, ...rest } = session('s1')
  expect([branch, baseBranch]).toEqual(['s1', 'main'])
  api.sessions = [{ ...rest, location: 'project' }]
  api.disconnect()
  const known = workspace.find('s1')!
  await vi.waitUntil(() => !known.hasWorktree, { timeout: 3_000 })
  api.requests.length = 0
  const close = workspace.show(known)
  await vi.waitUntil(() => texts().length)
  const before = known.looks
  known.readBranch(true)
  expect(known.looks).toBe(before + 1)
  api.send('minke.code_review.v1.changed', {}, 's1')
  api.send('minke.worktree.v1.changed', { condition: 'ready' }, 's1')
  await vi.waitUntil(() => known.looks > before + 1)
  expect(api.requests.filter((name) => /branch|changes|code-review/.test(name))).toEqual([])
  close()
})

test('starts a session in the project folder without a branch or a sandbox', async () => {
  let body: Promise<unknown> | undefined
  api.answer = (request) => {
    if (request.method !== 'PUT') return undefined
    body = request.clone().json()
    return Response.json({ detail: 'no' }, { status: 409 })
  }
  const starting = new NewSession()
  starting.name = ' Tidy up '
  starting.base = 'main'
  starting.runtime = 'docker'
  starting.inProject = true
  await workspace.start('app', starting)
  expect(await body).toEqual({ projectId: 'p1', name: 'Tidy up', location: 'project' })
})
