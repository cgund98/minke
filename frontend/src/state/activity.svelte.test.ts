import { flushSync } from 'svelte'
import { afterEach, beforeEach, expect, test, vi } from 'vitest'
import { Activity, FIND_AGAIN_MS, FIND_MS, POLL_MS, type CallSource } from './activity.svelte'
import type { Call } from './calls'
import { Sidebar } from './sidebar.svelte'

const call = (key: string, more: Partial<Call> = {}): Call => ({
  key,
  kind: 'command',
  name: 'Bash',
  title: `run ${key}`,
  description: '',
  state: 'done',
  result: { output: '' },
  ...more
})
const agent = (more: Partial<Call> = {}) => call('agent', { kind: 'agent', ...more })

let groups = $state.raw<CallSource['groups']>([])
let working = $state(false)
const source = {
  get groups() {
    return groups
  },
  set groups(next) {
    groups = next
  },
  hasOlder: false,
  get working() {
    return working
  },
  set working(next) {
    working = next
  },
  loadOlder: vi.fn<CallSource['loadOlder']>(),
  detail: vi.fn(),
  inner: vi.fn<CallSource['inner']>(),
  find: vi.fn<CallSource['find']>()
}
let sidebar: Sidebar
let activity: Activity

beforeEach(() => {
  vi.useFakeTimers()
  vi.resetAllMocks()
  Object.assign(source, { hasOlder: false, working: false })
  source.groups = [
    { key: 'a', calls: [call('a'), call('b', { state: 'failed' })] },
    { key: 'c', calls: [call('c', { kind: 'read' })] }
  ]
  sidebar = new Sidebar()
  activity = new Activity(source, sidebar)
})
afterEach(() => vi.useRealTimers())

const keys = () => activity.calls.map(({ key }) => key)

test('shows a call that the filter would hide, and marks it only while the window shows', () => {
  activity.filter = 'Failed'
  expect(keys()).toEqual(['b'])
  activity.show('c')
  expect(activity.filter).toBe('All calls')
  expect(activity.current?.key).toBe('c')
  expect(activity.marked?.key).toBe('c')
  sidebar.show('changes')
  expect(activity.marked).toBeUndefined()
})

test('steps through the calls, and has the chat follow', async () => {
  await activity.step(1)
  expect(activity.target).toEqual({ key: 'b', focus: false })
  await activity.step(1)
  await activity.step(1)
  expect(activity.current?.key).toBe('c')
})

test('goes on to earlier calls that were not loaded', async () => {
  source.hasOlder = true
  source.loadOlder.mockImplementation(async () => {
    source.groups = [{ key: 'y', calls: [call('y'), call('z')] }, ...source.groups]
    return true
  })
  await activity.step(-1)
  expect(activity.current?.key).toBe('z')
  expect(activity.target).toEqual({ key: 'z', focus: false })
})

test('finds what is loaded at once, and whole outputs a little later', async () => {
  source.find.mockResolvedValue(['c'])
  activity.words = 'run b'
  expect(keys()).toEqual(['b'])
  await vi.advanceTimersByTimeAsync(FIND_MS)
  expect(source.find).toHaveBeenCalledExactlyOnceWith('run b')
  expect(keys()).toEqual(['b', 'c'])
  // What was found for other words does not count.
  activity.words = 'run a'
  expect(keys()).toEqual(['a'])
})

test('an answer for words that have changed is dropped', async () => {
  let answer = (keys: string[]): void => void keys
  source.find.mockReturnValueOnce(new Promise((resolve) => (answer = resolve)))
  activity.words = 'one'
  await vi.advanceTimersByTimeAsync(FIND_MS)
  activity.words = 'run a'
  answer(['c'])
  await vi.advanceTimersByTimeAsync(0)
  expect(keys()).toEqual(['a'])
})

test('leads back to the call in the chat, or to the summary of another group', () => {
  activity.show('b')
  activity.goTo('a', false)
  expect(activity.unfolded.has('a')).toBe(true)
  expect(activity.target).toEqual({ key: 'b', focus: true })
  expect(sidebar.open).toBe(true)
  activity.goTo('c', true)
  expect(activity.target).toEqual({ key: 'c', focus: true, isGroup: true })
  expect(sidebar.open).toBe(false)
})

test('reads what a subagent does until it has ended', async () => {
  const inner = call('inner', { inside: 'agent' })
  source.inner.mockResolvedValue({ calls: [inner] })
  source.groups = [{ key: 'agent', calls: [agent({ state: 'running', result: undefined })] }]
  const end = $effect.root(() => {
    $effect(() => activity.follow())
  })
  flushSync()
  await vi.advanceTimersByTimeAsync(0)
  expect(keys()).toEqual(['agent', 'inner'])
  await vi.advanceTimersByTimeAsync(POLL_MS)
  expect(source.inner).toHaveBeenCalledTimes(2)
  end()
  await vi.advanceTimersByTimeAsync(POLL_MS * 3)
  expect(source.inner).toHaveBeenCalledTimes(2)
})

