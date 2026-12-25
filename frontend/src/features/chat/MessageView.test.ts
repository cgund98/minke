import { render, screen } from '@testing-library/svelte'
import { describe, expect, test, vi } from 'vitest'
import type { Message } from '../../state/types'
import { parse } from '../sidebar/markdown'
import MessageView from './MessageView.svelte'

vi.mock('../sidebar/markdown', async (load) => {
  const real = await load<typeof import('../sidebar/markdown')>()
  return { ...real, parse: vi.fn(real.parse) }
})

test('a message with the same text is not parsed again', async () => {
  const message = (text: string): Message =>
    ({ id: '1', role: 'agent', parts: [{ kind: 'markdown', text }] }) as never
  const { rerender } = render(MessageView, {
    message: message('one'),
    activity: {} as never,
    oncall: () => {},
    linkTo: () => undefined
  })
  await rerender({ message: message('one') })
  expect(parse).toHaveBeenCalledTimes(1)
  await rerender({ message: message('two') })
  expect(parse).toHaveBeenCalledTimes(2)
  expect(screen.getByText('two')).toBeTruthy()
})

describe('calls', () => {
  const callsOf = (count: number, state: string) => ({
    kind: 'calls',
    key: 'c1',
    calls: Array.from({ length: count }, (_, index) => ({
      key: `c${index + 1}`,
      kind: 'read',
      name: 'Read',
      title: 'a.ts',
      description: '',
      state: index === count - 1 ? state : 'done',
      at: index * 1000,
      endedAt: index === count - 1 && state === 'running' ? undefined : index * 1000 + 500
    }))
  })
  const text = { kind: 'markdown', text: 'Done' }
  const message = (...parts: unknown[]): Message => ({ kind: 'agent', parts }) as never
  const line = (key: string) => document.querySelector(`[data-call=${key}]`)
  const show = (first: Message, isUnfolded = false) =>
    render(MessageView, {
      message: first,
      activity: { isUnfolded: () => isUnfolded, showsAll: () => false, innerOf: () => [] } as never,
      isLast: true,
      working: true,
      oncall: () => {},
      linkTo: () => undefined
    })

  test('the last one keeps its line until something follows it', async () => {
    const { rerender } = show(message(callsOf(1, 'running')))
    const before = line('c1')
    expect(before).toBeTruthy()
    await rerender({ message: message(callsOf(1, 'done')) })
    expect(line('c1')).toBe(before)
    await rerender({ message: message(callsOf(1, 'done'), text) })
    expect(line('c1')).toBeNull()
    await rerender({ message: message(callsOf(1, 'done')), isLast: false })
    expect(line('c1')).toBeNull()
  })

  test('the last one keeps its line below an open list that is cut', async () => {
    const { rerender } = show(message(callsOf(30, 'running')), true)
    expect(line('c30')).toBeTruthy()
    await rerender({ message: message(callsOf(30, 'done')) })
    expect(line('c30')).toBeTruthy()
    expect(line('c29')).toBeNull()
    await rerender({ message: message(callsOf(30, 'done'), text) })
    expect(line('c30')).toBeNull()
  })

  test('the time of a group does not come and go between calls', async () => {
    const { rerender } = show(message(callsOf(2, 'done')))
    expect(screen.queryByText('1.5s')).toBeNull()
    await rerender({ message: message(callsOf(2, 'done'), text) })
    expect(screen.getByText('1.5s')).toBeTruthy()
    await rerender({ message: message(callsOf(2, 'done')), working: false })
    expect(screen.getByText('1.5s')).toBeTruthy()
  })
})
