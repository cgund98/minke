import type { IconName } from '../../components/ui/Icon.svelte'
import type { Schemas } from '../../api/events'
import {
  attachmentOf,
  isAttachment,
  isFile,
  isSkill,
  isTerminal,
  pathOf,
  skillOf,
  terminalOf,
  type ToolId,
  type WindowId
} from '../../state/sidebar.svelte'
import type { Changes, FileText } from '../../state/types'

interface Tool {
  title: string
  icon: IconName
}

/** A window that a session has, and what it holds now, in a few words or as counts. */
export interface Offer {
  id: ToolId
  about: string | Changes
}

const TOOLS: Record<ToolId, Tool> = {
  changes: { title: 'Changes', icon: 'changes' },
  files: { title: 'Files', icon: 'folder' },
  branch: { title: 'Branch', icon: 'branch' },
  activity: { title: 'Activity', icon: 'activity' },
  terminal: { title: 'Terminal', icon: 'terminal' },
  review: { title: 'Code review', icon: 'pr' },
  environment: { title: 'Environment', icon: 'sandbox' }
}

const missingIn = (place: string) =>
  `This file is not in the ${place}. It may have been moved or deleted, or not written yet.`
export const MISSING = missingIn('worktree')

export const base = (path: string): string => path.split('/').pop()!
export const folder = (path: string): string => path.split('/').slice(0, -1).join('/')
export function titleOf(id: WindowId | ToolId): string {
  if (id === 'terminal') return TOOLS.terminal.title
  if (isTerminal(id)) return `${TOOLS.terminal.title} ${terminalOf(id).number}`
  if (isAttachment(id)) return attachmentOf(id).name
  if (isSkill(id)) return skillOf(id)
  return isFile(id) ? base(pathOf(id)) : TOOLS[id].title
}
export function iconOf(id: WindowId | ToolId): IconName {
  if (id === 'terminal' || isTerminal(id)) return TOOLS.terminal.icon
  return isFile(id) || isSkill(id) || isAttachment(id) ? 'file' : TOOLS[id].icon
}

/** The lines of a text, or nothing when it is something else. */
export function textOf(content?: Schemas['FileContent']): FileText | undefined {
  if (content?.kind !== 'text') return undefined
  const lines = (content.text ?? '').split(/\r?\n/)
  if (lines.length > 1 && !lines.at(-1)) lines.pop() // It ends in a line break.
  return { lines, first: 1, edits: [], excerpt: false }
}

/** What to say in place of a file that has no text. */
export function insteadOf(content?: Schemas['FileContent'], place = 'worktree'): string {
  switch (content?.kind) {
    case 'missing':
      return missingIn(place)
    case 'binary':
      return 'Minke cannot show this kind of file.'
    case 'too_large':
      return 'This file is too large to show here.'
    case 'unreadable':
      return content.reason ?? ''
    default:
      return ''
  }
}
