// The words for what goes wrong. Which of them a chat shows, and what its button does.
// The design is in docs/reference/codebase/design-language.md, under Errors.
import type { Schemas } from '../api/events'

type Kind = Schemas['ChatProblem']['kind']
type Head = Schemas['ChatHead']

/** An error in a chat. */
export interface SessionError {
  title: string
  text?: string
  /** The original output, for "Details". */
  output?: string
  /** Claude tries again by itself, so nothing is asked of the person. */
  retry?: { at: number; attempt: number; maxAttempts: number }
  /** The one button. */
  button?: { label: string; does: 'continue' | 'release' | 'restore' }
  /** The person can solve it in Settings. */
  inSettings?: boolean
  /** It is about the messages that wait, and so comes after them. */
  afterWaiting?: boolean
}

interface Words {
  title: string
  text?: string
  button?: string
  inSettings?: boolean
  /** For the navbar. */
  short: string
  /** The gray line that stays in the chat. */
  record?: string
}

const WORDS: Record<Kind, Words> = {
  busy: {
    title: 'Claude’s servers are busy',
    text: 'Claude Code gave up trying. Nothing is lost.',
    short: 'Stopped, servers busy',
    record: 'Claude’s servers were busy.'
  },
  usage_limit: {
    title: 'Usage limit reached',
    button: 'Continue',
    short: 'Usage limit reached',
    record: 'Usage limit reached.'
  },
  signed_out: {
    title: 'Claude Code is signed out',
    text: 'Run claude in a terminal and sign in with /login. For containers and VMs, put a new token from claude setup-token in your token file.',
    short: 'Sign in again',
    record: 'Claude Code was signed out.'
  },
  offline: {
    title: 'No internet connection',
    text: 'Claude Code cannot reach Claude’s servers.',
    short: 'No connection',
    record: 'There was no internet connection.'
  },
  conversation_too_long: {
    title: 'This conversation is too long',
    text: 'Start a new session to go on.',
    short: 'Conversation too long',
    record: 'The conversation was too long.'
  },
  crashed: {
    title: 'Claude Code stopped unexpectedly',
    text: 'The conversation so far is kept.',
    button: 'Restart',
    short: 'Claude Code stopped'
  },
  not_installed: {
    title: 'Claude Code was not found',
    text: 'Install it. If it is installed, say where it is in Settings.',
    inSettings: true,
    short: 'Claude Code was not found'
  },
  setup: {
    title: 'Claude Code could not start',
    text: 'Your message is kept.',
    short: 'Claude Code could not start'
  },
  history_unreadable: {
    title: 'The conversation cannot be read',
    short: 'Conversation cannot be read'
  },
  other: { title: 'The last turn failed', short: 'The last turn failed' }
}

/** What an error says whose cause is no longer known, such as after a restart. */
const HOLDS: Partial<Record<NonNullable<Head['hold']>, Words>> = {
  turn_failed: { ...WORDS.other, text: 'The conversation so far is kept.' },
  start_failed: WORDS.setup,
  setup_failed: {
    title: 'The sandbox could not start',
    text: 'Your message is kept.',
    short: 'The sandbox could not start'
  },
  open_elsewhere: {
    title: 'This conversation is open in another program',
    text: 'Close it there first, or the two will mix.',
    button: 'Continue here',
    short: 'Open in another program'
  }
}

/** The words for a problem, or for why messages are held if that says more. */
function wordsFor(kind: Kind | undefined, hold: Head['hold']): Words | undefined {
  const held = hold && HOLDS[hold]
  if (hold === 'setup_failed' || hold === 'open_elsewhere') return held
  return kind ? WORDS[kind] : held
}

/** What the API says beyond our own words, when it is worth reading. */
function outputOf({ kind, message, output }: Schemas['ChatProblem']): string | undefined {
  if (output) return output
  return kind === 'crashed' || kind === 'other' || kind === 'history_unreadable'
    ? undefined
    : message
}

/** The error that a chat shows, or nothing. `waiting` are the messages that Claude does not have. */
export function errorOf(
  head: Head | undefined,
  waiting: Schemas['ChatItem'][] = []
): SessionError | undefined {
  if (!head || head.requests?.length) return undefined
  if (head.retry) {
    const { kind, at, attempt, maxAttempts } = head.retry
    const known = kind === 'busy' || kind === 'offline' ? WORDS[kind].title : undefined
    return {
      title: known ?? 'Claude did not answer',
      retry: { at: Date.parse(at), attempt, maxAttempts }
    }
  }
  if (head.status === 'working' || head.status === 'setting_up') return undefined

  const { problem, hold } = head
  const does = head.canContinue ? 'continue' : waiting.length ? 'release' : undefined
  const words = wordsFor(problem?.kind, hold)
  if (words) {
    const plain = problem?.kind === 'other' || problem?.kind === 'history_unreadable'
    return {
      title: words.title,
      text: plain ? problem.message : words.text,
      output: problem && outputOf(problem),
      button: does && { label: words.button ?? 'Try again', does },
      inSettings: words.inSettings,
      afterWaiting: !head.canContinue
    }
  }
  const failed = waiting.find(({ delivery }) => delivery === 'failed')
  return (
    failed && {
      title: 'Your message was not delivered',
      text: failed.failureReason,
      button: { label: 'Send again', does: 'release' },
      afterWaiting: true
    }
  )
}

