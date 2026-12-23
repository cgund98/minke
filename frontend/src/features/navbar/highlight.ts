/** Splits a line so that the words searched for can be marked. */
export function highlight(line: string, words: string[]): { text: string; hit: boolean }[] {
  if (!words.length) return [{ text: line, hit: false }]
  const escaped = words.map((word) => word.replace(/[.*+?^${}()|[\]\\]/g, '\\$&'))
  return line
    .split(new RegExp(`(${escaped.join('|')})`, 'gi'))
    .map((text, index) => ({ text, hit: index % 2 === 1 }))
    .filter(({ text }) => text)
}

const BEFORE = 50

/** The line that matched, starting near the match. Without one, the first line. */
export function excerpt(lines: string[], words: string[]): string {
  const line =
    lines.find((text) => words.some((word) => text.toLowerCase().includes(word))) ?? lines[0] ?? ''
  const found = words.map((word) => line.toLowerCase().indexOf(word)).filter((at) => at >= 0)
  const at = Math.min(...found)
  if (!found.length || at <= BEFORE) return line
  return `…${line.slice(line.indexOf(' ', at - BEFORE) + 1)}`
}
