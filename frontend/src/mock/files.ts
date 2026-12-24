// Stands in for reading a worktree. Only HAR-142 has files.
import type { Edit, FileChange, FileText, SampleSession, TreeEntry } from '../state/types'
import { SOURCES } from './sources'

const PATHS = [
  'docs/webhooks.md',
  'migrations/0041_webhook_secrets.sql',
  'src/jobs/queue.ts',
  'src/webhooks/deliver.ts',
  'src/webhooks/sign.ts',
  'test/webhooks/retry.test.ts',
  'package.json',
  'README.md'
]

const hasFiles = ({ id }: SampleSession): boolean => id === 'harbor-api/HAR-142'

function pathsOf(session: SampleSession): string[] {
  return hasFiles(session)
    ? [...new Set([...PATHS, ...session.branch.all.map(({ path }) => path)])]
    : []
}

/** Folders first, then by name. Nothing when the session has no sample files. */
export function treeOf(session: SampleSession): TreeEntry[] {
  return within(pathsOf(session), '')
}

function within(paths: string[], at: string): TreeEntry[] {
  const names = [...new Set(paths.map((path) => path.slice(at.length).split('/')[0]!))]
  return names
    .map((name): TreeEntry => {
      const path = at + name
      const inside = paths.filter((each) => each.startsWith(`${path}/`))
      return inside.length
        ? { path, name, isFolder: true, entries: within(inside, `${path}/`) }
        : { path, name, isFolder: false }
    })
    .sort((a, b) => Number(b.isFolder) - Number(a.isFolder) || a.name.localeCompare(b.name))
}

export type FileView =
  /** Not in the worktree. */
  | { kind: 'missing' }
  /** In the worktree, but not in the sample data. */
  | { kind: 'unknown' }
  | ({ kind: 'text' } & FileText)

export function readFile(session: SampleSession, path: string): FileView {
  const change = session.branch.all.find((file) => file.path === path)
  if (!change && hasFiles(session) && !pathsOf(session).includes(path)) return { kind: 'missing' }
  const source = hasFiles(session) ? SOURCES[path]?.slice(1).split('\n') : undefined
  const raw = source ?? change?.lines
  if (!raw?.length) return { kind: 'unknown' }
  return { kind: 'text', excerpt: !source, ...parse(raw, source ? 1 : change!.from, change) }
}

function parse(raw: string[], first: number, change?: FileChange) {
  const lines: string[] = []
  const edits: Edit[] = []
  let edit: Edit | undefined
  for (const line of raw) {
    if (line.startsWith(' ')) edit = undefined
    else if (!edit) edits.push((edit = { from: first + lines.length, count: 0, was: [] }))
    if (line.startsWith('-')) edit!.was.push(line.slice(1))
    else {
      lines.push(line.slice(1))
      if (edit) edit.count++
    }
  }
  // In a new file every line is new, which is not worth marking.
  return { lines, first, edits: change?.removed ? edits : [] }
}
