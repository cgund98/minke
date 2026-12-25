import type { Schemas } from '../api/events'
import { fileOfCode } from './file-links'
import { many } from './status'

export type CallKind = Schemas['ChatTool']['kind']

/** One thing that Claude, or a subagent, did with a tool. Its output may be cut. */
export interface Call {
  key: string
  /** The key of the subagent's call, for a call that a subagent made. */
  inside?: string
  kind: CallKind
  /** The CLI's name for the tool. */
  name: string
  /** The command, path, or pattern. */
  title: string
  description: string
  /** Of a file: from the top of the worktree, or in full if it is elsewhere. */
  path?: string
  /** The name of a file that the person has attached, if Claude read one. It has no path here. */
  attachment?: string
  /** `stopped` has no result, and never will. */
  state: 'running' | 'stopped' | 'done' | 'failed' | 'denied'
  /** When it began and ended. */
  at?: number
  endedAt?: number
  /** How a person approved it. */
  decision?: Schemas['ChatItem']['decision']
  result?: Schemas['ChatResult']
}

/** Calls with no text between them. */
export interface CallGroup {
  /** Of the first call. */
  key: string
  calls: Call[]
}

/** All that was sent, as JSON, and all that came back. */
export interface CallDetail {
  input: string
  result?: Schemas['ChatResult']
}

/** Where Minke keeps what was attached. */
const ATTACHMENT = /\/sessions\/[^/]+\/attachments\/[0-9a-f-]{36}\/([^/]+)$/

/** A call from a row of the chat, or nothing if the row is something else. */
export function callFrom(
  { key, item }: Pick<Schemas['ChatRow'], 'key' | 'item'>,
  folder = ''
): Call | undefined {
  if (item?.kind !== 'tool' || !item.tool) return undefined
  const { kind, name, title = '', description = '' } = item.tool
  const { result, decision } = item
  const attachment = kind === 'read' ? ATTACHMENT.exec(title)?.[1] : undefined
  const isFile = ['read', 'edit'].includes(kind) && title && !attachment
  const time = (text?: string) => (text ? Date.parse(text) : undefined)
  return {
    key,
    kind,
    name,
    title,
    description,
    path: isFile ? withoutFolder(title, folder) : undefined,
    attachment,
    state: result
      ? decision === 'deny'
        ? 'denied'
        : result.failed
          ? 'failed'
          : 'done'
      : item.open
        ? 'running'
        : 'stopped',
    at: time(item.at),
    endedAt: time(item.endedAt),
    decision,
    result
  }
}

const withoutFolder = (path: string, folder: string) =>
  folder && path.startsWith(`${folder}/`) ? path.slice(folder.length + 1) : path

/** What was done, and what is being done. */
const VERBS: Record<CallKind, [done: string, doing: string]> = {
  command: ['Ran', 'Running'],
  edit: ['Edited', 'Editing'],
  read: ['Read', 'Reading'],
  search: ['Searched', 'Searching'],
  web: ['Looked up', 'Looking up'],
  agent: ['Subagent', 'Subagent'],
  question: ['Asked', 'Asking'],
  other: ['Used', 'Using']
}

export function verbOf({ kind, state, result }: Call): string {
  if (result?.created) return 'Created'
  return VERBS[kind][state === 'running' ? 1 : 0]
}

/** A command of several lines says little in its first one. */
export const isScript = ({ kind, title }: Call): boolean =>
  kind === 'command' && title.includes('\n')

/**
 * The seconds a call took. Not known if a person was asked first, who may have taken hours, or of a
 * subagent in the background, whose call ends when it starts.
 */
export function secondsOf({ at, endedAt, decision, result }: Call): number | undefined {
  return at === undefined || endedAt === undefined || decision || result?.background
    ? undefined
    : Math.max(0, (endedAt - at) / 1000)
}

/** "4.1s", "38s", or "6m 12s". */
export function lasted(seconds: number): string {
  if (seconds < 9.95) return `${seconds.toFixed(1)}s`
  const whole = Math.round(seconds)
  return whole < 60 ? `${whole}s` : `${Math.floor(whole / 60)}m ${whole % 60}s`
}

/** How long a group took, from the first call to the last result. */
export function spentOn(calls: Call[]): string {
  const ends = calls.map((call) => (secondsOf(call) === undefined ? undefined : call.endedAt!))
  const start = calls[0]?.at
  if (start === undefined || ends.includes(undefined)) return ''
  return lasted((Math.max(...(ends as number[])) - start) / 1000)
}

const times = (count: number) => (count === 1 ? 'once' : `${count} times`)
const agents = (count: number) => (count === 1 ? 'a subagent' : `${count} subagents`)

/** In the order that they are said in. */
const PARTS: [CallKind | 'attachment', done: string, doing: string, (count: number) => string][] = [
  ['edit', 'edited', 'editing', (count) => many(count, 'file')],
  ['attachment', 'read', 'reading', (count) => many(count, 'attachment')],
  ['read', 'read', 'reading', (count) => many(count, 'file')],
  ['search', 'searched', 'searching', times],
  ['web', 'searched the web', 'searching the web', times],
  ['agent', 'asked', 'asking', agents],
  ['question', 'asked', 'asking', (count) => many(count, 'question')],
  ['command', 'ran', 'running', (count) => many(count, 'command')],
  ['other', 'used', 'using', (count) => many(count, 'other tool')]
]