test('reads the calls of a subagent that has ended once', async () => {
  source.inner.mockResolvedValue({ calls: [call('inner')] })
  source.groups = [{ key: 'agent', calls: [agent({ result: { output: '', calls: 1 } })] }]
  for (let i = 0; i < 2; i++) {
    const end = activity.follow()
    await vi.advanceTimersByTimeAsync(POLL_MS * 2)
    end()
  }
  expect(source.inner).toHaveBeenCalledTimes(1)
})

/** Runs what the window runs while it shows. */
function openWindow() {
  const end = $effect.root(() => {
    $effect(() => activity.follow())
    $effect(() => activity.findAgain())
  })
  flushSync()
  return end
}
const background = () => agent({ result: { output: 'launched', background: true } })

test('follows a subagent in the background again after Claude has waited', async () => {
  source.inner.mockResolvedValue({ calls: [] })
  source.groups = [{ key: 'agent', calls: [background()] }]
  source.working = true
  const end = openWindow()
  await vi.advanceTimersByTimeAsync(0)
  source.working = false
  flushSync()
  await vi.advanceTimersByTimeAsync(POLL_MS * 3)

  source.working = true
  flushSync()
  source.inner.mockResolvedValue({ calls: [call('late', { inside: 'agent' })], said: 'Found it' })
  await vi.advanceTimersByTimeAsync(POLL_MS)
  expect(keys()).toEqual(['agent', 'late'])
  expect(activity.saidBy(activity.all[0]!)).toBe('Found it')
  end()
})

test('reads a subagent again when the CLI has not saved its last calls, and gives up', async () => {
  source.inner.mockResolvedValue({ calls: [call('one')] })
  source.groups = [{ key: 'agent', calls: [agent({ result: { output: '', calls: 2 } })] }]
  const end = openWindow()
  await vi.advanceTimersByTimeAsync(0)
  source.inner.mockResolvedValueOnce({ calls: [call('one'), call('two')] })
  await vi.advanceTimersByTimeAsync(POLL_MS)
  expect(keys()).toEqual(['agent', 'one', 'two'])
  await vi.advanceTimersByTimeAsync(POLL_MS * 20)
  expect(source.inner).toHaveBeenCalledTimes(2)
  end()

  activity = new Activity(source, sidebar)
  source.inner.mockClear()
  const endAgain = openWindow()
  await vi.advanceTimersByTimeAsync(POLL_MS * 20)
  expect(source.inner).toHaveBeenCalledTimes(5)
  endAgain()
})

test('a group stays open when earlier calls of it are loaded', () => {
  const group = { key: 'b', calls: [call('b'), call('c')] }
  activity.fold(group, true)
  activity.showAll(group)
  const longer = { key: 'a', calls: [call('a'), ...group.calls] }
  expect(activity.isUnfolded(longer)).toBe(true)
  expect(activity.showsAll(longer)).toBe(true)
  activity.fold(longer, false)
  expect(activity.isUnfolded(longer)).toBe(false)
})

test('searches again when a call has ended', async () => {
  source.find.mockResolvedValue([])
  source.groups = [{ key: 'a', calls: [call('a', { state: 'running', result: undefined })] }]
  const end = openWindow()
  activity.words = 'needle'
  await vi.advanceTimersByTimeAsync(FIND_MS)
  expect(keys()).toEqual([])

  source.find.mockResolvedValue(['a'])
  source.groups = [{ key: 'a', calls: [call('a')] }]
  flushSync()
  await vi.advanceTimersByTimeAsync(FIND_AGAIN_MS)
  expect(keys()).toEqual(['a'])
  await vi.advanceTimersByTimeAsync(FIND_AGAIN_MS * 5)
  expect(source.find).toHaveBeenCalledTimes(2)
  end()
})

test('says when whole outputs could not be searched, until they were', async () => {
  source.find.mockResolvedValueOnce(undefined)
  activity.words = 'needle'
  await vi.advanceTimersByTimeAsync(FIND_MS)
  expect(activity.searchFailed).toBe(true)
  source.find.mockResolvedValueOnce([])
  activity.words = 'needle'
  await vi.advanceTimersByTimeAsync(FIND_MS)
  expect(activity.searchFailed).toBe(false)
})

test('steps back to a call that the filter lists, however far away', async () => {
  source.groups = [{ key: 'c', calls: [call('c')] }]
  source.hasOlder = true
  activity.filter = 'Failed'
  source.loadOlder.mockImplementationOnce(async () => {
    source.groups = [{ key: 'b', calls: [call('b')] }, ...source.groups]
    return true
  })
  source.loadOlder.mockImplementationOnce(async () => {
    const calls = [call('x', { state: 'failed' }), call('y', { state: 'failed' })]
    source.groups = [{ key: 'x', calls }, ...source.groups]
    return true
  })
  await activity.step(-1)
  expect(activity.current?.key).toBe('y')
})

test('stops stepping back when earlier messages cannot be loaded', async () => {
  source.hasOlder = true
  source.loadOlder.mockResolvedValue(false)
  await activity.step(-1)
  expect(source.loadOlder).toHaveBeenCalledTimes(1)
  expect(activity.current?.key).toBe('a')
})
