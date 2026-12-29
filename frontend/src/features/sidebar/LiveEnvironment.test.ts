import { fireEvent, render, screen, within } from '@testing-library/svelte'
import { afterEach, beforeEach, expect, test, vi } from 'vitest'
import { createApiClient } from '../../api/client'
import type { Schemas } from '../../api/events'
import { FakeApi } from '../../api/fake-api'
import { LiveWorkspace } from '../../state/live-workspace.svelte'
import LiveEnvironment from './LiveEnvironment.svelte'

const AT = '2026-01-02T03:04:05Z'
const DETAILS = '/sessions/s1/sandbox/details'

let api: FakeApi
let workspace: LiveWorkspace
let stop: () => void
let state: Schemas['SandboxState']
let details: Schemas['SandboxDetails']
let config: Schemas['SandboxConfig']

beforeEach(async () => {
  state = { phase: 'running', since: AT, runtime: 'docker', isolated: true }
  details = {
    runtimeName: 'Docker',
    name: 'minke-s1-g1',
    id: '0123456789abcdef',
    image: 'app:1',
    memoryUsedMb: 300,
    memoryLimitMb: 4096,
    cpus: 2,
    ports: [{ inside: 5173, outside: 50001 }],
    mounts: [
      { purpose: 'Worktree', path: '/work/app/one', access: 'write' },
      { purpose: 'Claude’s token', path: '/tokens/claude', access: 'read' }
    ],
    setup: [
      { command: 'pnpm install', done: true },
      { command: 'make seed', done: false }
    ],
    settings: 'current',
    skillsChanged: false
  }
  config = {
    exists: true,
    defaults: { runtime: 'docker', image: 'd:1', vmImage: 'v:1', memoryMb: 4096, cpus: 2 },
    path: '',
    imageArchiveCommand: '',
    approved: false,
    revision: 'r',
    settings: { image: 'app:2' }
  }
  api = new FakeApi()
  api.projects = [{ id: 'p1', name: 'app', folder: '/work/app', createdAt: AT, lastUsedAt: AT }]
  api.sessions = [
    {
      id: 's1',
      projectId: 'p1',
      name: 'one',
      folder: '/work/app/one',
      isolated: true,
      runtime: 'docker',
      archived: false,
      terminals: [],
      createdAt: AT,
      branch: 'one',
      baseBranch: 'main',
      location: 'worktree',
      worktree: { condition: 'creating' }
    }
  ]
  api.answer = (request) => {
    if (request.url.endsWith(DETAILS)) return Response.json(details)
    if (request.url.endsWith('/approve')) {
      config = { ...config, approved: true }
      details = { ...details, settings: 'changed' }
    }
    if (request.url.includes('/sandbox-config')) return Response.json(config)
    if (request.url.includes('/s1/sandbox')) return Response.json(state)
    return undefined
  }
  vi.stubGlobal('fetch', api.fetch)
  workspace = new LiveWorkspace()
  stop = workspace.follow(createApiClient({ origin: 'http://127.0.0.1:5000', token: 'secret' }))
  await vi.waitUntil(() => workspace.ready)
})
afterEach(() => stop())

function asVM() {
  details = { ...details, runtimeName: 'microsandbox' }
  Object.assign(workspace.find('s1')!.info, { runtime: 'microvm' })
}

async function openChoice() {
  const trigger = screen.getByRole('button', { name: 'Change sandbox' })
  trigger.focus()
  await fireEvent.keyDown(trigger, { key: 'Enter' })
}

async function choose(name: string) {
  await openChoice()
  await fireEvent.click(await screen.findByRole('menuitem', { name }))
}

async function open() {
  const session = workspace.find('s1')!
  await session.environment.load()
  await session.environment.measure()
  return render(LiveEnvironment, { workspace, session })
}

test.each<[Partial<Schemas['SandboxState']>, string, string | undefined]>([
  [{}, 'Running in a container', 'Restart'],
  [{ phase: 'working', operation: 'restart' }, 'Container is restarting', undefined],
  [{ phase: 'setting_up', stage: 'setup' }, 'Container is being set up', undefined],
  [{ phase: 'stopped' }, 'Container stopped', 'Start'],
  [{ phase: 'stopped', since: undefined }, 'Container has not started yet', 'Start'],
  [{ phase: 'stopped', stopCause: 'out_of_memory' }, 'ran out of memory', 'Start again'],
  [{ phase: 'setup_failed' }, 'Setup failed', 'Try again'],
  [{ phase: 'failed' }, 'Container did not start', 'Try again'],
  [{ phase: 'unavailable' }, 'Docker does not answer', 'Check again'],
  [
    { phase: 'unavailable', elsewhere: true },
    'Another Docker has this container',
    'Make a new container'
  ]
])('%o says so, and offers what helps', async (changes, words, button) => {
  state = { ...state, ...changes }
  await open()
  expect(screen.getByRole('status').textContent).toContain(words)
  const buttons = [
    'Restart',
    'Start',
    'Try again',
    'Start again',
    'Check again',
    'Make a new container'
  ]
  expect(buttons.filter((name) => screen.queryByRole('button', { name }))).toEqual(
    button ? [button] : []
  )
})

