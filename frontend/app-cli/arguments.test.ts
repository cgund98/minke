import { describe, expect, test } from 'vitest'
import { COMMANDS, help, numberOf, parse, UsageError } from './arguments'

const read = (...argv: string[]) => parse(argv, '/work')

test('reads arguments and options in any order', () => {
  expect(read('click', '--right', 'e5')).toEqual({
    command: 'click',
    arguments: ['e5'],
    options: { right: true }
  })
})

test('files count from the folder of the caller', () => {
  expect(read('run', 'flow.ts', '--record', '../out.webm')).toMatchObject({
    arguments: ['/work/flow.ts'],
    options: { record: '/out.webm' }
  })
  expect(read('record', 'start', '/tmp/a.webm').arguments).toEqual(['start', '/tmp/a.webm'])
  expect(read('screenshot').arguments).toEqual([])
})

test('text after -- can start with a dash', () => {
  expect(read('type', '--', '--help me').arguments).toEqual(['--help me'])
})

describe('refuses', () => {
  test.each([
    ['an unknown command', ['clik']],
    ['a name that every object has', ['constructor']],
    ['an unknown option', ['click', 'e5', '--fast']],
    ['an option without its value', ['wait', 'text', '--timeout']],
    ['too few arguments', ['fill', 'e5']],
    ['text without quotes', ['type', 'two', 'words']]
  ])('%s', (_, argv) => expect(() => read(...argv)).toThrow(UsageError))

  test.each(['0', '-1', 'soon', 'Infinity'])('the number %s', (count) => {
    const request = { command: 'events', arguments: [], options: { count } }
    expect(() => numberOf(request, 'count', 1)).toThrow(UsageError)
  })
})

test('the help names every command', () => {
  for (const { usage } of Object.values(COMMANDS)) expect(help()).toContain(usage)
  expect(read().command).toBe('help')
  expect(read('click', '--help').command).toBe('help')
})
