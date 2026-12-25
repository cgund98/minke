import { describe, expect, test } from 'vitest'
import {
  callFrom,
  copyOf,
  factsOf,
  lasted,
  latestOf,
  linesOf,
  lookOf,
  placeIn,
  spentOn,
  summaryOf,
  troubleOf,
  type Call
} from './calls'

let made = 0
const call = (kind: Call['kind'], more: Partial<Call> = {}): Call => ({
  key: `c${++made}`,
  kind,
  name: kind,
  title: '',
  description: '',
  state: 'done',
  ...more
})

describe('the summary of a group', () => {
  test('counts files once, and says what changed first', () => {
    const calls = [
      call('command'),
      call('read', { path: 'a.ts' }),
      call('read', { path: 'a.ts' }),
      call('search'),
      call('search'),
      call('edit', { path: 'a.ts' }),
      call('agent')
    ]
    expect(summaryOf(calls)).toBe(
      'Edited 1 file, read 1 file, searched 2 times, asked a subagent, ran 1 command'
    )
  })

  test('counts what was attached apart from files of the worktree', () => {
    const read = { attachment: 'a.png', title: '/x/1/a.png' }
    const calls = [
      call('read', read),
      call('read', read),
      call('read', { ...read, title: '/x/2/a.png' }),
      call('read', { path: 'a.ts' })
    ]
    expect(summaryOf(calls)).toBe('Read 2 attachments, read 1 file')
  })

  test('leaves out what still runs, unless that is all', () => {
    const running = call('command', { state: 'running' })
    expect(summaryOf([call('read'), running])).toBe('Read 1 file')
    expect(summaryOf([running])).toBe('Running 1 command')
  })
})

describe('failures', () => {
  const failed = (title: string) => call('command', { title, state: 'failed' })
  const passed = (title: string) => call('command', { title })

  test.each([
    ['none', [passed('make')], undefined],
    ['one', [failed('make'), passed('ls')], { text: '1 failed', open: true }],
    ['one that worked before', [passed('make'), failed('make')], { text: '1 failed', open: true }],
    [
      'one that worked later',
      [failed('make'), passed('make')],
      { text: '1 failed, then passed', open: false }
    ],
    [
      'two, one of them settled',
      [failed('make'), failed('ls'), passed('make')],
      { text: '2 failed', open: true }
    ],
    ['a denied one', [call('command', { state: 'denied' })], undefined]
  ])('%s', (_, calls, trouble) => expect(troubleOf(calls)).toEqual(trouble))
})

test('says how long things took', () => {
  expect([0.24, 4.14, 9.96, 59.6, 107].map(lasted)).toEqual([
    '0.2s',
    '4.1s',
    '10s',
    '1m 0s',
    '1m 47s'
  ])
  const first = call('read', { at: 0, endedAt: 1_000 })
  const second = call('command', { at: 2_000, endedAt: 26_000 })
  expect(spentOn([first, second])).toBe('26s')
  expect(spentOn([first, call('command', { at: 2_000, state: 'running' })])).toBe('')
  // The person may have thought about it for an hour.
  expect(spentOn([first, { ...second, decision: 'allow_once' }])).toBe('')
  // It has only started.
  const agent = call('agent', { at: 0, endedAt: 1, result: { output: '', background: true } })
  expect(spentOn([agent])).toBe('')
  expect(factsOf(agent)).toContain('in the background')
})

test('a call without a result has stopped, unless the CLI still waits for one', () => {
  const item = {
    kind: 'tool' as const,
    tool: { kind: 'command' as const, name: 'Bash', title: 'make' }
  }
  expect(callFrom({ key: 'a', item })?.state).toBe('stopped')
  expect(callFrom({ key: 'a', item: { ...item, open: true } })?.state).toBe('running')
  expect(callFrom({ key: 'a', item: { kind: 'text', text: 'no' } })).toBeUndefined()
})

test('the facts leave out what is not known', () => {
  expect(factsOf(call('command', { name: 'Bash' }))).toEqual(['Bash'])
  expect(
    factsOf(
      call('command', {
        name: 'Bash',
        state: 'failed',
        at: new Date(2026, 0, 1, 14, 2, 41).getTime(),
        endedAt: new Date(2026, 0, 1, 14, 2, 45).getTime(),
        result: { output: '', failed: true, exitCode: 2 }
      })
    )
  ).toEqual(['Bash', 'exit 2', '4.0s', '14:02:41'])
})

test('colors only lines that are clear', () => {
  expect(
    [
      ' ✓ a (2 tests)',
      'FAIL a.test.ts',
      'Tests  1 failed | 3 passed',
      'a.ts(1,2): error TS2304: x'
    ].map(lookOf)
  ).toEqual(['good', 'bad', 'bad', 'bad'])
  expect(['0 failed', 'the needle', '- one', 'on error resume'].map(lookOf)).toEqual([
    undefined,
    undefined,
    undefined,
    undefined
  ])
})

test('reads lines and places in an output', () => {
  expect(linesOf('\u001b[31mred\u001b[0m\r\n\n')).toEqual(['red', ''])
  expect(placeIn('src/a.ts:12:  if (x)')).toEqual({ place: 'src/a.ts:12', text: '  if (x)' })
  expect(placeIn('at 14:02:41')).toBeUndefined()
})

test('copies what is useful elsewhere, or all as it was', () => {
  const command = call('command', { name: 'Bash', title: 'make' })
  const detail = { input: '{"command":"make"}', result: { output: 'ok' } }
  expect(copyOf(command, detail, false)).toBe('$ make\nok')
  expect(JSON.parse(copyOf(command, detail, true))).toEqual({
    name: 'Bash',
    input: { command: 'make' },
    result: 'ok'
  })
})

describe('the calls that show in a closed group', () => {
  const quick = call('read', { at: 0, endedAt: 10 })

  test('keep the last one until something follows', () => {
    expect(latestOf([quick], true)).toEqual([quick])
    expect(latestOf([quick], false)).toEqual([])
    const next = call('read', { state: 'running', at: 20 })
    expect(latestOf([quick, next], true)).toEqual([next])
  })

  test('keep those that ran at the same time together', () => {
    const slow = call('command', { state: 'running', at: 20 })
    const beside = call('read', { at: 21, endedAt: 30 })
    expect(latestOf([quick, slow, beside], true)).toEqual([slow, beside])
    const ended = { ...slow, state: 'done' as const, endedAt: 40 }
    expect(latestOf([quick, ended, beside], true)).toEqual([ended, beside])
    const next = call('read', { state: 'running', at: 50 })
    expect(latestOf([quick, ended, beside, next], true)).toEqual([next])
  })

  test('keep those that were cut off together', () => {
    const cut = [1, 2, 3].map((at) => call('command', { state: 'stopped', at }))
    expect(latestOf(cut, true)).toEqual(cut)
    expect(latestOf(cut, false)).toEqual([])
  })

  test('always have what runs', () => {
    const running = call('command', { state: 'running', at: 0 })
    expect(latestOf([running, call('read', { at: 1, endedAt: 2 })], false)).toEqual([running])
  })
})
