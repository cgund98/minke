import { createHighlighterCore, type HighlighterCore, type LanguageRegistration } from 'shiki/core'
import { createJavaScriptRegexEngine } from 'shiki/engine/javascript'
import type { Language, Look, Token } from './syntax'

// Only the worker may import this file. If the page does too, the build has every grammar twice.

type Grammar = () => Promise<{ default: LanguageRegistration[] }>

/** Written out, so that each becomes a file of its own that is loaded when it is needed. */
const GRAMMARS: Record<Language, Grammar> = {
  typescript: () => import('@shikijs/langs/typescript'),
  tsx: () => import('@shikijs/langs/tsx'),
  javascript: () => import('@shikijs/langs/javascript'),
  jsx: () => import('@shikijs/langs/jsx'),
  svelte: () => import('@shikijs/langs/svelte'),
  vue: () => import('@shikijs/langs/vue'),
  html: () => import('@shikijs/langs/html'),
  css: () => import('@shikijs/langs/css'),
  scss: () => import('@shikijs/langs/scss'),
  json: () => import('@shikijs/langs/json'),
  yaml: () => import('@shikijs/langs/yaml'),
  toml: () => import('@shikijs/langs/toml'),
  markdown: () => import('@shikijs/langs/markdown'),
  go: () => import('@shikijs/langs/go'),
  rust: () => import('@shikijs/langs/rust'),
  python: () => import('@shikijs/langs/python'),
  ruby: () => import('@shikijs/langs/ruby'),
  java: () => import('@shikijs/langs/java'),
  kotlin: () => import('@shikijs/langs/kotlin'),
  swift: () => import('@shikijs/langs/swift'),
  c: () => import('@shikijs/langs/c'),
  cpp: () => import('@shikijs/langs/cpp'),
  csharp: () => import('@shikijs/langs/csharp'),
  php: () => import('@shikijs/langs/php'),
  sql: () => import('@shikijs/langs/sql'),
  shellscript: () => import('@shikijs/langs/shellscript'),
  docker: () => import('@shikijs/langs/docker'),
  make: () => import('@shikijs/langs/make'),
  graphql: () => import('@shikijs/langs/graphql')
}

/** A longer line is most likely made by a program, and has no colors. */
const LONGEST_LINE = 1_000

// Shiki only knows colors. These stand for looks, and never reach the page.
const PLAIN = '#000000'
/** A keyword if it is a word, such as `typeof` or `and`, and plain if not. */
const OPERATOR = '#000006'
const COLORS: Record<Look, string> = {
  note: '#000001',
  string: '#000002',
  word: '#000003',
  value: '#000004',
  heading: '#000005'
}
const looks = new Map(Object.entries(COLORS).map(([look, color]) => [color, look as Look]))

const paint = (foreground: string, ...scope: string[]) => ({ scope, settings: { foreground } })

const theme = {
  name: 'looks',
  type: 'dark' as const,
  settings: [
    { settings: { foreground: PLAIN, background: '#ffffff' } },
    paint(COLORS.note, 'comment', 'markup.underline.link'),
    paint(COLORS.string, 'string', 'markup.inline.raw'),
    paint(COLORS.word, 'keyword', 'storage'),
    paint(COLORS.value, 'constant.numeric', 'constant.language'),
    paint(COLORS.heading, 'markup.heading'),
    paint(OPERATOR, 'keyword.operator'),
    paint(PLAIN, 'storage.type.function.arrow'),
    // Names of types in Java. Those that are keywords, such as `int`, have others.
    paint(
      PLAIN,
      'storage.type.java',
      'storage.type.generic.java',
      'storage.type.object.array.java'
    ),
    // Grammars call these strings, but then almost all of a file would be one.
    paint(
      PLAIN,
      'string.unquoted.plain.out.yaml',
      'string.unquoted.plain.in.yaml',
      'string.unquoted.argument',
      'entity.name.tag',
      'entity.name.command',
      'support.type.property-name',
      'string.other.link.title'
    ),
    // Code within a string.
    paint(PLAIN, 'meta.template.expression', 'meta.embedded')
  ]
}

/** With the newer target, WebKit takes two seconds for the first file in TypeScript. */
const engine = createJavaScriptRegexEngine({ target: 'ES2018' })

/**
 * One for each language. Within one, a grammar that is loaded later also colors code in the texts of
 * others, such as blocks in Markdown. Then colors would depend on what was opened before.
 */
const highlighters = new Map<Language, Promise<HighlighterCore>>()

function highlighterFor(language: Language): Promise<HighlighterCore> {
  let making = highlighters.get(language)
  if (!making) {
    const langs = [GRAMMARS[language]]
    // It warns about more than a few.
    making = createHighlighterCore({ themes: [theme], langs, engine, warnings: false })
    highlighters.set(language, making)
  }
  return making
}

/** Operators as the words in them, and what is between. The `f` of `-f` in a shell is no word. */
const WORDS = /((?<![-\w])[a-z]\w*)/i

function partsOf(content: string, color = PLAIN): Token[] {
  const look = looks.get(color.toLowerCase())
  if (look) return [{ text: content, look }]
  if (color !== OPERATOR) return [{ text: content }]
  return content
    .split(WORDS)
    .map((text, index): Token => (index % 2 ? { text, look: 'word' } : { text }))
    .filter(({ text }) => text)
}

/** Splits lines into parts by how they look. The lines must not have line breaks in them. */
export async function tokenize(lines: string[], language: Language): Promise<Token[][]> {
  const highlighter = await highlighterFor(language)
  const all = highlighter.codeToTokensBase(lines.join('\n'), {
    lang: language,
    theme: theme.name,
    tokenizeMaxLineLength: LONGEST_LINE,
    // By default it gives up on a line after half a second. That counts the time in which the
    // browser prepares a grammar, and the colors of a first file would sometimes be wrong.
    tokenizeTimeLimit: 0
  })
  return all.map((line) => {
    const tokens: Token[] = []
    for (const part of line.flatMap(({ content, color }) => partsOf(content, color))) {
      const last = tokens.at(-1)
      if (last && last.look === part.look) last.text += part.text
      else tokens.push(part)
    }
    return tokens
  })
}
