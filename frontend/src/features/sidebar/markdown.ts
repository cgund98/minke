// Reads Markdown as GitHub writes it. It returns data, not HTML, so nothing in a file can add
// markup to the page.

import type { AlignType, Definition, List, Nodes, PhrasingContent, RootContent } from 'mdast'
import { fromMarkdown } from 'mdast-util-from-markdown'
import { gfmFromMarkdown } from 'mdast-util-gfm'
import { gfm } from 'micromark-extension-gfm'

export type Span =
  | { kind: 'text' | 'code'; text: string }
  | { kind: 'strong' | 'emphasis' | 'deleted'; spans: Span[] }
  | { kind: 'link'; to: string; spans: Span[] }
  | { kind: 'break' }

export interface Item {
  line: number
  /** Set for a task. */
  checked?: boolean
  blocks: Block[]
}

export type Block = { line: number } & (
  | { kind: 'heading'; level: number; spans: Span[] }
  | { kind: 'text'; spans: Span[] }
  | { kind: 'quote'; blocks: Block[] }
  | { kind: 'code'; language: string; lines: string[] }
  /** The paragraphs of a loose list have room between them. */
  | { kind: 'list'; ordered: boolean; start: number; loose: boolean; items: Item[] }
  | { kind: 'table'; align: AlignType[]; head: Span[][]; rows: Span[][][] }
  | { kind: 'rule' }
)

type Definitions = Map<string, Definition>

/** `line` counts from 1, in the source. */
export function parse(text: string): Block[] {
  const { front, rest } = splitFrontMatter(text)
  const tree = fromMarkdown(rest, {
    extensions: [gfm()],
    mdastExtensions: [gfmFromMarkdown()]
  })
  const definitions: Definitions = new Map()
  collect(tree, definitions)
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

function collect(node: Nodes, definitions: Definitions): void {
  if (node.type === 'definition' && !definitions.has(node.identifier))
    definitions.set(node.identifier, node)
  if ('children' in node) for (const child of node.children) collect(child, definitions)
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
    case 'html':
      return isComment(node.value)
        ? []
        : [{ kind: 'text', line, spans: [{ kind: 'text', text: node.value }] }]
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
    // A picture is a link to it, named by what it shows.
    case 'image':
      return pictureOf(node.url, node.alt)
    case 'imageReference':
      return pictureOf(definitions.get(node.identifier)?.url ?? '', node.alt)
    case 'footnoteReference':
      return [{ kind: 'text', text: `[${node.label ?? node.identifier}]` }]
    case 'html':
      return isComment(node.value) ? [] : [{ kind: 'text', text: node.value }]
  }
}

const pictureOf = (to: string, alt?: string | null): Span[] => [
  { kind: 'link', to, spans: [{ kind: 'text', text: alt || to }] }
]

const isComment = (html: string) => /^\s*<!--[^]*-->\s*$/.test(html)
