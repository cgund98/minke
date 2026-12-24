import { expect, test } from 'vitest'
import type { Schemas } from '../api/events'
import { callGroupsIn, messagesFrom } from './chat-messages'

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
        kind: 'calls',
        key: 'k2',
        calls: [
          { key: 'k2', path: 'a.ts', state: 'done' },
          { key: 'k3', title: 'make', path: undefined, state: 'failed' },
          { key: 'k4', path: 'a.ts', state: 'done', result: { added: 2, removed: 1 } }
        ]
      },
      { kind: 'markdown', text: 'Done' }
    ]
  })
  expect(messages[2]).toMatchObject({ note: 'Waiting for Claude' })
})

test('names the files of a message, and tells reading them from other reading', () => {
  const id = '0f8b6c1e-1111-4111-8111-111111111111'
  const sent = { id, name: 'a b.png', kind: 'image' as const, width: 4, height: 3, path: '/x' }
  const feedback = [{ kind: 'comment' as const, from: 'ada', text: 'No' }]
  const messages = messagesFrom(
    rows(
      { kind: 'user', message: { attachments: [sent] } },
      tool('read', `/data/sessions/s1/attachments/${id}/a b.png`),
      tool('read', '/work/attachments/b.ts'),
      { kind: 'user', message: { text: 'Fix', feedback, attachments: [sent] } }
    ),
    '/work'
  )
  const files = [{ id, name: 'a b.png', isImage: true, width: 4, height: 3 }]
  expect(messages[0]).toMatchObject({ kind: 'user', text: '', files })
  expect(messages[1]).toMatchObject({
    parts: [{ calls: [{ attachment: 'a b.png' }, { path: 'attachments/b.ts' }] }]
  })
  expect(messages[2]).toMatchObject({ kind: 'feedback', files })
})

test('calls after a text are another group', () => {
  const [message] = messagesFrom(
    rows(
      tool('read', 'a'),
      { kind: 'text', text: 'x' },
      tool('read', 'b', { result: undefined, open: true })
    )
  )
  expect(callGroupsIn([message!])).toMatchObject([
    { key: 'k0', calls: [{ state: 'done' }] },
    { key: 'k2', calls: [{ state: 'running' }] }
  ])
})

test('says what a person denied, and what went wrong', () => {
  const [denied, failed] = messagesFrom(
    rows(tool('command', 'rm', { decision: 'deny' }), {
      kind: 'error',
      problem: { kind: 'other', message: 'It broke.' }
    })
  )
  expect(denied).toMatchObject({ parts: [{ calls: [{ state: 'denied' }] }] })
  expect(failed).toMatchObject({ kind: 'record', text: 'It broke.' })
})

test('files are named from the top of the worktree', () => {
  const messages = messagesFrom(
    rows(tool('read', '/w/one/a.ts'), tool('read', '/w/one-two/a.ts')),
    '/w/one'
  )
  expect(callGroupsIn(messages)[0]!.calls.map(({ path }) => path)).toEqual([
    'a.ts',
    '/w/one-two/a.ts'
  ])
})
