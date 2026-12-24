import { fireEvent, render, screen } from '@testing-library/svelte'
import { tick } from 'svelte'
import { afterEach, beforeEach, expect, test, vi } from 'vitest'
import { LiveFile, POLL_MS } from '../../state/live-file.svelte'
import type { LiveSession } from '../../state/live-session.svelte'
import { Sidebar } from '../../state/sidebar.svelte'
import LiveFileWindow from './LiveFileWindow.svelte'

let text: string
let sidebar: Sidebar
const read = vi.fn(async () => ({ data: { kind: 'text' as const, text, version: text } }))

beforeEach(async () => {
  vi.useFakeTimers()
  read.mockClear()
  text = 'one'
  sidebar = new Sidebar()
  const file = new LiveFile(read)
  const session = { info: { folder: '/w' }, sidebar, branch: { all: [] }, file: () => file }
  render(LiveFileWindow, { session: session as unknown as LiveSession, path: 'a.ts' })
  await settle()
})
afterEach(() => vi.useRealTimers())

async function settle(ms = 0) {
  await vi.advanceTimersByTimeAsync(ms)
  await tick()
}

test('waits between reads, also when the file is new each time', async () => {
  for (const [index, next] of ['two', 'three', 'four'].entries()) {
    text = next
    await settle(POLL_MS)
    expect(screen.getByText(next)).toBeTruthy()
    expect(read).toHaveBeenCalledTimes(index + 2)
  }
})

test('a link to a line reads the file before it scrolls', async () => {
  text = 'one\ntwo\nthree'
  sidebar.showFile({ path: 'a.ts', line: 3 })
  await tick()
  expect(read).toHaveBeenCalledTimes(2)
  expect(sidebar.place).toBeDefined()
  await settle()
  expect(screen.getByText('three')).toBeTruthy()
  expect(sidebar.place).toBeUndefined()
})

test('a browser says that it cannot open the file in an app', async () => {
  await fireEvent.keyDown(screen.getByRole('button', { name: 'File actions' }), { key: 'Enter' })
  await settle()
  const item = screen.getByRole('menuitem', { name: /^Open in…/ })
  expect(item.getAttribute('aria-disabled')).toBe('true')
  expect(item.textContent).toContain('Desktop app only')
})
