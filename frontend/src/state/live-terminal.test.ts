import { afterEach, beforeEach, expect, test, vi } from 'vitest'
import { createApiClient } from '../api/client'
import { LiveTerminal, RETRY_MS, type Screen } from './live-terminal.svelte'

const PATH = '/api/v1/sessions/s1/terminals/t1'

interface Sent {
  name: string
  body?: Record<string, unknown>
}

let requests: Sent[]
/** Answers in place of a success. */
let answer: (name: string) => Response | undefined | Promise<Response | undefined>
let streams: ReadableStreamDefaultController<Uint8Array>[]
let shells: number
let drawn: string
/** What has to happen before the screen has drawn, one after another. */
let drawing: (() => void)[]
let slow: boolean
let terminal: LiveTerminal
let leave: () => void

const screen: Screen = {
  size: { columns: 90, rows: 30 },
  clear: () => (drawn = ''),
  draw(bytes, done) {
    drawn += new TextDecoder().decode(bytes)
    if (slow) drawing.push(done)
    else done()
  }
}
const names = () => requests.map(({ name }) => name)
const typed = () =>
  requests.filter(({ name }) => name === 'POST /input').map(({ body }) => atob(String(body!.data)))
const type = (text: string) => terminal.type(new TextEncoder().encode(text))
const settle = () => vi.advanceTimersByTimeAsync(0)

function send(event: string, data: unknown = {}) {
  streams
    .at(-1)!
    .enqueue(new TextEncoder().encode(`event: ${event}\ndata: ${JSON.stringify(data)}\n\n`))
}
const output = (text: string, position = text.length) =>
  send('output', { data: btoa(text), position })

beforeEach(async () => {
  vi.useFakeTimers()
  requests = []
  answer = () => undefined
  streams = []
  shells = 0
  drawn = ''
  drawing = []
  slow = false
  vi.stubGlobal('fetch', async (input: RequestInfo) => {
    const request = new Request(input)
    const { pathname, search } = new URL(request.url)
    const name = `${request.method} ${pathname.replace(PATH, '')}${search}`
    const text = await request.text()
    requests.push({ name, body: text ? JSON.parse(text) : undefined })
    const other = await answer(name)
    if (other) return other
    if (request.method === 'PUT')
      return Response.json({ id: 't1', number: 1, shellId: `shell${++shells}` })
    if (request.method === 'GET')
      return new Response(new ReadableStream({ start: (stream) => void streams.push(stream) }))
    return new Response(null, { status: 204 })
  })
  const client = createApiClient({ origin: 'http://127.0.0.1:5000', token: 'secret' })
  terminal = new LiveTerminal('t1', { client, sessionId: 's1' })
  leave = terminal.show(screen)
  await settle()
})
afterEach(() => {
  leave()
  vi.useRealTimers()
  vi.unstubAllGlobals()
})

test('starts a shell of the size of the window, and draws it', async () => {
  expect(requests[0]).toEqual({ name: 'PUT ', body: { columns: 90, rows: 30 } })
  expect(names()).toContain('GET /stream?shellId=shell1')
  output('$ ')
  await settle()
  expect(drawn).toBe('$ ')
})

test('sends nothing before the old output is drawn', async () => {
  leave()
  slow = true
  leave = terminal.show(screen)
  await settle()
  output('a question')
  send('replayed')
  await settle()
  type('an answer')
  drawing.forEach((done) => done())
  type('ls')
  await settle()
  expect(typed()).toEqual(['ls'])
})

test('keeps what is typed while a new shell starts', async () => {
  leave()
  terminal.renew()
  let go!: () => void
  answer = (name) =>
    name === 'PUT ' ? new Promise((resolve) => (go = () => resolve(undefined))) : undefined
  leave = terminal.show(screen)
  type('l')
  type('s')
  await settle()
  expect(typed()).toEqual([])
  go()
  await settle()
  expect(typed()).toEqual(['ls'])
})

test('types in order, one request at a time', async () => {
  send('replayed')
  await settle()
  let go!: () => void
  answer = () => new Promise((resolve) => (go = () => resolve(undefined)))
  type('a')
  type('b')
  type('c')
  await settle()
  expect(typed()).toEqual(['a'])
  answer = () => undefined
  go()
  await settle()
  expect(typed()).toEqual(['a', 'bc'])
})

test('a request that failed is not sent again, nor what waited for it', async () => {
  send('replayed')
  await settle()
  answer = (name) => {
    if (name === 'POST /input') throw new Error('lost')
    return undefined
  }
  type('rm x\r')
  type('more')
  await settle()
  expect(terminal.lost).toBe(true)
  answer = () => undefined
  type('ls')
  await settle()
  expect(typed()).toEqual(['rm x\r', 'ls'])
})

