// What dropping a dragged row on a commit does: onto it, or at one of its edges.
import type { Edit } from './branch-steps'
import type { Commit } from './types'

/** Which edge of a row the pointer is near, if any. Rows have the newest on top. */
export type Edge = 'newer' | 'older' | undefined

export interface Drop {
  label: string
  /** Where a line shows the place that a commit moves to. */
  edge?: Edge
  edit: Edit
}

const EDGE_PX = 9

export function edgeAt(y: number, { top, height }: { top: number; height: number }): Edge {
  if (y < top + EDGE_PX) return 'newer'
  return y > top + height - EDGE_PX ? 'older' : undefined
}

/** `commits` has the oldest first. Nothing when the row is dropped on itself. */
export function dropOf(
  commits: Commit[],
  lifted: 'files' | Commit,
  on: Commit,
  edge: Edge
): Drop | undefined {
  if (lifted === 'files')
    return { label: 'Fold into this commit', edit: { action: 'fold_into', commit: on.sha } }
  if (lifted === on) return undefined
  const place = ({ sha }: Commit) =>
    commits.length - 1 - commits.findIndex((commit) => commit.sha === sha)
  const from = place(lifted)
  const to = place(on)
  // Taking it out moves everything older one place up.
  const position = to + (edge === 'older' ? 1 : 0) - (from < to ? 1 : 0)
  // Beside itself, an edge would change nothing.
  if (edge && position !== from)
    return { label: 'Move here', edge, edit: { action: 'move', commit: lifted.sha, position } }
  return {
    label: 'Squash into this commit',
    edit: { action: 'squash_into', commit: lifted.sha, target: on.sha }
  }
}
