// What the UI knows about projects and sessions. Local for now: when the API has these areas,
// its generated types take over.

import type { Draft } from './draft.svelte'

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
  | { kind: 'committed' }
  | { kind: 'pushed' }
  | { kind: 'review'; pr: number; comments?: number }
  | { kind: 'merged'; pr: number }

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
  | { kind: 'note'; text: string }
  | { kind: 'file'; path: string; changes: string }
  | { kind: 'command'; text: string }

/** Text may hold `code` between backticks. */
export type AgentPart =
  | { kind: 'text'; text: string }
  | { kind: 'list'; items: string[] }
  | { kind: 'activity'; label: string; time: string; details: ActivityDetail[] }

export interface FeedbackItem {
  kind: 'comment' | 'check'
  from: string
  file: string
  line: number
  text: string
}

export type Message =
  | { kind: 'user'; text: string; files: Attachment[] }
  | { kind: 'feedback'; pr: number; items: FeedbackItem[] }
  | { kind: 'agent'; parts: AgentPart[] }
  /** Something the person did that is not a message, such as allowing a command. */
  | { kind: 'record'; text: string; code?: string }

export interface ModelChoice {
  model: string
  effort: string
}

export interface Session {
  /** `project/worktree`. Renaming a session changes neither. */
  id: string
  project: string
  worktree: string
  name: string
  sandbox: Sandbox
  state: SessionState
  archived: boolean
  /** When something last happened in it. Opening it does not count. */
  updatedAt: number
  messages: Message[]
  /** Thousands of tokens the conversation holds. */
  tokens: number
  draft: Draft
}
