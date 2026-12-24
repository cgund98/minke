import { afterEach, beforeEach, expect, test, vi } from 'vitest'
import type { Schemas } from '../api/events'
import type { Answer } from '../api/request'
import { LiveFile, POLL_MS } from './live-file.svelte'

type File = Schemas['WorktreeFile']
const text = (content: string): File => ({ kind: 'text', text: content, version: content })
const missing: File = { kind: 'missing', version: 'missing' }

/** What the API has. Like the API, it answers with nothing when nothing is new. */
let now: Answer<File>
let read: ReturnType<typeof vi.fn<(unless?: string) => Promise<Answer<File>>>>
let file: LiveFile
let end: () => void

const next = () => vi.advanceTimersByTimeAsync(POLL_MS)

function setHidden(hidden: boolean) {
  vi.spyOn(document, 'hidden', 'get').mockReturnValue(hidden)
  document.dispatchEvent(new Event('visibilitychange'))
}

beforeEach(async () => {
  vi.useFakeTimers()
  now = { data: text('one') }
  read = vi.fn(async (unless) => (now.data && now.data.version === unless ? {} : now))
  file = new LiveFile(read)
  end = file.follow()
  await vi.advanceTimersByTimeAsync(0)
})
afterEach(() => {
  end()
  vi.restoreAllMocks()
  vi.useRealTimers()
})

test('reads at once, and shows what is new later', async () => {
  const first = file.view
  expect(first?.text).toBe('one')
  await next()
  expect(read).toHaveBeenLastCalledWith('one')
  expect(file.view).toBe(first)

  now = { data: text('two') }
  await next()
  expect(file.view?.text).toBe('two')
})

test('waits for an answer before it asks again, and drops one that is too late', async () => {
  let answer!: (file: Answer<File>) => void
  read.mockImplementation(() => new Promise((resolve) => (answer = resolve)))
  await next()
  await next()
  await next()
  expect(read).toHaveBeenCalledTimes(2)

  end()
  answer({ data: text('late') })
  await next()
  expect(file.view?.text).toBe('one')
  expect(read).toHaveBeenCalledTimes(2)
})

test('rests while the page is hidden, and reads at once when it is back', async () => {
  setHidden(true)
  await next()
  await next()
  expect(read).toHaveBeenCalledTimes(1)
  now = { data: text('two') }
  setHidden(false)
  await vi.advanceTimersByTimeAsync(0)
  expect(file.view?.text).toBe('two')
})

test('a file is gone only when it is gone twice', async () => {
  now = { data: missing }
  await next()
  expect(file.view?.text).toBe('one')
  now = { data: text('one') }
  await next()
  now = { data: missing }
  await next()
  expect(file.view?.text).toBe('one')
  await next()
  expect(file.view?.kind).toBe('missing')

  now = { data: text('back') }
  await next()
  expect(file.view?.text).toBe('back')
})

test('keeps what it shows when a request fails, and goes on', async () => {
  now = { problem: 'Not reached.' }
  await next()
  expect(file.view?.text).toBe('one')
  expect(file.problem).toBe('Not reached.')
  now = { data: text('two') }
  await next()
  expect(file.view?.text).toBe('two')
  expect(file.problem).toBe('')
})

test('a refresh reads at once, and does not count what was asked before', async () => {
  const answers: ((file: Answer<File>) => void)[] = []
  read.mockImplementation(() => new Promise((resolve) => answers.push(resolve)))
  await next()
  let isDone = false
  void file.refresh().then(() => (isDone = true))
  answers[0]!({ data: text('old') })
  await vi.advanceTimersByTimeAsync(0)
  expect([file.view?.text, isDone]).toEqual(['one', false])
  answers[1]!({ data: text('new') })
  await vi.advanceTimersByTimeAsync(0)
  expect([file.view?.text, isDone]).toEqual(['new', true])
  await next()
  expect(read).toHaveBeenCalledTimes(4)
})
