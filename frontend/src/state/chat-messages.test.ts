import { expect, test } from 'vitest'
import type { Schemas } from '../api/events'
import { messagesFrom } from './chat-messages'

type Item = Schemas['ChatItem']

const rows = (...items: Item[]) =>
  items.map((item, order) => ({ key: `k${order}`, order, revision: 1, item }))
const tool = (
  kind: Schemas['ChatTool']['kind'],
  title: string,
  more: Partial<Item> = {}
): Item => ({
  kind: 'tool',
  tool: { kind, name: kind, title },
  result: { output: '' },
  ...more
})

test('what Claude says and does without a break is one message', () => {
  const messages = messagesFrom(
    rows(
      { kind: 'user', message: { text: 'Go' } },
      { kind: 'text', text: 'First' },
      tool('read', 'a.ts'),
      tool('command', 'make', { result: { output: 'no', failed: true } }),
      tool('edit', 'a.ts', { result: { output: '', added: 2, removed: 1 } }),
      { kind: 'text', text: 'Done' },
      { kind: 'user', message: { text: 'And now?' }, delivery: 'waiting' }
    )
  )

  expect(messages.map(({ key, kind }) => [key, kind])).toEqual([
    ['k0', 'user'],
    ['k1', 'agent'],
    ['k6', 'user']
  ])
  expect(messages[1]).toMatchObject({
    parts: [
      { kind: 'markdown', text: 'First' },
      {
        kind: 'activity',
        label: 'Read 1 file, ran 1 command, edited 1 file',
        time: '',
        details: [
          { kind: 'note', text: 'a.ts' },
          { kind: 'command', text: 'make', result: 'failed' },
          { kind: 'file', path: 'a.ts', changes: '+2 −1' }
        ]
      },
      { kind: 'markdown', text: 'Done' }
    ]
  })
  expect(messages[2]).toMatchObject({ note: 'Waiting for Claude' })
})

test('tools after a text are another activity', () => {
  const [message] = messagesFrom(
    rows(tool('read', 'a'), { kind: 'text', text: 'x' }, tool('read', 'b', { open: true }))
  )
  if (message?.kind !== 'agent') throw new Error('not from Claude')
  const activities = message.parts.filter((part) => part.kind === 'activity')
  expect(activities.map(({ label }) => label)).toEqual(['Read 1 file', 'Reading 1 file'])
})

test('says what a person denied, and what went wrong', () => {
  const [denied, failed] = messagesFrom(
    rows(tool('command', 'rm', { decision: 'deny' }), {
      kind: 'error',
      problem: { kind: 'other', message: 'It broke.' }
    })
  )
  expect(denied).toMatchObject({ parts: [{ details: [{ result: 'denied' }] }] })
  expect(failed).toMatchObject({ kind: 'record', text: 'It broke.' })
})
