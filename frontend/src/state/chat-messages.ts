import type { Schemas } from '../api/events'
import { callFrom, type CallGroup } from './calls'
import { recordOf } from './session-error'
import type { Attachment, Message } from './types'

type Row = Schemas['ChatRow']
type Item = Schemas['ChatItem']

export type KeyedMessage = Message & { key: string }

/**
 * What a chat shows. Everything that Claude says or does without a break is one message. `folder` is
 * the worktree's, which Claude names files with.
 */
export function messagesFrom(rows: Row[], folder = ''): KeyedMessage[] {
  const messages: KeyedMessage[] = []
  for (const { key, item } of rows) {
    if (!item) continue
    if (item.kind !== 'text' && item.kind !== 'tool') {
      messages.push({ key, ...messageOf(item) })
      continue
    }
    if (item.kind === 'text' && !item.text) continue
    let last = messages.at(-1)
    if (last?.kind !== 'agent') messages.push((last = { key, kind: 'agent', parts: [] }))
    if (item.kind === 'text') {
      last.parts.push({ kind: 'markdown', text: item.text! })
      continue
    }
    const call = callFrom({ key, item }, folder)
    if (!call) continue
    // Calls that follow each other are one group.
    const part = last.parts.at(-1)
    if (part?.kind === 'calls') part.calls.push(call)
    else last.parts.push({ kind: 'calls', key, calls: [call] })
  }
  return messages
}

/** The groups of calls in a conversation. */
export function callGroupsIn(messages: Message[]): CallGroup[] {
  return messages.flatMap((message) =>
    message.kind === 'agent' ? message.parts.filter((part) => part.kind === 'calls') : []
  )
}

function messageOf(item: Item): Message {
  switch (item.kind) {
    case 'user':
      if (item.message?.feedback?.length)
        return {
          kind: 'feedback',
          text: item.message.text ?? '',
          items: item.message.feedback,
          files: filesOf(item),
          note: noteOf(item)
        }
      return {
        kind: 'user',
        text: item.message?.text ?? '',
        files: filesOf(item),
        skill: item.message?.skill,
        note: noteOf(item)
      }
    case 'error':
      return { kind: 'record', text: recordOf(item.problem) }
    case 'interrupted':
      return { kind: 'record', text: 'Claude was interrupted.' }
    case 'continued':
      return { kind: 'record', text: 'You asked Claude to go on.' }
    default:
      return { kind: 'record', text: 'Claude summarized the conversation so far.' }
  }
}

const filesOf = ({ message }: Item): Attachment[] =>
  (message?.attachments ?? []).map(({ id, name, kind, width, height }) => ({
    id,
    name,
    isImage: kind === 'image',
    width,
    height
  }))

function noteOf({ delivery, failureReason }: Item): string | undefined {
  if (delivery === 'failed') return `Not sent: ${failureReason ?? 'the reason is unknown'}`
  if (delivery === 'held') return 'Will be sent when Claude continues'
  if (delivery === 'waiting') return 'Waiting for Claude'
  return undefined
}
