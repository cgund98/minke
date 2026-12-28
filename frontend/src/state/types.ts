// What the UI knows about projects and sessions. Where the API has an area, its generated types
// are the source. The rest is the shape of the sample data.

import type { Schemas } from '../api/events'
import type { Branch } from './branch.svelte'
import type { CallGroup } from './calls'
import type { Draft } from './draft.svelte'
import type { Environment } from './environment.svelte'
import type { Sidebar } from './sidebar.svelte'

export type Sandbox = 'Container' | 'VM'

export interface Changes {
  added: number
  removed: number
}

/** Where a session rests while nobody is working on it. */
export type RestingState =
  | { kind: 'idle' }
  | { kind: 'stopped' }
  | ({ kind: 'uncommitted'; files: number } & Changes)
  /** `replaces` counts the commits a push would remove from origin. */
  | { kind: 'committed'; commits?: number; replaces?: number }
  /** A commit hook stopped the commit. */
  | { kind: 'hook' }
  /** A push was refused, because someone else has pushed. */
  | { kind: 'moved'; by: string }
  | { kind: 'pushed' }
  /** `comments` and `failed` checks that Claude has not been sent. */
  | { kind: 'review'; reference: string; comments?: number; failed?: number }
  /** Nothing is left to do here. The rest happens on the host, such as GitHub. */
  | { kind: 'ready'; reference: string; host: string; approved: boolean }
  | { kind: 'merged'; reference: string }
  /** The sandbox did not come up, or ran out of memory. */
  | { kind: 'broken'; problem: 'setup' | 'memory' }

export type SessionState =
  | RestingState
  | { kind: 'setup'; since: number }
  /** `next` is where the session rests when Claude is done or is stopped. */
  | { kind: 'working'; since: number; activity: string; next: RestingState }
  | { kind: 'approval'; command: string; access: string; next: RestingState }

export interface Attachment {
  id: string
  name: string
  /** It can be shown, and not only named. */
  isImage: boolean
  /** Of an image, in pixels. */
  width?: number
  height?: number
  /** Set in the sample data only. Otherwise the API has it. */
  content?: Blob
}

/** Text may hold `code` between backticks. */
export type AgentPart =
  | { kind: 'text'; text: string }
  | { kind: 'markdown'; text: string }
  | { kind: 'list'; items: string[] }
  | ({ kind: 'calls' } & CallGroup)

export interface FeedbackItem {
  kind: 'comment' | 'check'
  from: string
  /** Missing for a remark about everything, and the line for one about older code. */
  file?: string
  line?: number
  text: string
  /** The end of what a failed check wrote. */
  output?: string
}

/** A run of lines in a diff, each starting with a space, '+' or '-'. */
export interface Hunk {
  /** The number of the first line before the change, and after it. */
  before: number
  after: number
  lines: string[]
}

/** Lines the session changed, with the lines they replaced. */
export interface Edit {
  from: number
  count: number
  was: string[]
}

/** The lines of a file. */
export interface FileText {
  lines: string[]
  /** The number of the first line. */
  first: number
  edits: Edit[]
  /** The sample data has only a part of it. */
  excerpt: boolean
}

/** A file or a folder in a tree. A folder has `entries`, once they are known. */
export interface TreeEntry {
  path: string
  name: string
  isFolder: boolean
  entries?: TreeEntry[]
  /** The folder has more than its entries. */
  truncated?: boolean
  /** Why its entries are not known. */
  problem?: string
}

/** How much changed in one file. */
export interface FileCount extends Changes {
  path: string
}

/** One file in a diff of the sample data. `lines` is an excerpt of it. */
export interface FileChange extends FileCount {
  /** The number of the first line. */
  from: number
  lines: string[]
}

export interface CommitMessage {
  subject: string
  body: string
}

export interface Commit extends CommitMessage {
  sha: string
  files: FileChange[]
  /** Set when someone else made it. */
  by?: string
  /** The branch has a newer version of it, such as after a rebase. Only for commits on origin. */
  older?: boolean
}

/** What Undo takes back. */
export interface Undoable {
  what: string
  /** The commit that has the button. Without one, the source branch has it. */
  commit?: string
}

/** A rebase, or a change of a commit, that waits at a conflict. */
export interface Paused {
  /** What was asked for, such as "rebase" or "move". */
  what: string
  /** The branch that it goes onto. Empty if only the branch's own commits change. */
  base: string
  /** The commit that conflicts. */
  commit: string
  /** Files that still have a conflict. Without any, it can go on. */
  files: string[]
  number: number
  total: number
}

export type GitProblem =
  /** A hook stopped the commit, or the push. */
  | { kind: 'hook'; output: string; push?: boolean }
  /** Someone else has pushed. `conflict` says why their commits could not be brought in. */
  | { kind: 'moved'; commits: Commit[]; conflict?: string }
  /** Git or origin refused. The person can go on as before. */
  /** `files` have conflict markers now, after a rebase that is done. */
  | { kind: 'failed'; message: string; output?: string; files?: string[] }

/** Feedback on a code review. */
export interface ReviewItem extends FeedbackItem {
  id: string
  when: string
  sent?: boolean
  /** Its author does not belong to the project. Anyone can comment on a public repository. */
  outside?: boolean
}

export interface ReviewChecks {
  running: number
  passed: number
  failed: number
  /** None has reported on the newest commit yet. */
  waiting?: boolean
  /** What the failed ones are called. */
  failing?: string[]
}

export interface CodeReview {
  /** As its host writes it, such as "#219". */
  reference: string
  /** What the host is called, such as "GitHub". */
  host: string
  title: string
  draft: boolean
  state: 'open' | 'approved' | 'merged' | 'closed'
  /** Whether somebody has to review it. */
  awaited: boolean
  checks: ReviewChecks
  /** What keeps the host from merging it, and a rebase solves. */
  needsRebase?: 'conflicts' | 'behind'
  items: ReviewItem[]
}

export type Message =
  /** `note` says why Claude does not have it yet. */
  | { kind: 'user'; text: string; files: Attachment[]; skill?: string; note?: string }
  /** Feedback on a code review, under the person's own words. */
  | {
      kind: 'feedback'
      text: string
      items: FeedbackItem[]
      files: Attachment[]
      note?: string
    }
  | { kind: 'agent'; parts: AgentPart[] }
  /** Something the person did that is not a message, such as allowing a command. */
  | { kind: 'record'; text: string; code?: string }

/** What fills the context of the model, in tokens. */
export type ContextUsage = Schemas['ContextUsage']

export interface Model {
  id: string
  name: string
  /** Empty when the model knows none. */
  efforts: string[]
  /** There is a newer one of its kind. */
  older?: boolean
}

export interface ModelChoice {
  /** The ID of a model. Empty leaves it to Claude Code, and so does an empty effort. */
  model: string
  effort: string
}

export interface Session {
  /** Renaming a session does not change it. */
  readonly id: string
  readonly project: string
  readonly name: string
  readonly archived: boolean
  /** When something last happened in it. Opening it does not count. */
  readonly updatedAt: number
  /** What is in its message box. */
  readonly draft: Draft
  /** How far its deletion is. Missing for every other session. */
  readonly deletion?: Schemas['Deletion']
}

/** A session with everything that the API does not have yet. Its ID is `project/worktree`. */
export interface SampleSession extends Session {
  name: string
  archived: boolean
  updatedAt: number
  worktree: string
  sandbox: Sandbox
  state: SessionState
  messages: Message[]
  /** Thousands of tokens the conversation holds. */
  tokens: number
  branch: Branch
  environment: Environment
  sidebar: Sidebar
}
