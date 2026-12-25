import { afterEach, beforeEach, expect, test, vi } from 'vitest'
import type { ColorRequest } from './coloring-messages'
import { Colorer, PATIENCE_MS } from './colorer'

/** A worker that answers when it is told to. */
class FakeWorker {
  onmessage?: (event: { data: unknown }) => void
  onerror?: (event: { message: string }) => void
  asked: ColorRequest[] = []
  terminate = vi.fn()
  postMessage(request: ColorRequest) {
    this.asked.push(request)
  }
  get last() {
    return this.asked.at(-1)!
  }
  answer() {
    const { id, lines } = this.last
    this.onmessage!({ data: { id, lines: lines.map((text) => [{ text, look: 'word' }]) } })
  }
}

let workers: FakeWorker[]
let colorer: Colorer
const problems = vi.spyOn(console, 'error')
const stays = new AbortController().signal
const colored = (text: string) => [[{ text, look: 'word' }]]
const ask = (text: string, signal = stays) => colorer.ask([text], 'go', signal)

beforeEach(() => {
  vi.useFakeTimers()
  problems.mockReset().mockImplementation(() => {})
  workers = []
  colorer = new Colorer(() => {
    const worker = new FakeWorker()
    workers.push(worker)
    return worker as unknown as Worker
  })
})
afterEach(() => vi.useRealTimers())

test('starts no worker before it is asked', () => {
  expect(workers).toHaveLength(0)
})

test('asks for one text at a time, and for the newest first', async () => {
  const all = [ask('a'), ask('b'), ask('c')]
  const [worker] = workers as [FakeWorker]
  expect(worker.asked.map(({ lines }) => lines[0])).toEqual(['a'])
  worker.answer()
  worker.answer()
  worker.answer()
  expect(worker.asked.map(({ lines }) => lines[0])).toEqual(['a', 'c', 'b'])
  expect(await Promise.all(all)).toEqual(['a', 'b', 'c'].map(colored))
  expect(workers).toHaveLength(1)
})

test('keeps answers, but not without end', async () => {
  void ask('a')
  workers[0]!.answer()
  expect(colorer.known(['a'], 'go')).toEqual(colored('a'))
  expect(colorer.known(['a'], 'rust')).toBeUndefined()
  expect(await ask('a')).toEqual(colored('a'))
  expect(workers[0]!.asked).toHaveLength(1)

  void ask('b'.repeat(999_999))
  workers[0]!.answer()
  expect(colorer.known(['a'], 'go')).toBeUndefined()
})

test('leaves out what nobody waits for any more', () => {
  const gone = new AbortController()
  void ask('a')
  void ask('b')
  void ask('c', gone.signal)
  gone.abort()
  workers[0]!.answer()
  expect(workers[0]!.last.lines).toEqual(['b'])
})

test('replaces a worker that takes too long, and does not try that text again', async () => {
  const slow = ask('slow')
  await vi.advanceTimersByTimeAsync(PATIENCE_MS)
  expect(await slow).toBeUndefined()
  expect(workers[0]!.terminate).toHaveBeenCalled()
  expect(await ask('slow')).toBeUndefined()

  const next = ask('next')
  workers[1]!.answer()
  expect(await next).toEqual(colored('next'))
  expect(problems).toHaveBeenCalledTimes(1)
})

test('goes on after a text that could not be read', async () => {
  const bad = ask('bad')
  workers[0]!.onmessage!({ data: { id: workers[0]!.last.id, failed: 'no grammar' } })
  expect(await bad).toBeUndefined()
  const good = ask('good')
  workers[0]!.answer()
  expect(await good).toEqual(colored('good'))
})

test('stops asking when workers do not start here', async () => {
  const all = [ask('a'), ask('b')]
  workers[0]!.onerror!({ message: 'refused' })
  expect(await Promise.all(all)).toEqual([undefined, undefined])
  expect(await ask('c')).toBeUndefined()
  expect(workers).toHaveLength(1)
  expect(problems).toHaveBeenCalledTimes(1)
})

test('forgets a version that another has replaced, but not that it failed', async () => {
  void ask('a')
  workers[0]!.answer()
  const bad = ask('bad')
  workers[0]!.onmessage!({ data: { id: workers[0]!.last.id, failed: 'no' } })
  await bad
  colorer.forget(['a'], 'go')
  colorer.forget(['bad'], 'go')
  expect(colorer.known(['a'], 'go')).toBeUndefined()
  void ask('bad')
  expect(workers[0]!.asked).toHaveLength(2)
  void ask('a')
  expect(workers[0]!.asked).toHaveLength(3)
})
