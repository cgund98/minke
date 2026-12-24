import type { Page } from '@playwright/test'
import { EventEmitter } from 'node:events'
import { afterEach, beforeEach, expect, test, vi } from 'vitest'
import { Problems } from './problems'

beforeEach(() => void vi.useFakeTimers())
afterEach(() => void vi.useRealTimers())

/** Settles, and returns how long that took. */
async function settle(problems: Problems): Promise<number> {
  const start = Date.now()
  let end = 0
  void problems.settle().then(() => (end = Date.now()))
  await vi.advanceTimersByTimeAsync(5000)
  return end - start
}

test('waits for a problem that comes late', async () => {
  const problems = new Problems()
  setTimeout(() => problems.add('late'), 200)
  expect(await settle(problems)).toBe(450)
  expect(problems.take()).toEqual(['late'])
  expect(problems.take()).toEqual([])
})

test('does not wait for ever', async () => {
  const problems = new Problems()
  const noise = setInterval(() => problems.add('again'), 100)
  expect(await settle(problems)).toBe(2000)
  clearInterval(noise)
})

test('counts what is too much to print', () => {
  const problems = new Problems()
  for (let i = 0; i < 60; i++) problems.add('again')
  expect(problems.take().at(-1)).toBe('… and 10 more')
})

test('collects from the page and the log', () => {
  const problems = new Problems()
  const page = new EventEmitter()
  problems.watchPage(page as unknown as Page)
  const answered = (status: number, path: string) =>
    page.emit('response', {
      status: () => status,
      url: () => `http://127.0.0.1:1${path}`,
      request: () => ({ method: () => 'GET' })
    })
  page.emit('pageerror', new Error('thrown'))
  page.emit('console', { type: () => 'error', text: () => 'said' })
  page.emit('console', { type: () => 'warning', text: () => 'nothing' })
  answered(500, '/api/v1/chat')
  answered(422, '/api/v1/chat')
  problems.watchLogLine('time=2026-12-24T16:49:19Z level=ERROR msg=broken')
  problems.watchLogLine('time=2026-12-24T16:49:19Z level=INFO msg="level=ERROR is fine"')
  expect(problems.take()).toEqual([
    'page error: thrown',
    'console error: said',
    '500 GET /api/v1/chat',
    'api log: time=2026-12-24T16:49:19Z level=ERROR msg=broken'
  ])
})
