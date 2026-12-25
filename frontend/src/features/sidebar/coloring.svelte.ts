import { untrack } from 'svelte'
import { colorer, type Colored, type Colorer } from './colorer'
import type { Language, Token } from './syntax'

/** The least time between two requests for a text that changes, such as one that Claude writes. */
export const PAUSE_MS = 200

interface Text {
  lines: string[]
  language: Language | undefined
}

interface Answer extends Text {
  tokens: Token[][]
  /** For lines that have moved since. */
  byText: Map<string, Token[]>
}

// A file with Windows line endings can leave one at the end of a line.
const clean = (line: string) => (line.endsWith('\r') ? line.slice(0, -1) : line)
const textOf = (tokens: Token[]) => tokens.map(({ text }) => text).join('')

const isSame = (some: string[], others: string[]) =>
  some.length === others.length && some.every((line, index) => line === others[index])

/** A line of which only the start is known. Comments and open strings most likely go on. */
function grown(tokens: Token[], rest: string): Token[] {
  const { text, look } = tokens.at(-1)!
  const goesOn =
    look === 'note' || look === 'heading' || (look === 'string' && !/["'`]$/.test(text))
  return goesOn
    ? [...tokens.slice(0, -1), { text: text + rest, look }]
    : [...tokens, { text: rest }]
}

function answerOf(text: Text, tokens: Colored): Answer | undefined {
  if (!tokens) return undefined
  const byText = new Map(text.lines.map((line, index) => [line, tokens[index] ?? []]))
  return { ...text, tokens, byText }
}

/**
 * Colors the lines of a component, which draws them at once and gets the colors later. Returns what
 * gives the parts of a line. An answer is only used for a line with the same text, so it may be
 * older than the lines: what has not changed keeps its colors meanwhile.
 */
export function coloring(
  source: () => Text,
  using: Pick<Colorer, 'ask' | 'known' | 'forget'> | undefined = colorer
): (index: number) => Token[] {
  const now = $derived.by((): Text => {
    const { lines, language } = source()
    return { lines: lines.map(clean), language }
  })
  let answer = $state.raw<Answer>()
  untrack(() => {
    if (now.language) answer = answerOf(now, using?.known(now.lines, now.language))
  })

  let asked: Text | undefined
  let isAsking = false
  let last = -PAUSE_MS
  let timer: ReturnType<typeof setTimeout> | undefined
  const over = new AbortController()

  async function ask(text: Text): Promise<void> {
    timer = undefined
    asked = text
    if (!using || !text.language) return
    isAsking = true
    last = performance.now()
    const tokens = await using.ask(text.lines, text.language, over.signal)
    isAsking = false
    if (over.signal.aborted) return
    // Otherwise every version of a text that grows would be kept, and push out all others.
    if (answer?.language && !isSame(answer.lines, text.lines))
      using.forget(answer.lines, answer.language)
    answer = answerOf(text, tokens)
    plan()
  }

  /** Asks for the lines as they are now, unless that is under way or too soon. */
  function plan(): void {
    if (isAsking || timer !== undefined || asked === untrack(() => now)) return
    const wait = last + PAUSE_MS - performance.now()
    if (wait > 0) timer = setTimeout(() => void ask(now), wait)
    else void ask(untrack(() => now))
  }

  $effect(() => {
    void now
    plan()
  })
  $effect(() => () => {
    over.abort()
    clearTimeout(timer)
  })

  return (index) => {
    const text = now.lines[index] ?? ''
    if (answer?.language !== now.language) return [{ text }]
    const before = answer?.lines[index]
    let tokens = before === text ? answer?.tokens[index] : answer?.byText.get(text)
    // The line that Claude is writing.
    if (!tokens && before && text.startsWith(before) && answer?.tokens[index]?.length)
      tokens = grown(answer.tokens[index], text.slice(before.length))
    return tokens && textOf(tokens) === text ? tokens : [{ text }]
  }
}
