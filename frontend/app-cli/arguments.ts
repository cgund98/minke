import { resolve } from 'node:path'
import { parseArgs, type ParseArgsOptionsConfig } from 'node:util'

/** A command as a person types it. */
interface Command {
  group: string
  usage: string
  does: string
  /** The fewest and the most arguments. None by default. */
  count?: [number, number]
  options?: ParseArgsOptionsConfig
  /** Which arguments and options are files or folders. */
  paths?: (number | string)[]
  /** Runs beside the others. The rest wait for each other, because they share one page. */
  alongside?: boolean
}

const flag = { type: 'boolean' } as const
const value = { type: 'string' } as const

export const COMMANDS: Record<string, Command> = {
  up: {
    group: 'The copy',
    usage: 'up [--headed] [--attach]',
    does: 'build and start a copy; --attach: use the one of "make up"',
    options: { headed: flag, attach: flag }
  },
  restart: {
    group: 'The copy',
    usage: 'restart',
    does: 'build the API again and restart it, with the same data'
  },
  status: { group: 'The copy', usage: 'status', does: 'where it is', alongside: true },
  log: {
    group: 'The copy',
    usage: 'log [--lines n]',
    does: "the end of the API's log",
    options: { lines: value },
    alongside: true
  },
  down: {
    group: 'The copy',
    usage: 'down',
    does: 'stop it and delete its data',
    alongside: true
  },
  open: {
    group: 'The page',
    usage: 'open [path]',
    does: 'go to a page such as "/#/settings", or say which is open',
    count: [0, 1]
  },
  snapshot: { group: 'The page', usage: 'snapshot', does: 'the page as text, with refs' },
  click: {
    group: 'The page',
    usage: 'click <ref> [--right] [--double]',
    does: 'click an element of the last snapshot',
    count: [1, 1],
    options: { right: flag, double: flag }
  },
  fill: {
    group: 'The page',
    usage: 'fill <ref> <text> [--submit]',
    does: 'replace the text of a field; --submit: then press Enter',
    count: [2, 2],
    options: { submit: flag }
  },
  type: {
    group: 'The page',
    usage: 'type <text>',
    does: 'type where the focus is',
    count: [1, 1]
  },
  press: {
    group: 'The page',
    usage: 'press <key>',
    does: 'press a key such as Escape or Meta+k',
    count: [1, 1]
  },
  hover: {
    group: 'The page',
    usage: 'hover <ref>',
    does: 'move the pointer to an element',
    count: [1, 1]
  },
  wait: {
    group: 'The page',
    usage: 'wait <text> [--gone] [--timeout s]',
    does: 'wait until the text is visible, or is not',
    count: [1, 1],
    options: { gone: flag, timeout: value }
  },
  screenshot: {
    group: 'The page',
    usage: 'screenshot [file] [--ref ref]',
    does: 'save a picture of the page or an element',
    count: [0, 1],
    options: { ref: value },
    paths: [0]
  },
  api: {
    group: 'The API',
    usage: 'api <method> <path> [json | @file | -]',
    does: 'call a route; "api [word]" lists them',
    count: [0, 3],
    alongside: true
  },
  events: {
    group: 'The API',
    usage: 'events [--type t] [--count n] [--timeout s]',
    does: 'print events as they happen, for 10 seconds by default',
    options: { type: value, count: value, timeout: value },
    alongside: true
  },
  repository: {
    group: 'The shell',
    usage: 'repository [name]',
    does: "make a Git repository in the copy's data",
    count: [0, 1]
  },
  'choose-folder': {
    group: 'The shell',
    usage: 'choose-folder <path>',
    does: 'answer the next folder picker, which is canceled otherwise',
    count: [1, 1],
    paths: [0]
  },
  'shell-calls': {
    group: 'The shell',
    usage: 'shell-calls',
    does: 'what the page asked to open in other apps'
  },
  'crash-api': { group: 'The shell', usage: 'crash-api', does: 'end the API as a crash does' },
  'request-quit': {
    group: 'The shell',
    usage: 'request-quit',
    does: 'close the window, as a person does'
  },
  run: {
    group: 'Recording',
    usage: 'run <script> [--record file]',
    does: 'run a TypeScript file that uses the page',
    count: [1, 1],
    options: { record: value },
    paths: [0, 'record']
  },
  record: {
    group: 'Recording',
    usage: 'record start [file] | record stop',
    does: 'record what happens in between',
    count: [1, 2],
    paths: [1]
  },
  chapter: {
    group: 'Recording',
    usage: 'chapter <title> [--text text]',
    does: 'show a title in the recording',
    count: [1, 1],
    options: { text: value }
  },
  frames: {
    group: 'Recording',
    usage: 'frames <video> [--count n]',
    does: 'save pictures from a recording',
    count: [1, 1],
    options: { count: value },
    paths: [0]
  }
}

export interface Request {
  command: string
  arguments: string[]
  options: Record<string, string | boolean>
}

/** The command was typed wrongly. */
export class UsageError extends Error {}

/** Reads the command line. Files count from the folder it was typed in. */
export function parse(argv: string[], folder: string): Request {
  const [name = 'help', ...rest] = argv
  if (name === 'help' || rest.includes('--help'))
    return { command: 'help', arguments: [], options: {} }
  const command = Object.hasOwn(COMMANDS, name) ? COMMANDS[name] : undefined
  if (!command) throw new UsageError(`There is no command "${name}". "app help" lists them.`)

  const { positionals, values } = parsed(command, rest)
  const [least, most] = command.count ?? [0, 0]
  if (positionals.length < least || positionals.length > most) {
    throw new UsageError(`Usage: app ${command.usage}\nPut quotes around text with spaces.`)
  }
  const options = { ...values } as Request['options']
  for (const path of command.paths ?? []) {
    const given = typeof path === 'number' ? positionals[path] : options[path]
    if (typeof given !== 'string') continue
    if (typeof path === 'number') positionals[path] = resolve(folder, given)
    else options[path] = resolve(folder, given)
  }
  return { command: name, arguments: positionals, options }
}

function parsed(command: Command, args: string[]) {
  try {
    return parseArgs({ args, options: command.options ?? {}, allowPositionals: true })
  } catch (error) {
    throw new UsageError(
      `${(error as Error).message}\nUsage: app ${command.usage}\nPut -- before text that starts with a dash.`
    )
  }
}

/** Reads an option that is a number above 0. */
export function numberOf(request: Request, option: string, otherwise: number): number {
  const given = request.options[option]
  if (given === undefined) return otherwise
  const number = Number(given)
  if (!(number > 0 && Number.isFinite(number))) {
    throw new UsageError(`--${option} has to be a number above 0, not "${given}".`)
  }
  return number
}

export function help(): string {
  const lines = [
    'Runs a copy of Minke for this worktree, with a fake agent, uses it, and records it.'
  ]
  let group = ''
  for (const command of Object.values(COMMANDS)) {
    if (command.group !== group) lines.push('', (group = command.group))
    lines.push(`  ${command.usage.padEnd(46)}${command.does}`)
  }
  lines.push(
    '',
    'Each command first prints the errors of the page and the API since the last one, to stderr.',
    'More: docs/reference/codebase/app-cli.md'
  )
  return lines.join('\n')
}
