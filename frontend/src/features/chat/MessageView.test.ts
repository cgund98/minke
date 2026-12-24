import { render, screen } from '@testing-library/svelte'
import { expect, test, vi } from 'vitest'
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
