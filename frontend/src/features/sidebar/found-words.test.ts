import { expect, test, vi } from 'vitest'
import { markWords, rangesOf } from './found-words'

const found = (html: string, words: string) => {
  const element = document.createElement('div')
  element.innerHTML = html
  return rangesOf(element, words).map(String)
}

test('finds every place, whatever its case', () => {
  expect(found('<div>One one</div><div>none</div>', 'ONE')).toEqual(['One', 'one', 'one'])
  expect(found('<div>one</div>', '')).toEqual([])
})

test('finds words over several parts of a line, and not over two lines', () => {
  expect(found('<div><b>const</b> <i>a</i> = 1</div>', 'const a')).toEqual(['const a'])
  expect(found('<div>one</div><div>two</div>', 'onetwo')).toEqual([])
})

test('marks again when the text is drawn anew, and does not scroll again', async () => {
  const marked: string[][] = []
  vi.stubGlobal(
    'Highlight',
    class {
      constructor(...ranges: Range[]) {
        marked.push(ranges.map(String))
      }
    }
  )
  vi.stubGlobal('CSS', { highlights: new Map() })
  const element = document.createElement('div')
  element.innerHTML = '<div>const a</div>'
  const stop = markWords('const')(element) as () => void
  element.scrollTop = 7
  element.innerHTML = '<div><span>const</span> a const</div>'
  await vi.waitFor(() => expect(marked).toEqual([['const'], ['const', 'const']]))
  expect(element.scrollTop).toBe(7)
  stop()
  vi.unstubAllGlobals()
})
