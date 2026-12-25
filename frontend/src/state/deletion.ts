import type { Schemas } from '../api/events'
import { isolationName } from './runtimes'
import { many, type Status } from './status'

// The words for a session that is being deleted.

type Deletion = Schemas['Deletion']
type Info = Pick<Schemas['Session'], 'name' | 'isolated' | 'runtime' | 'deletion'>

/** What a button does. */
export type DeletionStep = 'keep-session' | 'try-again' | 'discard' | 'leave-folder'

export interface DeletionWords {
  title: string
  text?: string
  /** What is left, and where. */
  folder?: string
  /** What the program said. */
  output?: string
  /** The first one is the next step. */
  steps: DeletionStep[]
}

/** What did not answer, in the middle of a sentence. */
const awaited = (runtime?: string) => (runtime === 'microvm' ? 'VMs' : 'Docker')

/** For the navbar. Nothing for an ordinary session. */
export function deletionStatus({ deletion, runtime }: Info): Status | undefined {
  switch (deletion?.state) {
    case 'working':
      return { mark: 'working', label: 'Deleting', text: 'Deleting' }
    case 'waiting':
      return { text: `Deletion waits for ${awaited(runtime)}` }
    case 'needs_you':
      return { mark: 'needs', label: 'Needs you', text: 'Not deleted yet' }
  }
  return undefined
}

/** "2 files are not committed" and "1 commit is on no branch", or nothing. */
export function lossesOf({ files = 0, commits = 0 }: { files?: number; commits?: number }): string {
  return [
    files && `${many(files, 'file')} ${files === 1 ? 'is' : 'are'} not committed`,
    commits && `${many(commits, 'commit')} ${commits === 1 ? 'is' : 'are'} on no branch`
  ]
    .filter(Boolean)
    .join(', ')
}

/** What the session's page says while it is not deleted. */
export function deletionWords(info: Info & { deletion: Deletion }): DeletionWords {
  const { name, isolated, runtime, deletion } = info
  const { problem, canCancel } = deletion
  const orKeep: DeletionStep[] = canCancel ? ['keep-session'] : []
  if (!problem) {
    if (deletion.state !== 'waiting') return { title: `Deleting ${name}`, steps: orKeep }
    return {
      title: `The deletion waits for ${awaited(runtime)}`,
      text: 'It goes on by itself when it answers again.',
      steps: ['try-again', ...orKeep]
    }
  }
  const { kind, message, folder } = problem
  switch (kind) {
    case 'changes':
      return canCancel
        ? {
            title: `${name} was not deleted`,
            text: `${lossesOf(problem)}, and would be lost.`,
            folder,
            steps: ['keep-session', 'discard']
          }
        : {
            title: `${name} is gone, but its worktree has something new`,
            text: `${lossesOf(problem)}, and would be lost.`,
            folder,
            steps: ['leave-folder', 'discard']
          }
    case 'project_missing':
      return {
        title: 'The repository is not at its place',
        text: 'The worktree is deleted when it is back.',
        folder,
        steps: ['try-again', 'leave-folder', ...orKeep]
      }
    case 'sandbox':
      return {
        title: isolated
          ? `The ${isolationName(runtime)} could not be ${canCancel ? 'stopped' : 'deleted'}`
          : 'What runs in the session could not be stopped',
        output: message,
        steps: ['try-again', ...orKeep]
      }
    case 'worktree':
      return {
        title: 'The worktree could not be deleted',
        text: 'Some of it may be left.',
        folder,
        output: message,
        steps: ['try-again', 'leave-folder', ...orKeep]
      }
    case 'files':
      return {
        title: 'Some files of the session could not be deleted',
        output: message,
        steps: ['try-again', ...orKeep]
      }
  }
}
