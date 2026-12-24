// @vitest-environment node
import { mkdtemp, rm, utimes, writeFile } from 'node:fs/promises'
import { connect } from 'node:net'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { afterEach, beforeEach, expect, test, vi } from 'vitest'
import { UsageError } from './arguments'
import { Background, withLock, type Handler } from './background'
import { Problems } from './problems'
import { line, readLines, type Answer } from './protocol'

let folder: string
let background: Background | undefined
beforeEach(async () => void (folder = await mkdtemp(join(tmpdir(), 'app-cli-'))))
afterEach(async () => {
  void background?.stop()
  background = undefined
  await rm(folder, { recursive: true })
})

async function listen(handle: Handler, problems = new Problems(), idle = 60_000, onIdle = vi.fn()) {
  background = new Background(handle, problems, idle, onIdle)
  await background.listen(join(folder, 's'))
}

/** Sends a command, and returns what it prints. */
async function ask(command: string, socket = connect(join(folder, 's'))) {
  const said = { stdout: '', stderr: '', exit: -1 }
  socket.write(line({ command, arguments: [], options: {} }))
  for await (const message of readLines(socket)) {
    const answer = message as Answer
    if ('exit' in answer) said.exit = answer.exit
    else said[answer.to] += Buffer.from(answer.base64, 'base64').toString()
  }
  return said
}

test('prints problems, the result, and an exit code', async () => {
  const problems = new Problems()
  await listen(async (_, { say }) => {
    say('done')
    setTimeout(() => problems.add('500 GET /x'), 50)
  }, problems)
  expect(await ask('click')).toEqual({ stdout: 'done\n', stderr: '500 GET /x\n', exit: 0 })
})

test('a failure is 1, and wrong use is 2', async () => {
  await listen(async ({ command }) => {
    if (command === 'click') throw new Error('\u001b[2mno such button\u001b[22m')
    throw new UsageError('wrong')
  })
  expect(await ask('click')).toEqual({ stdout: '', stderr: 'no such button\n', exit: 1 })
  expect((await ask('events')).exit).toBe(2)
})

test('commands on the page wait for each other, and the others do not', async () => {
  const steps: string[] = []
  let finish = () => {}
  await listen(async ({ command }) => {
    steps.push(command)
    if (command === 'click') await new Promise<void>((resolve) => (finish = resolve))
  })
  const click = ask('click')
  await vi.waitFor(() => expect(steps).toEqual(['click']))
  const snapshot = ask('snapshot')
  await ask('events')
  expect(steps).toEqual(['click', 'events'])
  finish()
  await Promise.all([click, snapshot])
  expect(steps).toEqual(['click', 'events', 'snapshot'])
})

test('after a stop, those that wait are refused and all get an answer', async () => {
  let finish = () => {}
  await listen(() => new Promise<void>((resolve) => (finish = resolve)))
  const running = ask('click')
  const waiting = ask('snapshot')
  // Both have arrived once the server has two connections and one of them runs.
  await new Promise((resolve) => setTimeout(resolve, 100))
  const stopped = background!.stop()
  finish()
  expect((await running).exit).toBe(0)
  expect(await waiting).toMatchObject({ stderr: 'The copy has been stopped.\n', exit: 1 })
  await stopped
})

test('tells a command when whoever asked has gone', async () => {
  const gone = vi.fn()
  const started = vi.fn()
  await listen(async (_, { signal }) => {
    started()
    await new Promise((resolve) => signal.addEventListener('abort', resolve))
    gone()
  })
  const socket = connect(join(folder, 's'))
  void ask('events', socket).catch(() => {})
  await vi.waitFor(() => expect(started).toHaveBeenCalled())
  socket.destroy()
  await vi.waitFor(() => expect(gone).toHaveBeenCalled())
})

test('says when it has been idle, but not during a command', async () => {
  const onIdle = vi.fn()
  await listen(
    () => new Promise((resolve) => setTimeout(resolve, 200)),
    new Problems(),
    100,
    onIdle
  )
  await ask('events')
  expect(onIdle).not.toHaveBeenCalled()
  await vi.waitFor(() => expect(onIdle).toHaveBeenCalled())
})

test('a lock lets one in at a time, and one that was left behind does not count', async () => {
  const file = join(folder, 'lock')
  await writeFile(file, '')
  await utimes(file, 0, 0)
  let inside = 0
  const enter = () =>
    withLock(file, async () => {
      expect(++inside).toBe(1)
      await new Promise((resolve) => setTimeout(resolve, 20))
      inside--
    })
  await Promise.all([enter(), enter(), enter()])
})
