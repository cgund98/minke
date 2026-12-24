import { expect, test } from 'vitest'
import { rangesOf } from './found-words'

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
