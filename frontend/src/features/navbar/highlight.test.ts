import { expect, test } from 'vitest'
import { excerpt, highlight } from './highlight'

test('marks every match, whatever its case, and takes symbols literally', () => {
  expect(highlight('Retry, then retry (again)', ['retry', '('])).toEqual([
    { text: 'Retry', hit: true },
    { text: ', then ', hit: false },
    { text: 'retry', hit: true },
    { text: ' ', hit: false },
    { text: '(', hit: true },
    { text: 'again)', hit: false }
  ])
})

test('starts a long line near its match', () => {
  const long = `${'word '.repeat(30)}needle at the end`
  expect(excerpt(['first', long], ['needle'])).toMatch(/^…word .*needle at the end$/)
  expect(excerpt(['first', long], ['needle']).length).toBeLessThan(80)
  expect(excerpt(['first', long], [])).toBe('first')
})
