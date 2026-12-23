import { expect, test } from 'vitest'
import { highlight } from './syntax'

const looks = (text: string, language: string) =>
  highlight(text, language).flatMap(({ text, look }) => (look ? [`${look}:${text}`] : []))

test('marks keywords, strings, values, and comments', () => {
  expect(looks('const a = "if" + 30_000 // for', 'ts')).toEqual([
    'word:const',
    'string:"if"',
    'value:30_000',
    'note:// for'
  ])
  expect(looks('a.type, { type: 1 }', 'ts')).toEqual(['value:1'])
})

test('loses no text', () => {
  for (const language of ['ts', 'sql', 'md', 'txt']) {
    const text = '  create table `x` -- "y" [a](b.md) 1'
    expect(
      highlight(text, language)
        .map((token) => token.text)
        .join('')
    ).toBe(text)
  }
})
