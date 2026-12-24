// Sparse highlighting: comments, strings, keywords, and values. Nothing else has a color.

export type Look = 'note' | 'string' | 'word' | 'value' | 'heading'
export interface Token {
  text: string
  look?: Look
}

const SCRIPT =
  'import|from|export|const|let|async|await|function|return|if|else|for|of|new|throw|try|catch|type|typeof|keyof|as|class'
const SQL = 'create|table|primary|key|not|null|references|default'

/** `language` is a file's extension. One it does not know has no keywords. */
export function highlight(text: string, language: string): Token[] {
  if (language === 'md') return markdown(text)
  const words = language === 'sql' ? SQL : /^[jt]sx?$/.test(language) ? SCRIPT : '(?!)'
  const pattern = new RegExp(
    `(?<note>//.*|--\\s.*)|(?<string>"(?:[^"\\\\]|\\\\.)*")|(?<!\\.)\\b(?<word>${words})\\b(?!:)|\\b(?<value>\\d[\\d_]*|true|false|null)\\b`,
    'g'
  )
  return split(text, pattern)
}

function markdown(text: string): Token[] {
  if (/^#{1,4} /.test(text)) return [{ text, look: 'heading' }]
  return split(text, /(?<string>`[^`]+`)|(?<note>(?<=\]\()[^)]+)/g)
}

function split(text: string, pattern: RegExp): Token[] {
  const tokens: Token[] = []
  let at = 0
  for (const match of text.matchAll(pattern)) {
    if (match.index > at) tokens.push({ text: text.slice(at, match.index) })
    const [look] = Object.entries(match.groups!).find(([, found]) => found !== undefined)!
    tokens.push({ text: match[0], look: look as Look })
    at = match.index + match[0].length
  }
  if (at < text.length) tokens.push({ text: text.slice(at) })
  return tokens
}

export function languageOf(path: string): string {
  const extension = path.split('.').pop()!.toLowerCase()
  return extension === 'markdown' ? 'md' : extension
}
