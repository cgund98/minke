// Reads Markdown as GitHub writes it. It returns data, not HTML, so nothing in a file can add
// markup to the page.

import type { AlignType, Definition, List, Nodes, PhrasingContent, RootContent } from 'mdast'
import { fromMarkdown } from 'mdast-util-from-markdown'
import { gfmFromMarkdown } from 'mdast-util-gfm'
import { gfm } from 'micromark-extension-gfm'

export type Span =
  | { kind: 'text' | 'code'; text: string }
  | { kind: 'strong' | 'emphasis' | 'deleted'; spans: Span[] }
  /** With `isPicture`, the spans say what it shows. */
  | { kind: 'link'; to: string; spans: Span[]; isPicture?: true }
  | { kind: 'break' }

/** A picture in the worktree. */
export interface Picture {
  path: string
  /** What it shows, if the text says so. */
  label?: string
}

export interface Item {
  line: number
  /** Set for a task. */
  checked?: boolean
  blocks: Block[]
}

export type Block = { line: number } & (
  | { kind: 'heading'; level: number; spans: Span[] }
  | { kind: 'text'; spans: Span[] }
  /** Never from `parse`, but from `withPictures`. */
  | { kind: 'pictures'; pictures: Picture[] }
  | { kind: 'quote'; blocks: Block[] }
  | { kind: 'code'; language: string; lines: string[] }
  /** The paragraphs of a loose list have room between them. */
  | { kind: 'list'; ordered: boolean; start: number; loose: boolean; items: Item[] }
  | { kind: 'table'; align: AlignType[]; head: Span[][]; rows: Span[][][] }
  | { kind: 'rule' }
)

type Definitions = Map<string, Definition>

/**
 * How deep parts can be inside each other. More overflows the stack, here or on the page. A list
 * counts twice, because of its items.
 */
const MAX_DEPTH = 60
/** A line that starts with so many quotes and list items that reading it takes seconds. */
const TOO_DEEP = /^(?:[ \t]*(?:>|(?:[-+*]|\d{1,9}[.)])(?=[ \t]))){100}/m
/** With this many marks in one paragraph, reading takes about a sixth of a second. */
const MAX_MARKS = 4_000

/**
 * `line` counts from 1, in the source. Text that would freeze or crash the window is returned as
 * it is, in one block.
 */
export function parse(text: string): Block[] {
  if (!TOO_DEEP.test(text) && !hasTooManyMarks(text)) {
    try {
      return read(text)
    } catch {
      // Too deep in a way that does not show in one line.
    }
  }
  return [{ kind: 'code', line: 1, language: '', lines: text.split(/\r?\n/) }]
}