test.each<[Partial<Schemas['SandboxState']>, string]>([
  [{}, 'Running in a VM'],
  [{ phase: 'stopped' }, 'VM stopped'],
  [{ phase: 'stopped', stopCause: 'idle' }, 'Nothing had used it for a while'],
  [{ phase: 'failed' }, 'VM did not start'],
  [{ phase: 'unavailable', reason: 'VMs only work on Macs for now' }, 'VMs only work on Macs']
])('a VM is called one: %o', async (changes, words) => {
  state = { ...state, runtime: 'microvm', ...changes }
  asVM()
  await open()
  expect(document.body.textContent).toContain(words)
  expect(document.body.textContent).not.toMatch(/container/i)
})

test('a VM says whether it has a Docker, and what it does not reach', async () => {
  asVM()
  details = { ...details, dockerProblem: 'The image has no Docker' }
  await open()
  await fireEvent.click(screen.getByRole('button', { name: /^VM/ }))
  expect(screen.getByText('None. The image has no Docker')).toBeTruthy()
  await fireEvent.click(screen.getByRole('button', { name: /^What it can reach/ }))
  expect(screen.getByText(/nothing on this computer/)).toBeTruthy()
})

test('a new container takes the place of one in another Docker', async () => {
  state = { ...state, phase: 'unavailable', elsewhere: true }
  await open()
  screen.getByRole('button', { name: 'Make a new container' }).click()
  await vi.waitFor(() =>
    expect(api.requests).toContainEqual(expect.stringContaining('/s1/sandbox/rebuild'))
  )
})

test('moves the session to this computer, once the person agrees', async () => {
  state = { ...state, phase: 'unavailable' }
  const bodies: unknown[] = []
  const answer = api.answer
  api.answer = (request) => {
    if (request.method !== 'PUT') return answer(request)
    void request.json().then((body) => bodies.push(body))
    state = { phase: 'running', since: AT, runtime: 'host', isolated: false }
    api.send('minke.sandbox.v1.changed', state, 's1')
    return Response.json(state)
  }
  await open()
  await choose('Host')
  const question = await screen.findByRole('alertdialog')
  expect(question.textContent).toContain('it can reach all of your files')
  expect(api.requests.filter((name) => name.startsWith('PUT'))).toEqual([])
  await fireEvent.click(within(question).getByRole('button', { name: 'Move' }))
  await vi.waitFor(() =>
    expect(screen.getByRole('status').textContent).toContain('Running on this computer')
  )
  expect(api.requests).toContain('PUT /sessions/s1/sandbox/runtime')
  expect(bodies).toEqual([{ runtime: 'host' }])
  expect(workspace.find('s1')!.info).toMatchObject({ runtime: 'host', isolated: false })
})

test('says why the session could not move', async () => {
  const answer = api.answer
  api.answer = (request) =>
    request.method === 'PUT'
      ? Response.json({ status: 502, detail: 'the image is gone' }, { status: 502 })
      : answer(request)
  await open()
  await choose('MicroVM')
  await fireEvent.click(await screen.findByRole('button', { name: 'Move' }))
  expect(await screen.findByText('The image is gone.')).toBeTruthy()
  expect(screen.getByRole('status').textContent).toContain('Running in a container')
})

test('a kind of sandbox that cannot be had says why', async () => {
  vi.spyOn(workspace, 'whyUnavailable').mockImplementation((runtime) =>
    Promise.resolve(
      runtime === 'microvm' ? 'VMs only work on Macs for now\ndial unix: no such file' : ''
    )
  )
  await open()
  await openChoice()
  const vm = await screen.findByRole('menuitem', { name: /MicroVM.*only work on Macs/ })
  expect(vm.getAttribute('aria-disabled')).toBe('true')
  expect(vm.textContent).not.toContain('dial unix')
  const current = screen.getByRole('menuitem', { name: 'Container' })
  expect(current.getAttribute('aria-disabled')).toBe('true')
})

