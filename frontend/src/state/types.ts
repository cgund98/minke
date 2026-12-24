// What the UI knows about projects and sessions. Where the API has an area, its generated types
// are the source. The rest is the shape of the sample data.

import type { Branch } from './branch.svelte'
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
  | { kind: 'review'; pr: number; comments?: number; failed?: number }
  | { kind: 'approved'; pr: number }
  | { kind: 'merged'; pr: number }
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
  /** A data: URL, for a picture. */
  image?: string
}

export type ActivityDetail =
  /** `result` is a word on how it went. */
  | { kind: 'note' | 'command'; text: string; result?: string }
  | { kind: 'file'; path: string; changes: string }

/** Text may hold `code` between backticks. */
export type AgentPart =
  | { kind: 'text'; text: string }
  | { kind: 'markdown'; text: string }
  | { kind: 'list'; items: string[] }
  | { kind: 'activity'; label: string; time: string; details: ActivityDetail[] }

export interface FeedbackItem {
  kind: 'comment' | 'check'
  from: string
  file: string
  line: number
  text: string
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
}

export type GitProblem =
  /** A hook stopped the commit, or the push. */
  | { kind: 'hook'; output: string; push?: boolean }
  /** Someone else has pushed. `conflict` says why their commits could not be brought in. */
  | { kind: 'moved'; commits: Commit[]; conflict?: string }
  /** Git or origin refused. The person can go on as before. */
  | { kind: 'failed'; message: string; output?: string }

/** Feedback on a pull request. */
export interface PullItem extends FeedbackItem {
  id: number
  when: string
  sent?: boolean
}

export interface PullRequest {
  number: number
  title: string
  draft: boolean
  state: 'open' | 'approved' | 'merged'
  checks: 'running' | 'failed' | 'passed'
  items: PullItem[]
}

export type Message =
  /** `note` says why Claude does not have it yet. */
  | { kind: 'user'; text: string; files: Attachment[]; note?: string }
  | { kind: 'feedback'; pr: number; items: FeedbackItem[] }
  | { kind: 'agent'; parts: AgentPart[] }
  /** Something the person did that is not a message, such as allowing a command. */
  | { kind: 'record'; text: string; code?: string }

export interface Model {
  id: string
  name: string
  efforts: string[]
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
