import type { IconName } from '../../components/ui/Icon.svelte'
import { isFile, pathOf, type ToolId, type WindowId } from '../../state/sidebar.svelte'
import type { Changes } from '../../state/types'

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

export const MISSING =
  'This file is not in the worktree. It may have been moved or deleted, or not written yet.'

export const base = (path: string): string => path.split('/').pop()!
export const folder = (path: string): string => path.split('/').slice(0, -1).join('/')
export const titleOf = (id: WindowId): string => (isFile(id) ? base(pathOf(id)) : TOOLS[id].title)
export const iconOf = (id: WindowId): IconName => (isFile(id) ? 'file' : TOOLS[id].icon)