/** "Edited 4 files, ran 2 commands". What still runs has a line of its own, unless it is all. */
export function summaryOf(calls: Call[]): string {
  const ended = calls.filter(({ state }) => state !== 'running')
  const counted = ended.length ? ended : calls
  const parts = PARTS.flatMap(([kind, done, doing, count]) => {
    const some = counted.filter((call) => (call.attachment ? 'attachment' : call.kind) === kind)
    if (!some.length) return []
    // A file that was read twice is one file.
    const number = new Set(
      some.map(({ key, path, attachment, title }) => path ?? (attachment ? title : key))
    ).size
    return `${ended.length ? done : doing} ${count(number)}`
  })
  const text = parts.join(', ')
  return text.charAt(0).toUpperCase() + text.slice(1)
}

/**
 * The calls that show in a closed group: what runs and, as long as nothing follows the group, what
 * ran last. A quick call would otherwise come and go, and move the chat twice. Calls that ran at the
 * same time go together, when the next one begins. Those that were cut off have no end.
 */
export function latestOf(calls: Call[], isLast: boolean): Call[] {
  const last = calls.at(-1)
  return calls.filter((call) => {
    if (call.state === 'running') return true
    if (!isLast || !last) return false
    if (call === last || call.state === 'stopped') return true
    return call.endedAt !== undefined && last.at !== undefined && call.endedAt > last.at
  })
}

/** Whether a command that failed has worked since. Then nobody has to look at it. */
export function isSettled(call: Call, calls: Call[]): boolean {
  const later = calls.slice(calls.indexOf(call) + 1)
  return (
    call.kind === 'command' &&
    later.some(
      ({ kind, title, state }) => kind === 'command' && title === call.title && state === 'done'
    )
  )
}

/** The failures of a group in words. `open`: one of them still stands. */
export function troubleOf(calls: Call[]): { text: string; open: boolean } | undefined {
  const failed = calls.filter(({ state }) => state === 'failed')
  if (!failed.length) return undefined
  const open = failed.some((call) => !isSettled(call, calls))
  return {
    text: failed.length === 1 && !open ? '1 failed, then passed' : `${failed.length} failed`,
    open
  }
}

/** "14:02:41", in the time zone of this computer. */
export const clock = (at: number): string => new Date(at).toLocaleTimeString('en-GB')

/** How it went and when, for the top of its detail. */
export function factsOf(call: Call): string[] {
  const { name, state, result, at, decision } = call
  const seconds = secondsOf(call)
  return [
    name,
    state === 'running' || state === 'stopped' ? state : '',
    result?.background ? 'in the background' : '',
    result?.exitCode === undefined
      ? state === 'failed'
        ? 'failed'
        : ''
      : `exit ${result.exitCode}`,
    seconds === undefined ? '' : lasted(seconds),
    at === undefined ? '' : clock(at),
    decision
      ? {
          allow_once: 'You allowed this once',
          allow_session: 'You allowed this for the session',
          deny: 'You denied this'
        }[decision]
      : ''
  ].filter(Boolean)
}

/** How a line of a command's output looks. Only what test runners and compilers agree on. */
export function lookOf(line: string): 'good' | 'bad' | undefined {
  if (/^\s*[✓✔]/.test(line)) return 'good'
  if (/^\s*(?:[×✗✘]|FAIL\b|--- FAIL|\w*Error:)|\berror TS\d|\b[1-9]\d* failed\b/.test(line))
    return 'bad'
  return undefined
}

// eslint-disable-next-line no-control-regex -- that is what they are
const TERMINAL_CODES = /\u001b\[[\d;?]*[A-Za-z]/g

/** The lines of an output, without the colors that it had in a terminal. */
export const linesOf = (text: string): string[] =>
  text.replace(TERMINAL_CODES, '').replace(/\n$/, '').split(/\r?\n/)

/** What Copy takes: what a person would want elsewhere, or with `raw`, exactly what was exchanged. */
export function copyOf(call: Call, { input, result }: CallDetail, raw: boolean): string {
  const output = result?.output ?? ''
  if (raw) return JSON.stringify({ name: call.name, input: parsed(input), result: output }, null, 2)
  if (result?.patch) return result.patch.flatMap(({ lines }) => lines).join('\n')
  if (result?.excerpt) return result.excerpt.text
  return call.kind === 'command' ? `$ ${call.title}\n${output}` : output
}

/** What was sent. A text that is not JSON stays as it is. */
export function parsed(input: string): unknown {
  try {
    return JSON.parse(input)
  } catch {
    return input
  }
}

/** The fields of what was sent, in words. */
export function fieldsOf(input: string): [name: string, value: string][] {
  const value = parsed(input)
  if (typeof value !== 'object' || value === null) return []
  return Object.entries(value).map(([name, each]) => [
    name,
    typeof each === 'string' ? each : JSON.stringify(each)
  ])
}

/** The place that a line of search results starts with, such as "src/a.ts:12". */
export function placeIn(line: string): { place: string; text: string } | undefined {
  const [, place = '', text = ''] = /^([^\s:][^:]*:\d+)[:-](.*)$/.exec(line) ?? []
  return place && fileOfCode(place) ? { place, text } : undefined
}