type Condition = Schemas['WorktreeStatus']['condition']

/** What the navbar says about a worktree that cannot be used. */
const WORKTREES: Partial<Record<Condition, string>> = {
  missing: 'Worktree deleted',
  disconnected: 'Worktree needs repair',
  unrecognized: 'Worktree replaced',
  project_missing: 'Repository not found',
  create_failed: 'Setup failed'
}

export const shortWorktreeError = (worktree?: Schemas['WorktreeStatus']): string | undefined =>
  worktree && WORKTREES[worktree.condition]

/** Why the worktree of a session cannot be used, or nothing. Until that is solved, nothing goes on. */
export function worktreeError({
  folder,
  branch,
  location,
  worktree
}: Schemas['Session']): SessionError | undefined {
  const again = (label: string) => ({ label, does: 'restore' as const })
  // The path inside the project is enough, and the same one that Git shows.
  const inside = folder.indexOf('/.minke/')
  const place = `\`${inside < 0 ? folder : folder.slice(inside + 1)}\``
  // What came of the last try. Its first line says why, and the rest is Git's own output.
  const [reason, ...output] = (worktree?.failure ?? '').split('\n')
  switch (worktree?.condition) {
    case 'missing':
      if (worktree.nothingLeft)
        return {
          title: 'The worktree and its branch were deleted',
          text: 'This session cannot go on. You can still read it.'
        }
      return {
        title: 'The worktree was deleted',
        text:
          reason ||
          `${place} is gone. Your commits are safe on the branch ${branch}. Changes that were not committed are lost, unless the folder is in the Trash: then put it back first.`,
        output: output.join('\n') || undefined,
        button: again(reason ? 'Try again' : 'Restore worktree')
      }
    case 'disconnected':
      return {
        title: 'The worktree lost its connection to Git',
        text: reason || 'All files are still there.',
        button: again('Restore worktree')
      }
    case 'unrecognized':
      return {
        title: 'Another folder is in the worktree’s place',
        text: `Move ${place} away, then check again. Minke does not touch it.`,
        button: again('Check again')
      }
    case 'project_missing':
      if (location === 'project')
        return {
          title: 'The project folder was not found',
          text: `It is not at \`${folder}\`. Put it back, or connect its disk. Minke notices by itself.`
        }
      return {
        title: 'The repository was not found',
        text: `It is not at \`${inside < 0 ? folder : folder.slice(0, inside)}\`. Put it back, or connect its disk.`,
        button: again('Check again')
      }
    case 'create_failed':
      return {
        title: 'The worktree could not be created',
        text: reason,
        output: output.join('\n') || undefined,
        button: again('Try again')
      }
  }
  return undefined
}

/** The gray line for an error in the past. */
export const recordOf = (problem?: Schemas['ChatProblem']): string =>
  (problem && WORDS[problem.kind].record) || problem?.message || 'Something failed.'

const DAY = 24 * 60 * 60_000

/** "16:10", or with the date when that is not today or tonight. */
export function clock(at: number, now = Date.now()): string {
  const time = { hour: 'numeric', minute: '2-digit' } as const
  return new Date(at).toLocaleString(
    undefined,
    at - now < DAY ? time : { month: 'short', day: 'numeric', ...time }
  )
}

/** An error of the whole app, for its popup. */
export function issueWords({ problem }: Schemas['AppIssue'], stopped: number) {
  const { title, text } = WORDS[problem.kind]
  if (problem.kind !== 'usage_limit') return { title, text }
  const sessions = `${stopped} session${stopped === 1 ? '' : 's'}`
  const reset = problem.resetsAt && `resets at ${clock(Date.parse(problem.resetsAt))}`
  return {
    title,
    text: stopped
      ? `It stopped ${sessions}${reset ? `, and ${reset}` : ''}.`
      : reset
        ? `It ${reset}.`
        : 'Messages wait until it is over.'
  }
}

/** The gray line in a chat while the popup says the rest: "Stopped, usage limit reached." */
export const stoppedBy = ({ problem }: Schemas['AppIssue']): string =>
  `Stopped, ${WORDS[problem.kind].title.replace(/^(Usage|No) /, (word) => word.toLowerCase())}.`

/** Why a session has stopped, in the navbar, or nothing if nothing is wrong. */
export function shortError(
  { status, problem: own, hold, waitingMessages }: Schemas['SessionSummary'],
  issue?: Schemas['AppIssue']
): string | undefined {
  if (status === 'working' || status === 'setting_up') return undefined
  const problem = own ?? (waitingMessages ? issue?.problem.kind : undefined)
  const resetsAt = issue?.problem.kind === problem && issue?.problem.resetsAt
  if (problem === 'usage_limit' && resetsAt)
    return `Usage limit until ${clock(Date.parse(resetsAt))}`
  return wordsFor(problem, hold)?.short
}
