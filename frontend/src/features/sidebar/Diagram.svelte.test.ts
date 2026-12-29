import { render, screen } from '@testing-library/svelte'
import { afterEach, beforeEach, expect, test, vi } from 'vitest'
import { theme } from '../../state/theme.svelte'
import * as diagram from './diagram'
import Diagram from './Diagram.svelte'

const PAUSE_MS = 200
const picture = (width = 10) => ({
  svg: new Blob(['<svg/>'], { type: 'image/svg+xml' }),
  width,
  height: 5
})

beforeEach(() => {
  vi.useFakeTimers()
  vi.stubGlobal(
    'IntersectionObserver',
    class {
      constructor(private readonly seen: (entries: { isIntersecting: boolean }[]) => void) {}
      observe() {
        queueMicrotask(() => this.seen([{ isIntersecting: true }]))
      }
      disconnect() {}
    }
  )
})
afterEach(() => {
  vi.useRealTimers()
  vi.unstubAllGlobals()
  vi.restoreAllMocks()
  theme.use('Umber')
})

const settle = (ms = 0) => vi.advanceTimersByTimeAsync(ms)

test('draws again when the palette changes', async () => {
  const draw = vi.spyOn(diagram, 'draw').mockResolvedValue(picture())
  render(Diagram, { lines: ['graph TD', '  A-->B'] })
  await settle()
  expect(draw).toHaveBeenCalledTimes(1)
  theme.use('Fog')
  await settle(PAUSE_MS)
  expect(draw).toHaveBeenCalledTimes(2)
})

test('waits for a text that grows, and draws only its last version', async () => {
  const draw = vi.spyOn(diagram, 'draw').mockResolvedValue(picture())
  const { rerender } = render(Diagram, { lines: ['graph TD'] })
  await settle()
  expect(draw).toHaveBeenCalledTimes(1)
  await rerender({ lines: ['graph TD', '  A'] })
  await settle(PAUSE_MS / 2)
  await rerender({ lines: ['graph TD', '  A-->B'] })
  await settle(PAUSE_MS - 1)
  expect(draw).toHaveBeenCalledTimes(1)
  await settle(1)
  expect(draw).toHaveBeenCalledTimes(2)
  expect(draw.mock.calls[1]![0]).toBe('graph TD\n  A-->B')
})

test('does not delay the first drawing, but a change while it is under way', async () => {
  let finish!: (drawn: diagram.Drawn) => void
  const draw = vi
    .spyOn(diagram, 'draw')
    .mockImplementationOnce(() => new Promise((resolve) => (finish = resolve)))
    .mockResolvedValue(picture())
  const { rerender } = render(Diagram, { lines: ['graph TD'] })
  await settle()
  expect(draw).toHaveBeenCalledTimes(1)
  // Nothing has come back yet. A text that Claude writes must not start a drawing for each word.
  await rerender({ lines: ['graph TD', '  A'] })
  await settle(PAUSE_MS - 1)
  expect(draw).toHaveBeenCalledTimes(1)
  await settle(1)
  expect(draw).toHaveBeenCalledTimes(2)
  finish(picture())
})

test('an answer for an older text is dropped', async () => {
  let finish!: (drawn: diagram.Drawn) => void
  vi.spyOn(diagram, 'draw')
    .mockImplementationOnce(() => new Promise((resolve) => (finish = resolve)))
    .mockResolvedValue(picture(20))
  const { rerender } = render(Diagram, { lines: ['graph TD', '  A--'] })
  await settle()
  await rerender({ lines: ['graph TD', '  A-->B'] })
  await settle(PAUSE_MS)
  expect(screen.getByRole('img', { name: 'Diagram' })).toBeTruthy()
  finish({ error: 'Parse error on line 2' })
  await settle()
  expect(screen.queryByText('Parse error on line 2')).toBeNull()
})

test('a text that stops being valid shows as code, unless Claude is still writing it', async () => {
  vi.spyOn(diagram, 'draw')
    .mockResolvedValueOnce(picture())
    .mockResolvedValue({ error: 'Parse error on line 2' })
  const { rerender } = render(Diagram, { lines: ['graph TD'], waits: true })
  await settle()
  expect(screen.getByRole('img', { name: 'Diagram' })).toBeTruthy()
  await rerender({ lines: ['graph TD', '  A--'], waits: true })
  await settle(PAUSE_MS)
  // The old picture stays, without an error.
  expect(screen.getByRole('img', { name: 'Diagram' })).toBeTruthy()
  expect(screen.queryByText('Parse error on line 2')).toBeNull()
  await rerender({ lines: ['graph TD', '  A--'], waits: false })
  await settle()
  expect(screen.queryByRole('img', { name: 'Diagram' })).toBeNull()
  expect(screen.getByRole('region', { name: 'Diagram source' })).toBeTruthy()
  expect(screen.getByText('Parse error on line 2')).toBeTruthy()
})
