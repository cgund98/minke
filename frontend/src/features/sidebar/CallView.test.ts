import { render, screen } from '@testing-library/svelte'
import { tick } from 'svelte'
import { afterEach, beforeEach, expect, test, vi } from 'vitest'
import { Activity, type CallSource } from '../../state/activity.svelte'
import type { Call } from '../../state/calls'
import { Sidebar } from '../../state/sidebar.svelte'
import CallView from './CallView.svelte'

const call: Call = {
  key: 'a',
  kind: 'command',
  name: 'Bash',
  title: 'make',
  description: '',
  state: 'done',
  result: { output: 'the start' }
}
const detail = vi.fn<CallSource['detail']>()
let rerender: (props: { call: Call }) => Promise<void>

beforeEach(() => {
  vi.useFakeTimers()
  detail.mockReset()
})
afterEach(() => vi.useRealTimers())

function show(more: Partial<Call> = {}, rest: Partial<CallSource> = {}) {
  const source = {
    groups: [],
    hasOlder: false,
    working: false,
    detail,
    ...rest
  } as unknown as CallSource
  const activity = new Activity(source, new Sidebar())
  ;({ rerender } = render(CallView, {
    activity,
    call: { ...call, ...more },
    listed: false,
    folder: '',
    onfile: () => {}
  }))
  return activity
}
async function settle(ms = 0) {
  await vi.advanceTimersByTimeAsync(ms)
  await tick()
}

test('shows what the chat has until the CLI has saved the result', async () => {
  detail.mockResolvedValueOnce({ input: '{}' })
  detail.mockResolvedValue({ input: '{}', result: { output: 'the start\nand the end' } })
  show()
  await settle()
  expect(screen.getByText('the start')).toBeTruthy()
  expect(screen.queryByText('and the end')).toBeNull()
  await settle(500)
  expect(screen.getByText('and the end')).toBeTruthy()
})

test('says so when a call cannot be read in full', async () => {
  detail.mockResolvedValue(undefined)
  show()
  await settle(10_000)
  expect(screen.getByText('the start')).toBeTruthy()
  expect(screen.getByText(/could not be read/)).toBeTruthy()
})

test('reads a call again when it ends, and not with every change to the chat', async () => {
  detail.mockResolvedValue({ input: '{}', result: { output: 'done now' } })
  show({ state: 'running', result: undefined })
  await settle()
  await rerender({ call: { ...call, state: 'running', result: undefined } })
  await settle()
  expect(detail).toHaveBeenCalledTimes(1)
  await rerender({ call })
  await settle()
  expect(detail).toHaveBeenCalledTimes(2)
  expect(screen.getByText('done now')).toBeTruthy()
})

test('shows what a subagent in the background says, and not that it was started', async () => {
  const result = { output: 'Async agent launched successfully.', background: true }
  const agent: Partial<Call> = { kind: 'agent', name: 'Agent', title: 'Look', result }
  detail.mockResolvedValue({ input: '{"prompt":"Look around"}', result })
  const activity = show(agent, {
    working: true,
    groups: [{ key: 'a', calls: [{ ...call, ...agent }] }],
    inner: async () => ({ calls: [], said: 'Nothing so far' })
  })
  await settle()
  expect(screen.getByText('It works in the background.')).toBeTruthy()
  expect(screen.queryByText(/launched/)).toBeNull()

  const end = activity.follow()
  await settle()
  expect(screen.getByText('Nothing so far')).toBeTruthy()
  expect(screen.getByText('Said last')).toBeTruthy()
  end()
})
