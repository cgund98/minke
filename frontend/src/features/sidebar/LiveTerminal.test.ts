import { fireEvent, render, screen } from '@testing-library/svelte'
import { afterEach, beforeEach, expect, test, vi } from 'vitest'
import { createApiClient } from '../../api/client'
import type { Schemas } from '../../api/events'
import { FakeApi } from '../../api/fake-api'
import { LiveWorkspace } from '../../state/live-workspace.svelte'
import type { TerminalWindow } from '../../state/sidebar.svelte'
import LiveTerminal from './LiveTerminal.svelte'

// xterm.js measures letters, and there are none without a browser.
vi.mock('./terminal-screen', () => ({
  terminalScreen: () => ({
    size: { columns: 80, rows: 24 },
    clear: () => {},
    draw: (_bytes: Uint8Array, done: () => void) => done(),
    focus: () => {},
    recolor: () => {},
    setReadable: () => {},
    dispose: () => {}
  })
}))

const AT = '2026-01-02T03:04:05Z'
let api: FakeApi
let workspace: LiveWorkspace
let stop: () => void
let state: Schemas['SandboxState']
let stream: ReadableStreamDefaultController<Uint8Array> | undefined
let shells: number

const opens = () => api.requests.filter((name) => name.startsWith('PUT /sessions/s1/terminals/'))
const closes = () => api.requests.filter((name) => name.startsWith('DELETE '))
const change = (phase: Schemas['SandboxState']['phase']) =>
  api.send('minke.sandbox.v1.changed', { ...state, phase }, 's1')

beforeEach(async () => {
  shells = 0
  stream = undefined
  state = { phase: 'running', since: AT, runtime: 'docker', isolated: true }
  api = new FakeApi()
  api.projects = [{ id: 'p1', name: 'app', folder: '/work/app', createdAt: AT, lastUsedAt: AT }]
  api.sessions = [
    {
      id: 's1',
      projectId: 'p1',
      name: 'one',
      folder: '/work/app/one',
      isolated: true,
      archived: false,
      terminals: [{ id: 'old', number: 2 }],
      createdAt: AT,
      branch: 'one',
      baseBranch: 'main',
      location: 'worktree',
      worktree: { condition: 'ready' }
    }
  ]
  api.answer = (request) => {
    if (request.url.endsWith('/sandbox/details'))
      return Response.json({
        ports: [{ inside: 5173, outside: 50001 }],
        mounts: [],
        setup: [],
        settings: 'current'
      })
    if (request.url.includes('/s1/sandbox')) return Response.json(state)
    if (request.url.includes('/stream?'))
      return new Response(new ReadableStream({ start: (made) => void (stream = made) }))
    if (request.method === 'PUT') return Response.json({ shellId: `shell${++shells}` })
    if (request.url.includes('/terminals/')) return new Response(null, { status: 204 })
    return undefined
  }
  vi.stubGlobal('fetch', api.fetch)
  workspace = new LiveWorkspace()
  stop = workspace.follow(createApiClient({ origin: 'http://127.0.0.1:5000', token: 'secret' }))
  await vi.waitUntil(() => workspace.ready)
})
afterEach(() => stop())

async function open() {
  const session = workspace.find('s1')!
  await session.environment.load()
  const id = session.sidebar.showTool('terminal') as TerminalWindow
  return { session, id, ...render(LiveTerminal, { session, id }) }
}

const end = (reason: string, exitCode?: number) =>
  stream!.enqueue(
    new TextEncoder().encode(`event: ended\ndata: ${JSON.stringify({ reason, exitCode })}\n\n`)
  )

test.each<[Schemas['SandboxState']['phase'], RegExp, string | undefined]>([
  ['stopped', /The container is not running/, 'Start the container'],
  ['failed', /The container did not start/, 'Start the container'],
  ['setting_up', /The container is setting up/, undefined],
  ['deleting', /The container is being deleted/, undefined],
  ['unavailable', /The container cannot be reached/, undefined]
])('while it is %s, it says so and starts nothing', async (phase, words, button) => {
  state = { ...state, phase }
  await open()
  expect(screen.getByText(words)).toBeTruthy()
  expect(screen.queryAllByRole('button').map((found) => found.textContent.trim())).toEqual(
    button ? [button] : []
  )
  expect(opens()).toEqual([])
})

test('a shell opens by itself once the container runs, also after a failed setup', async () => {
  state = { ...state, phase: 'setting_up' }
  await open()
  change('setup_failed')
  await vi.waitFor(() => expect(opens()).toHaveLength(1))
  expect(screen.getByText('Inside the container')).toBeTruthy()
})

test('in a VM, it says so', async () => {
  state = { ...state, runtime: 'microvm' }
  Object.assign(workspace.find('s1')!.info, { runtime: 'microvm' })
  await open()
  expect(await screen.findByText('Inside the VM')).toBeTruthy()
  await vi.waitUntil(() => stream)
  change('stopped')
  end('sandbox_stopped')
  await screen.findByText('The VM was stopped or restarted.')
  expect(screen.getByRole('button', { name: 'Start the VM' })).toBeTruthy()
})

test('links to the servers in the container', async () => {
  await open()
  const link = await screen.findByRole('link', { name: '5173' })
  expect(link.getAttribute('href')).toBe('http://localhost:50001')
})

test('says how the shell ended, and starts another when asked', async () => {
  await open()
  await vi.waitUntil(() => stream)
  change('stopped')
  end('sandbox_stopped')
  await screen.findByText('The container was stopped or restarted.')
  expect(screen.queryByRole('button', { name: 'New shell' })).toBeNull()
  expect(screen.getByRole('button', { name: 'Start the container' })).toBeTruthy()
  change('running')
  expect(opens()).toHaveLength(1)
  await fireEvent.click(await screen.findByRole('button', { name: 'New shell' }))
  await vi.waitFor(() => expect(opens()).toHaveLength(2))
  expect(screen.queryByText('The container was stopped or restarted.')).toBeNull()
})

test('a shell that failed says its code', async () => {
  await open()
  await vi.waitUntil(() => stream)
  end('exited', 3)
  await screen.findByText('The shell has ended with code 3.')
})

test('only closing its tab ends a shell', async () => {
  const { session, id, unmount } = await open()
  await vi.waitFor(() => expect(opens()).toHaveLength(1))
  unmount()
  session.sidebar.move(id, session.sidebar.bottom)
  expect(closes()).toEqual([])
  session.sidebar.close(id)
  await vi.waitFor(() => expect(closes()).toHaveLength(1))
})

test('a shell from before a reload has its tab again', async () => {
  const { sidebar } = workspace.find('s1')!
  expect(sidebar.open).toBe(true)
  expect(sidebar.top.tabs).toEqual(['terminal:2/old'])
  sidebar.close('terminal:2/old')
  await vi.waitFor(() => expect(closes()).toEqual(['DELETE /sessions/s1/terminals/old']))
})
