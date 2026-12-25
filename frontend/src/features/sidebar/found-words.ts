import type { Attachment } from 'svelte/attachments'

const NAME = 'found-words'

/** Where a text is within an element. It can run over several nodes of one block, not over two blocks. */
export function rangesOf(element: HTMLElement, words: string): Range[] {
  const nodes: { node: Text; from: number }[] = []
  const walker = document.createTreeWalker(element, NodeFilter.SHOW_TEXT)
  let text = ''
  let block: Element | null | undefined
  while (walker.nextNode()) {
    const node = walker.currentNode as Text
    const inside = node.parentElement?.closest('div, p, dd, dt, h4, li, button') ?? null
    if (block !== undefined && block !== inside) text += '\n'
    block = inside
    nodes.push({ node, from: text.length })
    text += node.data
  }
  const place = (at: number): [Text, number] => {
    const { node, from } = nodes.findLast(({ from }) => from <= at)!
    return [node, Math.min(at - from, node.length)]
  }
  const ranges: Range[] = []
  const all = text.toLowerCase()
  const wanted = words.toLowerCase()
  // A few letters grow in lower case. Then the places are not right, and nothing is marked.
  if (!wanted || all.length !== text.length) return ranges
  for (let at = all.indexOf(wanted); at >= 0; at = all.indexOf(wanted, at + wanted.length)) {
    const range = document.createRange()
    range.setStart(...place(at))
    const [last, end] = place(at + wanted.length - 1)
    range.setEnd(last, end + 1)
    ranges.push(range)
  }
  return ranges
}

/**
 * Marks words in an element that scrolls, and scrolls to the first. Marks them again when what is in
 * the element changes, such as when code gets its colors.
 */
export function markWords(words: string): Attachment<HTMLElement> {
  return (element) => {
    if (!words) return
    const mark = () => {
      const ranges = rangesOf(element, words)
      // Without this, the words are found and not marked.
      if (typeof Highlight !== 'undefined') CSS.highlights.set(NAME, new Highlight(...ranges))
      return ranges
    }
    const first = mark()[0]?.getBoundingClientRect?.()
    if (first) {
      const box = element.getBoundingClientRect()
      element.scrollTop += first.top - box.top - box.height / 2
    }
    const observer = new MutationObserver(mark)
    observer.observe(element, { childList: true, characterData: true, subtree: true })
    return () => {
      observer.disconnect()
      if (typeof Highlight !== 'undefined') CSS.highlights.delete(NAME)
    }
  }
}