test('follows the events, and links to a server while it runs', async () => {
  await open()
  expect(screen.getByRole('link', { name: 'localhost:50001' }).getAttribute('href')).toBe(
    'http://localhost:50001'
  )
  api.send('minke.sandbox.v1.changed', { ...state, phase: 'stopped' }, 's1')
  await vi.waitFor(() =>
    expect(screen.getByRole('status').textContent).toContain('Container stopped')
  )
  expect(screen.queryByRole('link')).toBeNull()
})

test('a failed setup shows which command it was, and its output', async () => {
  state = {
    ...state,
    phase: 'setup_failed',
    failure: { stage: 'setup', message: 'make seed ended with code 2.', log: 'no database', at: AT }
  }
  await open()
  expect(screen.getAllByRole('listitem').map((item) => item.textContent.trim())).toEqual([
    expect.stringMatching(/^Done:\s*Worktree/),
    expect.stringMatching(/^Done:/),
    expect.stringMatching(/^Done:/),
    expect.stringMatching(/^Done:\s*pnpm install/),
    expect.stringMatching(/^Failed:\s*make seed/)
  ])
  expect(screen.getByRole('region', { name: 'Setup log' }).textContent).toBe('no database')
})

test('an image without Claude fails before the setup', async () => {
  state = {
    ...state,
    phase: 'setup_failed',
    failure: { stage: 'check', message: 'The image needs Claude Code.', at: AT }
  }
  await open()
  expect(screen.getByText('The image needs Claude Code.')).toBeTruthy()
  const failed = screen.getAllByRole('listitem').filter((item) => /Failed:/.test(item.textContent))
  expect(failed.map((item) => item.textContent)).toEqual([expect.stringContaining('What Claude')])
})

test('before the first start, no limit is claimed', async () => {
  state = { ...state, phase: 'stopped', since: undefined }
  details = {
    runtimeName: 'Docker',
    ports: [],
    mounts: [],
    setup: [],
    settings: 'current',
    skillsChanged: false
  }
  await open()
  expect(screen.getByRole('button', { name: /^Resources/ }).textContent).toContain('Set when it')
})

test('settings that were edited are approved here', async () => {
  details = { ...details, settings: 'not_approved' }
  await open()
  await fireEvent.click(await screen.findByRole('button', { name: 'Approve' }))
  await screen.findByText(/settings have changed/)
  expect(screen.queryByRole('button', { name: 'Approve' })).toBeNull()
})

test('says what is within reach', async () => {
  await open()
  await fireEvent.click(screen.getByRole('button', { name: /What it can reach/ }))
  expect(screen.getByText('/tokens/claude')).toBeTruthy()
  expect(screen.getByText('The internet, and servers on this computer')).toBeTruthy()
})

test('measures only while it is open', async () => {
  const { unmount } = await open()
  await vi.waitFor(() => expect(api.count(`GET ${DETAILS}`)).toBeGreaterThan(1))
  unmount()
  vi.useFakeTimers()
  const before = api.count(`GET ${DETAILS}`)
  await vi.advanceTimersByTimeAsync(60_000)
  expect(api.count(`GET ${DETAILS}`)).toBe(before)
  vi.useRealTimers()
})

test('in the project folder there is no branch, and no other sandbox to choose', async () => {
  state = { ...state, phase: 'stopped', runtime: 'host', isolated: false }
  const known = workspace.find('s1')!
  known.info = {
    ...known.info,
    ...{ location: 'project', branch: undefined, baseBranch: undefined },
    ...{ runtime: 'host', isolated: false, folder: '/work/app' }
  }
  const { container } = await open()
  expect(screen.getByRole('heading', { name: 'Project folder' })).toBeTruthy()
  expect(screen.getByRole('status').parentElement?.textContent).toContain('in the project folder')
  expect(screen.queryByRole('button', { name: 'Change sandbox' })).toBeNull()
  expect(screen.queryByRole('button', { name: /^Branch/ })).toBeNull()
  await fireEvent.click(screen.getByRole('button', { name: /What it can reach/ }))
  expect(container.textContent).toContain('Only a session with a worktree')
})

test('a changed list of skills asks for a rebuild, and does not stop anything', async () => {
  details = { ...details, skillsChanged: true }
  await open()
  await screen.findByText(/Your skills or agents have changed/)
  const notice = screen.getByText(/Your skills or agents have changed/).closest('p')!
  await fireEvent.click(within(notice).getByRole('button', { name: 'Rebuild…' }))
  expect(await screen.findByText(/This makes a new/)).toBeTruthy()
  expect(api.count('POST /api/v1/sessions/s1/sandbox/rebuild')).toBe(0)
})
