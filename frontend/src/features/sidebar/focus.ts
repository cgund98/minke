import { tick } from 'svelte'
import type { WindowId } from '../../state/sidebar.svelte'

export const tabId = (id: WindowId): string => `tab-${id}`

/** Focuses a window's tab, once it is on screen. */
export async function focusTab(id: WindowId | undefined): Promise<void> {
  await tick()
  if (id) document.getElementById(tabId(id))?.focus()
}

export const BRANCH_STEP = 'branch-step'

/** Focuses the button in Branch that does the next step, so that Enter goes on. */
export async function focusBranchStep(): Promise<void> {
  await tick()
  const step = document.getElementById(BRANCH_STEP)
  if (step) step.focus()
  else await focusTab('branch')
}

export const BRANCH_FIELD = 'branch-field'

/** Focuses what comes first in Branch: the message to write, or else the next step. */
export async function focusBranch(): Promise<void> {
  await tick()
  const field = document.getElementById(BRANCH_FIELD)
  if (field) field.focus()
  else await focusBranchStep()
}

export const BRANCH_REBASE = 'branch-rebase'

/** Focuses one thing in Branch, or else the next step. */
export async function focusIn(id: string): Promise<void> {
  await tick()
  const element = document.getElementById(id)
  if (element) element.focus()
  else await focusBranchStep()
}
