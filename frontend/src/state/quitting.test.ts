import { afterEach, beforeEach, expect, test, vi } from 'vitest'
import type { ApiClient } from '../api/client'
import * as shell from '../infra/shell'
import { describeRunning, Quitting, type Running } from './quitting.svelte'

vi.mock('../infra/shell')

let request: () => void
beforeEach(() => {
  vi.mocked(shell.onQuitRequested).mockImplementation(async (callback) => {
    request = callback
  })
})
afterEach(() => void vi.clearAllMocks())

const nothing: Running = { agents: [], sandboxes: [], terminals: [] }
const busy: Running = { agents: ['a'], sandboxes: [], terminals: [] }

async function asked(answer?: () => Promise<{ data?: Running }>) {
  const api = answer && ({ GET: answer } as unknown as ApiClient)
  const quitting = new Quitting(() => api)
  await quitting.listen()
  vi.mocked(shell.quit).mockClear()
  request()
  await vi.waitFor(() =>
    expect(quitting.running ?? vi.mocked(shell.quit).mock.calls[0]).toBeDefined()
  )
  return quitting
}

test('asks only when something would be cut off', async () => {
  await asked(async () => ({ data: nothing }))
  expect(shell.quit).toHaveBeenCalledOnce()

  const quitting = await asked(async () => ({ data: busy }))
  expect(shell.quit).not.toHaveBeenCalled()
  await quitting.stay()
  expect(quitting.running).toBeUndefined()
  expect(shell.stay).toHaveBeenCalledOnce()

  request()
  await vi.waitFor(() => expect(quitting.running).toEqual(busy))
  await quitting.quit()
  await quitting.stay() // The dialog closes, and says so.
  expect(shell.quit).toHaveBeenCalledOnce()
  expect(shell.stay).toHaveBeenCalledOnce()
})

test('quits when the API is gone, or refuses', async () => {
  for (const answer of [
    undefined,
    () => Promise.reject(new TypeError('Load failed')),
    async () => ({})
  ]) {
    await asked(answer)
    expect(shell.quit).toHaveBeenCalledOnce()
  }
})

test('asks for a sandbox that is being set up', async () => {
  const running = { agents: [], sandboxes: ['a'], terminals: [] }
  await asked(async () => ({ data: running }))
  expect(shell.quit).not.toHaveBeenCalled()
  expect(describeRunning(running, (id) => id)).toEqual([
    'The sandbox of a is being set up.',
    'The setup is cut off.'
  ])
  const all = { agents: ['a'], sandboxes: ['b', 'c'], terminals: [{ sessionId: 'd', commands: 1 }] }
  expect(describeRunning(all, (id) => id)).toEqual([
    'Claude is working in a.',
    'The sandboxes of b and c are being set up.',
    '1 command is running in a terminal of d.',
    'Claude stops where it is, the setup is cut off, and the command ends.'
  ])
})

test('names up to three sessions of each kind', () => {
  const say = (agents: string[], ...terminals: [string, number][]) =>
    describeRunning(
      {
        agents,
        sandboxes: [],
        terminals: terminals.map(([sessionId, commands]) => ({ sessionId, commands }))
      },
      (id) => (id === 'unknown' ? undefined : id)
    )
  expect(say(['a', 'b'], ['a', 3])).toEqual([
    'Claude is working in a and b.',
    '3 commands are running in terminals of a.',
    'Claude stops where it is, and the commands end.'
  ])
  expect(say(['a', 'b', 'c', 'd', 'unknown'])).toEqual([
    'Claude is working in a, b, c, and 2 more.',
    'Claude stops where it is.'
  ])
  expect(say([], ['unknown', 1])).toEqual([
    '1 command is running in a terminal of a session.',
    'The command ends.'
  ])
})