/** The time for a paragraph grows with the square of its marks, so many small ones are fine. */
function hasTooManyMarks(text: string): boolean {
  let total = 0
  for (const paragraph of text.split(/\n[ \t\r]*\n/)) {
    const marks = paragraph.match(/[*_[]/g)?.length ?? 0
    total += marks * marks
  }
  return total > MAX_MARKS * MAX_MARKS
}

function read(text: string): Block[] {
  const { front, rest } = splitFrontMatter(text)
  const tree = fromMarkdown(rest, {
    extensions: [gfm()],
    mdastExtensions: [gfmFromMarkdown()]
  })
  const definitions: Definitions = new Map()
  collect(tree, definitions, 0)
  return [...front, ...blocksOf(tree.children, definitions)]
}

/** The settings that some tools keep above the text. */
function splitFrontMatter(text: string): { front: Block[]; rest: string } {
  const match = /^---\r?\n([\w-]+:[^]*?)\r?\n---[ \t]*(?=\r?\n|$)/.exec(text)
  if (!match) return { front: [], rest: text }
  return {
    front: [{ kind: 'code', line: 1, language: 'yaml', lines: match[1]!.split(/\r?\n/) }],
    // The lines below keep their numbers.
    rest: match[0].replace(/[^\n]/g, '') + text.slice(match[0].length)
  }
}

/** Finds what links refer to by name. Throws when the parts are too deep. */
function collect(node: Nodes, definitions: Definitions, depth: number): void {
  if (depth > MAX_DEPTH) throw new RangeError('too deep')
  if (node.type === 'definition' && !definitions.has(node.identifier))
    definitions.set(node.identifier, node)
  if ('children' in node) for (const child of node.children) collect(child, definitions, depth + 1)
}

const blocksOf = (nodes: RootContent[], definitions: Definitions): Block[] =>
  nodes.flatMap((node) => blockOf(node, definitions))

function blockOf(node: RootContent, definitions: Definitions): Block[] {
  const line = node.position?.start.line ?? 1
  const inline = (nodes: PhrasingContent[]) => spansOf(nodes, definitions)
  switch (node.type) {
    case 'heading':
      return [{ kind: 'heading', line, level: node.depth, spans: inline(node.children) }]
    case 'paragraph':
      return [{ kind: 'text', line, spans: inline(node.children) }]
    case 'blockquote':
      return [{ kind: 'quote', line, blocks: blocksOf(node.children, definitions) }]
    case 'code':
      return [{ kind: 'code', line, language: node.lang ?? '', lines: node.value.split('\n') }]
    case 'list':
      return [listOf(node, line, definitions)]
    case 'table': {
      const [head = [], ...rows] = node.children.map((row) =>
        row.children.map((cell) => inline(cell.children))
      )
      return [{ kind: 'table', line, align: node.align ?? [], head, rows }]
    }
    case 'thematicBreak':
      return [{ kind: 'rule', line }]
    case 'html': {
      const text = withoutComments(node.value).trim()
      return text ? [{ kind: 'text', line, spans: [{ kind: 'text', text }] }] : []
    }
    case 'footnoteDefinition': {
      const note: Span = { kind: 'text', text: `[${node.label ?? node.identifier}] ` }
      const [first, ...rest] = blocksOf(node.children, definitions)
      if (first?.kind !== 'text')
        return [{ kind: 'text', line, spans: [note] }, ...blocks(first, rest)]
      return [{ ...first, spans: [note, ...first.spans] }, ...rest]
    }
    default:
      return [] // Definitions show where they are used.
  }
}

const blocks = (first: Block | undefined, rest: Block[]) => (first ? [first, ...rest] : rest)

function listOf(node: List, line: number, definitions: Definitions): Block {
  return {
    kind: 'list',
    line,
    ordered: !!node.ordered,
    start: node.start ?? 1,
    loose: !!node.spread || node.children.some((item) => item.spread),
    items: node.children.map((item) => ({
      line: item.position?.start.line ?? line,
      checked: item.checked ?? undefined,
      blocks: blocksOf(item.children, definitions)
    }))
  }
}

const spansOf = (nodes: PhrasingContent[], definitions: Definitions): Span[] =>
  nodes.flatMap((node) => spanOf(node, definitions))

function spanOf(node: PhrasingContent, definitions: Definitions): Span[] {
  switch (node.type) {
    case 'text':
      return [{ kind: 'text', text: node.value.replaceAll('\n', ' ') }]
    case 'inlineCode':
      return [{ kind: 'code', text: node.value }]
    case 'strong':
    case 'emphasis':
      return [{ kind: node.type, spans: spansOf(node.children, definitions) }]
    case 'delete':
      return [{ kind: 'deleted', spans: spansOf(node.children, definitions) }]
    case 'break':
      return [{ kind: 'break' }]
    case 'link':
      return [{ kind: 'link', to: node.url, spans: spansOf(node.children, definitions) }]
    case 'linkReference': {
      const spans = spansOf(node.children, definitions)
      const to = definitions.get(node.identifier)?.url
      return to === undefined ? spans : [{ kind: 'link', to, spans }]
    }
    // A picture is a link to it, named by what it shows. A chat draws some of them.
    case 'image':
      return pictureOf(node.url, node.alt)
    case 'imageReference':
      return pictureOf(definitions.get(node.identifier)?.url ?? '', node.alt)
    case 'footnoteReference':
      return [{ kind: 'text', text: `[${node.label ?? node.identifier}]` }]
    case 'html': {
      const text = withoutComments(node.value)
      return text ? [{ kind: 'text', text }] : []
    }
  }
}

const pictureOf = (to: string, alt?: string | null): Span[] => [
  { kind: 'link', to, spans: [{ kind: 'text', text: alt || to }], isPicture: true }
]

/** Not one regular expression: that would be slow for many comments that never end. */
const withoutComments = (html: string) =>
  html
    .split('<!--')
    .map((part, index) => {
      if (!index) return part
      const end = part.indexOf('-->')
      return end < 0 ? `<!--${part}` : part.slice(end + 3)
    })
    .join('')
