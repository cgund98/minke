import { fileOfLink, type LinkSource } from '../../state/file-links'
import { attachmentWindow, type WindowId } from '../../state/sidebar.svelte'
import type { Message } from '../../state/types'
import { parse, type Block, type Picture, type Span } from './markdown'

/** What the API shows as a picture. It decides by the content, and this only by the name. */
const PICTURE = /\.(png|jpe?g|gif|webp)$/i

type Pictures = Extract<Block, { kind: 'pictures' }>

/**
 * Takes the pictures of a worktree out of their paragraphs, to be drawn there. Those that follow
 * each other become one group. All others stay links: loading a picture from the web would tell
 * its server what the address says.
 */
export function withPictures(blocks: Block[], source: LinkSource): Block[] {
  const all: Block[] = []
  for (const block of blocks.flatMap((block) => partsOf(block, source))) {
    const last = all.at(-1)
    if (block.kind === 'pictures' && last?.kind === 'pictures')
      all[all.length - 1] = { ...last, pictures: [...last.pictures, ...block.pictures] }
    else all.push(block)
  }
  return all
}

function partsOf(block: Block, source: LinkSource): Block[] {
  if (block.kind === 'quote') return [{ ...block, blocks: withPictures(block.blocks, source) }]
  if (block.kind === 'list') {
    const items = block.items.map((item) => ({
      ...item,
      blocks: withPictures(item.blocks, source)
    }))
    return [{ ...block, items }]
  }
  return block.kind === 'text' ? split(block.line, block.spans, source) : [block]
}

function split(line: number, spans: Span[], source: LinkSource): Block[] {
  const parts: Block[] = []
  let words: Span[] = []
  const endWords = () => {
    if (words.some((span) => !isBlank(span))) parts.push({ kind: 'text', line, spans: words })
    words = []
  }
  for (const span of spans) {
    const picture = pictureOf(span, source)
    if (!picture) {
      // What is between a picture and the words is not part of them.
      if (words.length || !isBlank(span)) words.push(span)
      continue
    }
    while (words.length && isBlank(words.at(-1)!)) words.pop()
    endWords()
    parts.push({ kind: 'pictures', line, pictures: [picture] })
  }
  endWords()
  return parts
}

const isBlank = (span: Span) => span.kind === 'break' || (span.kind === 'text' && !span.text.trim())

function pictureOf(span: Span, source: LinkSource): Picture | undefined {
  if (span.kind !== 'link' || !span.isPicture) return undefined
  const path = fileOfLink(span.to, source)?.path
  if (!path || !PICTURE.test(path)) return undefined
  const [words] = span.spans
  const label = words?.kind === 'text' && words.text !== span.to ? words.text : undefined
  return { path, label }
}

/** The windows of all pictures in a chat, in its order. `folder` is that of the worktree. */
export function picturesIn(messages: Message[], folder: string): WindowId[] {
  const ids = messages.flatMap((message): WindowId[] => {
    if (message.kind === 'user' || message.kind === 'feedback')
      return message.files.filter(({ isImage }) => isImage).map(attachmentWindow)
    if (message.kind !== 'agent') return []
    return message.parts.flatMap((part) =>
      // Most texts have none, and need not be parsed for that.
      part.kind === 'markdown' && part.text.includes('![')
        ? pathsIn(withPictures(parse(part.text), { folder })).map(
            (path): WindowId => `file:${path}`
          )
        : []
    )
  })
  return [...new Set(ids)]
}

const pathsIn = (blocks: Block[]): string[] =>
  blocks.flatMap((block) => {
    if (block.kind === 'pictures') return (block as Pictures).pictures.map(({ path }) => path)
    if (block.kind === 'quote') return pathsIn(block.blocks)
    return block.kind === 'list' ? block.items.flatMap((item) => pathsIn(item.blocks)) : []
  })
