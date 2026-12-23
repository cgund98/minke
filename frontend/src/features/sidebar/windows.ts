import type { IconName } from '../../components/ui/Icon.svelte'
import { isFile, pathOf, type ToolId, type WindowId } from '../../state/sidebar.svelte'
import { feedback, many } from '../../state/status'
import type { SampleSession } from '../../state/types'

interface Tool {
  id: ToolId
  title: string
  icon: IconName
  /** What it holds now, in a few words. */
  about: (session: SampleSession) => string
}

export const TOOLS: Tool[] = [
  {
    id: 'changes',
    title: 'Changes',
    icon: 'changes',
    about: ({ branch }) => (branch.all.length ? many(branch.all.length, 'file') : 'none yet')
  },
  { id: 'files', title: 'Files', icon: 'folder', about: () => '' },
  {
    id: 'branch',
    title: 'Branch',
    icon: 'branch',
    about: ({ branch }) => (branch.commits.length ? many(branch.commits.length, 'commit') : '')
  },
  {
    id: 'terminal',
    title: 'Terminal',
    icon: 'terminal',
    about: ({ environment }) => `in the ${environment.place}`
  },
  {
    id: 'pr',
    title: 'Pull request',
    icon: 'pr',
    about: ({ branch: { pr, rest } }) =>
      !pr ? 'none yet' : (rest.kind === 'review' && feedback(rest)) || pr.state
  },
  {
    id: 'environment',
    title: 'Environment',
    icon: 'sandbox',
    about: ({ environment: { condition, doing } }) =>
      ({
        setup: 'setting up',
        running: 'running',
        starting: doing.toLowerCase(),
        stopped: 'stopped',
        failed: 'setup failed',
        crashed: 'out of memory',
        offline: 'unavailable'
      })[condition]
  }
]

const toolOf = (id: WindowId) => TOOLS.find((tool) => tool.id === id)

export const base = (path: string): string => path.split('/').pop()!
export const folder = (path: string): string => path.split('/').slice(0, -1).join('/')
export const titleOf = (id: WindowId): string => (isFile(id) ? base(pathOf(id)) : toolOf(id)!.title)
export const iconOf = (id: WindowId): IconName => toolOf(id)?.icon ?? 'file'
