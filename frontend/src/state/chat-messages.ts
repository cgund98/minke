import type { Schemas } from '../api/events'
import { recordOf } from './session-error'
import { many } from './status'
import type { ActivityDetail, AgentPart, Message } from './types'

type Row = Schemas['ChatRow']
type Item = Schemas['ChatItem']

export type KeyedMessage = Message & { key: string }

/** What a chat shows. Everything that Claude says or does without a break is one message. */
export function messagesFrom(rows: Row[]): KeyedMessage[] {
  const messages: KeyedMessage[] = []
  let tools: Item[] = []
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
    // Tools that follow each other are one activity.
    if (last.parts.at(-1)?.kind === 'activity') last.parts.pop()
    else tools = []
    tools.push(item)
    last.parts.push(activityOf(tools))
  }
  return messages
}

function messageOf(item: Item): Message {
  switch (item.kind) {
    case 'user':
      if (item.message?.feedback?.length)
        return {
          kind: 'feedback',
          text: item.message.text ?? '',
          items: item.message.feedback,
          note: noteOf(item)
        }
      return {
        kind: 'user',
        text: item.message?.text ?? '',
        files: (item.message?.files ?? []).map((path) => ({ id: path, name: path })),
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

function noteOf({ delivery, failureReason }: Item): string | undefined {
  if (delivery === 'failed') return `Not sent: ${failureReason ?? 'the reason is unknown'}`
  if (delivery === 'held') return 'Will be sent when Claude continues'
  if (delivery === 'waiting') return 'Waiting for Claude'
  return undefined
}

/** What was done, what is being done, and how to count it. */
const WORDS: Record<Schemas['ChatTool']['kind'], [string, string, string]> = {
  command: ['ran', 'running', 'command'],
  edit: ['edited', 'editing', 'file'],
  read: ['read', 'reading', 'file'],
  search: ['searched', 'searching', 'time'],
  web: ['searched the web', 'searching the web', 'time'],
  agent: ['used', 'using', 'agent'],
  question: ['asked', 'asking', 'question'],
  other: ['used', 'using', 'other tool']
}

function activityOf(tools: Item[]): AgentPart {
  // What is still going on comes last, as it does in the list.
  const counts = new Map<string, number>()
  for (const { tool, open } of tools.toSorted((a, b) => Number(!!a.open) - Number(!!b.open))) {
    const [done, doing, one] = WORDS[tool?.kind ?? 'other']
    const key = `${open ? doing : done}|${one}`
    counts.set(key, (counts.get(key) ?? 0) + 1)
  }
  const label = [...counts]
    .map(([key, count]) => {
      const [verb, one = ''] = key.split('|')
      return `${verb} ${many(count, one)}`
    })
    .join(', ')
  return {
    kind: 'activity',
    label: label.charAt(0).toUpperCase() + label.slice(1),
    time: '',
    details: tools.map(detailOf)
  }
}

function detailOf({ tool, result, decision, open }: Item): ActivityDetail {
  const text = tool?.title || tool?.description || tool?.name || ''
  const edited = tool?.kind === 'edit' && result && !result.failed
  if (edited) {
    const changes = `+${result.added ?? 0} −${result.removed ?? 0}`
    return { kind: 'file', path: text, changes }
  }
  const outcome =
    decision === 'deny' ? 'denied' : result?.failed ? 'failed' : open ? 'running' : undefined
  return { kind: tool?.kind === 'command' ? 'command' : 'note', text, result: outcome }
}