test('says how far it has drawn, after every 64 KB', async () => {
  slow = true
  output('a', 40_000)
  output('b', 80_000)
  output('c', 120_000)
  output('d', 150_000)
  await settle()
  expect(names()).not.toContain('POST /drawn')
  drawing.forEach((done) => done())
  await settle()
  const reports = requests.filter(({ name }) => name === 'POST /drawn')
  expect(reports.map(({ body }) => body!.position)).toEqual([80_000, 150_000])
})

test('connects again to the same shell, and draws it from the start', async () => {
  output('one')
  await settle()
  streams.at(-1)!.close()
  await settle()
  expect(terminal.lost).toBe(true)
  await vi.advanceTimersByTimeAsync(RETRY_MS)
  output('one two')
  await settle()
  expect(drawn).toBe('one two')
  expect(terminal.lost).toBe(false)
  expect(shells).toBe(1)
})

test('what an earlier connection still draws counts for nothing', async () => {
  slow = true
  output('a question', 70_000)
  send('replayed')
  await settle()
  const old = drawing
  drawing = []
  streams.at(-1)!.close()
  await vi.advanceTimersByTimeAsync(RETRY_MS)
  output('a question', 70_000)
  send('replayed')
  await settle()
  old.forEach((done) => done())
  type('an answer')
  await settle()
  expect(typed()).toEqual([])
  expect(names()).not.toContain('POST /drawn')
  drawing.forEach((done) => done())
  type('ls')
  await settle()
  expect(typed()).toEqual(['ls'])
})

test('after input that nobody reads, only Ctrl+C goes on', async () => {
  send('replayed')
  await settle()
  let refuse!: () => void
  const refused = { type: 'x#input-not-read', detail: 'nobody reads', status: 409 }
  answer = (name) =>
    name === 'POST /input'
      ? new Promise((resolve) => (refuse = () => resolve(Response.json(refused, { status: 409 }))))
      : undefined
  type('much')
  type('rm x')
  type('\x03')
  await settle()
  answer = () => undefined
  refuse()
  await settle()
  expect(typed()).toEqual(['much', '\x03'])
  expect(terminal.unread).toBe(false)
  expect(terminal.lost).toBe(false)
})

test('after earlier input that nobody read, what follows goes on, but not the rest of a paste', async () => {
  send('replayed')
  await settle()
  let refuse!: () => void
  const refused = { type: 'x#earlier-input-not-read', detail: 'nobody read it', status: 409 }
  answer = (name) =>
    name === 'POST /input'
      ? new Promise((resolve) => (refuse = () => resolve(Response.json(refused, { status: 409 }))))
      : undefined
  const piece = 512 * 1024
  type('a'.repeat(piece) + 'rest')
  type('ls')
  await settle()
  answer = () => undefined
  refuse()
  await settle()
  expect(typed()).toEqual(['a'.repeat(piece), 'ls'])
  expect(terminal.lost).toBe(false)
})

test('keeps its shell while no window shows it', async () => {
  leave()
  await vi.advanceTimersByTimeAsync(10 * RETRY_MS)
  expect(streams).toHaveLength(1)
  leave = terminal.show(screen)
  await settle()
  expect(shells).toBe(1)
  expect(names().findLast((name) => name.startsWith('GET'))).toBe('GET /stream?shellId=shell1')
})

test('shows how a shell ended until a new one is asked for', async () => {
  output('bye')
  send('ended', { reason: 'exited', exitCode: 3 })
  await settle()
  expect(terminal.ended).toEqual({ reason: 'exited', exitCode: 3 })
  expect(drawn).toBe('bye')
  type('late')
  await vi.advanceTimersByTimeAsync(RETRY_MS)
  expect(typed()).toEqual([])
  expect(streams).toHaveLength(1)

  leave()
  terminal.renew()
  leave = terminal.show(screen)
  await settle()
  expect(terminal.ended).toBeUndefined()
  expect(names().findLast((name) => name.startsWith('GET'))).toBe('GET /stream?shellId=shell2')
})

test('takes a shell back from another window', async () => {
  send('ended', { reason: 'taken_over' })
  await settle()
  leave()
  terminal.renew()
  leave = terminal.show(screen)
  await settle()
  expect(shells).toBe(1)
  expect(streams).toHaveLength(2)
})

test('says why no shell could start', async () => {
  leave()
  terminal.renew()
  answer = () => Response.json({ detail: 'ten are open', status: 409 }, { status: 409 })
  leave = terminal.show(screen)
  await settle()
  expect(terminal.problem).toBe('Ten are open.')
})

test('closing waits for a start, so that no shell is left', async () => {
  leave()
  terminal.renew()
  let go!: () => void
  answer = (name) =>
    name === 'PUT ' ? new Promise((resolve) => (go = () => resolve(undefined))) : undefined
  leave = terminal.show(screen)
  await settle()
  const closed = terminal.close()
  await settle()
  expect(names()).not.toContain('DELETE ')
  go()
  expect(await closed).toBe('')
  expect(names()).toContain('DELETE ')
})
