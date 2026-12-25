import { flushSync } from 'svelte'
import { afterEach, beforeEach, expect, test, vi } from 'vitest'
import type { Colored, Colorer } from './colorer'
import { coloring, PAUSE_MS } from './coloring.svelte'
import type { Language } from './syntax'

const inColor = (lines: string[]): Colored => lines.map((text) => [{ text, look: 'word' as const }])

let lines = $state.raw<string[]>([])
let language = $state<Language>()
let parts: (index: number) => { text: string; look?: string }[]
let stop: () => void
let answers: ((colored: Colored) => void)[]
const ask = vi.fn<Colorer['ask']>(() => new Promise((done) => answers.push(done)))
const known = vi.fn<() => Colored>()
const forget = vi.fn<Colorer['forget']>()

/** Which lines have colors. */
const looks = () => lines.map((_, index) => !!parts(index)[0]?.look)

beforeEach(() => {
  vi.useFakeTimers()
  ask.mockClear()
  known.mockReset()
  forget.mockClear()
  answers = []
  lines = ['a', 'b']
  language = 'go'
})
afterEach(() => {
  stop()
  vi.useRealTimers()
})

function start() {
  stop = $effect.root(() => {
    parts = coloring(() => ({ lines, language }), { ask, known, forget })
  })
  flushSync()
}
async function settle(ms = 0) {
  flushSync()
  await vi.advanceTimersByTimeAsync(ms)
}

test('shows lines at once, and their colors later', async () => {
  start()
  expect(parts(0)).toEqual([{ text: 'a' }])
  answers[0]!(inColor(lines))
  await settle()
  expect(looks()).toEqual([true, true])
})

test('starts with the colors that it had before', () => {
  known.mockReturnValue(inColor(lines))
  start()
  expect(looks()).toEqual([true, true])
})

test('keeps the colors of lines that stay, also when they move', async () => {
  start()
  answers[0]!(inColor(lines))
  await settle()
  lines = ['new', 'a', 'b']
  flushSync()
  expect(looks()).toEqual([false, true, true])
  expect(parts(0)).toEqual([{ text: 'new' }])
})

test('colors a text that keeps changing', async () => {
  start()
  for (const text of ['c', 'd', 'e']) {
    lines = [...lines, text]
    await settle(PAUSE_MS / 10)
  }
  expect(ask).toHaveBeenCalledTimes(1)
  // Old by now, but right for the lines that it is about.
  answers[0]!(inColor(['a', 'b']))
  await settle()
  expect(looks()).toEqual([true, true, false, false, false])
  await settle(PAUSE_MS)
  expect(ask).toHaveBeenCalledTimes(2)
  expect(ask.mock.lastCall![0]).toEqual(['a', 'b', 'c', 'd', 'e'])
})

test('never shows another text than that of the line', async () => {
  start()
  answers[0]!([[{ text: 'x' }]])
  await settle()
  expect([parts(0), parts(1)]).toEqual([[{ text: 'a' }], [{ text: 'b' }]])
})

test('leaves out the end of a Windows line', () => {
  lines = ['a\r']
  start()
  expect(ask.mock.lastCall![0]).toEqual(['a'])
  expect(parts(0)).toEqual([{ text: 'a' }])
})

test('drops the colors with the language, and asks for nothing without one', async () => {
  start()
  answers[0]!(inColor(lines))
  await settle()
  language = undefined
  await settle(PAUSE_MS)
  expect(looks()).toEqual([false, false])
  expect(ask).toHaveBeenCalledTimes(1)
})

test('waits for nothing once it is gone', () => {
  start()
  stop()
  expect(ask.mock.lastCall![2].aborted).toBe(true)
})

test('a line that grows keeps its colors', async () => {
  lines = ['a', '// b', "'c", "'d'", 'e']
  start()
  const looks = ['word', 'note', 'string', 'string', 'word'] as const
  answers[0]!(lines.map((text, index) => [{ text, look: looks[index] }]))
  await settle()
  lines = ['a1', '// b1', "'c1", "'d'1", 'e']
  flushSync()
  expect(lines.map((_, index) => parts(index))).toEqual([
    [{ text: 'a', look: 'word' }, { text: '1' }],
    [{ text: '// b1', look: 'note' }],
    [{ text: "'c1", look: 'string' }],
    [{ text: "'d'", look: 'string' }, { text: '1' }],
    [{ text: 'e', look: 'word' }]
  ])
})

test('drops the old colors when a new text gets none', async () => {
  start()
  answers[0]!(inColor(lines))
  await settle()
  lines = ['a', 'c']
  await settle(PAUSE_MS)
  answers[1]!(undefined)
  await settle()
  expect(looks()).toEqual([false, false])
})

test('lets go of each version that has been replaced, and of no other', async () => {
  start()
  answers[0]!(inColor(['a', 'b']))
  await settle()
  lines = ['a', 'b']
  await settle(PAUSE_MS)
  answers[1]!(inColor(['a', 'b']))
  await settle()
  expect(forget).not.toHaveBeenCalled()
  lines = ['a', 'c']
  await settle(PAUSE_MS)
  answers[2]!(inColor(['a', 'c']))
  await settle()
  expect(forget.mock.calls).toEqual([[['a', 'b'], 'go']])
})
