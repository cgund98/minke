// Stands in for answers that will come from the API: which names and folders can be used, and
// what search finds. Product rules do not belong in the UI, so this folder goes when the API has them.
import { statusOf } from '../state/status'
import type { Session } from '../state/types'

export const MODELS = ['Opus 5.6', 'Fable 5.2', 'Sonnet 5.6', 'Haiku 5.5']
export const EFFORTS = ['Low', 'Medium', 'High', 'Extra high', 'Max']

/** Thousands of tokens. */
export const CONTEXT_LIMIT = 1000
export const CONTEXT_FIXED: [string, number][] = [
  ['Tools', 17],
  ['System prompt', 4],
  ['Memory files', 3]
]

/** Why a worktree cannot have this name, or nothing. */
export function nameProblem(name: string): string {
  if (!name) return 'Enter a worktree name to start.'
  if (name.includes('/')) return 'Use a name without slashes.'
  if (/[~^:?*[\]\\@{}"'<>|]|\.\.|^[-.]|\.$|\.lock$/.test(name))
    return "Git can't use that name. Try letters, numbers and hyphens."
  return ''
}

/** The session that already uses a name in this project. */
export function sameName(
  sessions: Session[],
  project: string,
  name: string,
  self?: Session
): Session | undefined {
  const wanted = name.toLowerCase()
  return sessions.find(
    (session) =>
      session.id !== self?.id &&
      session.project === project &&
      [session.name, session.worktree].some((used) => used.toLowerCase() === wanted)
  )
}

const OTHER_BRANCHES: Record<string, string[]> = {
  'harbor-api': ['release/2.4', 'staging'],
  'tidepool-web': ['next']
}

/** The default branch, then the project's sessions, then its other branches. */
export function branches(sessions: Session[], project: string): string[] {
  const own = sessions.filter(
    (session) => session.project === project && !session.archived && session.state.kind !== 'merged'
  )
  return ['main', ...own.map((session) => session.worktree), ...(OTHER_BRANCHES[project] ?? [])]
}

export interface FolderCheck {
  /** Set when the folder cannot be a project. */
  problem?: string
  /** The repository to open instead. */
  root?: string
}

const FOLDERS: Record<string, FolderCheck> = {
  '~/Documents/notes': {
    problem:
      "notes isn't a Git repository. Each session gets its own worktree, and only a Git repository can have worktrees."
  },
  '~/Code/ledger-api/src': {
    problem: 'src is inside ledger-api. A project is a whole repository.',
    root: '~/Code/ledger-api'
  },
  '~/Code/worktrees/LED-9': {
    problem: 'LED-9 is a worktree of ledger-api. Open the main repository instead.',
    root: '~/Code/ledger-api'
  },
  '~/Code/new-idea': {
    problem:
      'new-idea has no commits yet. A session branches from a commit. Make a first commit, then open it again.'
  }
}

/** Only a repository with a commit can be a project. Here, any path like ~/Code/name counts as one. */
export function checkFolder(path: string): FolderCheck {
  if (!path) return { problem: 'Enter a folder path.' }
  if (FOLDERS[path]) return FOLDERS[path]
  if (/^~\/Code\/[^/\s]+$/.test(path)) return {}
  if (/^[~/]/.test(path)) return { problem: 'There is no folder at that path.' }
  return { problem: 'Enter a full path, starting with / or ~.' }
}

export const folderName = (path: string): string => path.split('/').pop() ?? path

/** What was said in a session, one line per message or paragraph. Tool activity is left out. */
export function said(session: Session): string[] {
  return session.messages.flatMap((message) => {
    if (message.kind === 'user') return message.text ? [message.text] : []
    if (message.kind === 'feedback') return message.items.map((item) => item.text)
    if (message.kind === 'record') return []
    return message.parts.flatMap((part) => {
      if (part.kind === 'text') return [part.text.replaceAll('`', '')]
      return part.kind === 'list' ? part.items.map((item) => item.replaceAll('`', '')) : []
    })
  })
}

export const terms = (text: string): string[] => text.toLowerCase().split(/\s+/).filter(Boolean)

/** Every word must match. Matching names come first, then the newest. */
export function searchSessions(sessions: Session[], text: string, project = ''): Session[] {
  const words = terms(text)
  const named = (session: Session) =>
    Number(words.every((word) => session.name.toLowerCase().includes(word)))
  return sessions
    .filter((session) => {
      if (project && session.project !== project) return false
      const status = statusOf(session.state, session.sandbox).text ?? ''
      const all = [session.name, session.project, status, ...said(session)].join(' ').toLowerCase()
      return words.every((word) => all.includes(word))
    })
    .sort((a, b) => named(b) - named(a) || b.updatedAt - a.updatedAt)
}
