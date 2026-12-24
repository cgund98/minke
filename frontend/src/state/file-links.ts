/** A file of a worktree, and a line in it. */
export interface FilePlace {
  path: string
  line?: number
}

/** Where a text is that names files. */
export interface LinkSource {
  /** The file it is in, from the top of the worktree. Relative links start in its folder. */
  path?: string
  /** For a chat: the worktree's folder on the disk. Claude may name files in full. */
  folder?: string
}

const LINE = /:(\d+)(?:[:-]\d+)?$/
const SCHEME = /^([a-z][a-z\d+.-]*:|\/\/)/i
/** At least one folder, and a file extension. */
const PATH = /^(?:[\w.@+()[\]-]+\/)+[\w.@+()[\]-]*\.[a-z][a-z\d]{0,9}$/i

/** The file that a link leads to, or nothing if it leads out of the worktree. */
export function fileOfLink(to: string, source: LinkSource = {}): FilePlace | undefined {
  const [address = '', hash = ''] = to.split('#', 2)
  const { target, line } = splitLine(address)
  // The line comes off first: "a.ts:12" looks like an address with the scheme "a.ts".
  if (!target || SCHEME.test(target)) return undefined
  const inside = withoutFolder(decoded(target), source.folder)
  const fromTop = inside.startsWith('/')
  if (fromTop && source.folder !== undefined) return undefined // Elsewhere on this computer.
  const path = resolve(inside, fromTop ? '' : (source.path ?? ''))
  return path ? { path, line: line ?? numberIn(/^L(\d+)/.exec(hash)) } : undefined
}

/** The same for code in a sentence, which has to look like a path. */
export function fileOfCode(text: string, source: LinkSource = {}): FilePlace | undefined {
  const { target, line } = splitLine(text)
  const inside = withoutFolder(target, source.folder)
  if (!PATH.test(inside)) return undefined
  const path = resolve(inside, source.path ?? '')
  return path ? { path, line } : undefined
}

function splitLine(text: string): { target: string; line?: number } {
  const match = LINE.exec(text)
  const target = match ? text.slice(0, match.index) : text
  // "localhost:3000" and "tel:123" name no line.
  if (!match || !/[./]/.test(target)) return { target: text }
  return { target, line: numberIn(match) }
}

const numberIn = (match: RegExpExecArray | null) => (match ? Number(match[1]) : undefined)

const withoutFolder = (path: string, folder?: string) =>
  folder && path.startsWith(`${folder}/`) ? path.slice(folder.length + 1) : path

function decoded(text: string): string {
  try {
    return decodeURIComponent(text)
  } catch {
    return text // Such as "50%.md", which nobody has encoded.
  }
}

/** Follows a path from a file. Returns nothing if it leads above the top, or nowhere. */
function resolve(to: string, from: string): string {
  const parts = from.split('/').slice(0, -1)
  for (const part of to.split('/')) {
    if (part === '..') {
      if (!parts.length) return ''
      parts.pop()
    } else if (part && part !== '.') parts.push(part)
  }
  return parts.join('/')
}
