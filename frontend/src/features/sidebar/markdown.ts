// Reads the parts of Markdown that project docs use. It returns data, not HTML, so nothing in a
// file can add markup to the page.

export type Span =
  | { kind: 'text' | 'code' | 'strong'; text: string }
  /** `path` is set when the link leads to another file in the worktree. */
  | { kind: 'link'; text: string; to: string; path?: string }

export type Block = { line: number } & (
  | { kind: 'heading'; level: number; spans: Span[] }
  | { kind: 'text' | 'quote'; spans: Span[] }
  | { kind: 'code'; language: string; lines: string[] }
  | { kind: 'list'; ordered: boolean; items: { line: number; spans: Span[] }[] }
  | { kind: 'table'; head: Span[][]; rows: Span[][][] }
)

const FENCE = /^```/
const LIST = /^(- |\d+\. )/
const STARTS = /^(#{1,6} |```|\||> |- |\d+\. )/

/** `line` counts from 1, in the source. `path` is where relative links start. */
export function parse(lines: string[], path: string): Block[] {
  const blocks: Block[] = []
  const inline = (text: string) => spansOf(text, path)
  let at = 0
  const take = (test: (line: string) => boolean) => {
    const from = at
    while (at < lines.length && test(lines[at]!)) at++
    return lines.slice(from, at)
  }

  while (at < lines.length) {
    const text = lines[at]!
    const line = at + 1
    const heading = /^(#{1,6}) (.+)/.exec(text)
    if (!text.trim()) at++
    else if (heading) {
      at++
      blocks.push({ kind: 'heading', line, level: heading[1]!.length, spans: inline(heading[2]!) })
    } else if (FENCE.test(text)) {
      at++
      const code = take((each) => !FENCE.test(each))
      at++
      blocks.push({ kind: 'code', line, language: text.slice(3).trim(), lines: code })
    } else if (text.startsWith('|')) {
      const [head = [], , ...rows] = take((each) => each.startsWith('|')).map((row) =>
        row
          .split('|')
          .slice(1, -1)
          .map((cell) => inline(cell.trim()))
      )
      blocks.push({ kind: 'table', line, head, rows })
    } else if (text.startsWith('> ')) {
      const quote = take((each) => each.startsWith('>'))
      const spans = inline(quote.map((each) => each.replace(/^> ?/, '')).join(' '))
      blocks.push({ kind: 'quote', line, spans })
    } else if (LIST.test(text)) {
      const items = take((each) => LIST.test(each)).map((item, index) => ({
        line: line + index,
        spans: inline(item.replace(LIST, ''))
      }))
      blocks.push({ kind: 'list', line, ordered: !text.startsWith('-'), items })
    } else {
      // The first line always counts, so that a line like "|" alone cannot stop the loop.
      at++
      const more = take((each) => !!each.trim() && !STARTS.test(each))
      blocks.push({ kind: 'text', line, spans: inline([text, ...more].join(' ')) })
    }
  }
  return blocks
}

function spansOf(text: string, path: string): Span[] {
  const spans: Span[] = []
  let at = 0
  for (const match of text.matchAll(/`([^`]+)`|\*\*([^*]+)\*\*|\[([^\]]+)\]\(([^)]+)\)/g)) {
    if (match.index > at) spans.push({ kind: 'text', text: text.slice(at, match.index) })
    const [whole, code, strong, words, to] = match
    if (code) spans.push({ kind: 'code', text: code })
    else if (strong) spans.push({ kind: 'strong', text: strong })
    else spans.push({ kind: 'link', text: words!, to: to!, path: resolve(to!, path) })
    at = match.index + whole.length
  }
  if (at < text.length) spans.push({ kind: 'text', text: text.slice(at) })
  return spans
}

/** The file a relative link leads to, from the top of the worktree. */
function resolve(to: string, from: string): string | undefined {
  if (/^([a-z][a-z\d+.-]*:|\/\/|#)/i.test(to)) return undefined
  return decodeURI(new URL(to, `file:///${from}`).pathname).slice(1)
}
