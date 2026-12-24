import { expect, test } from 'vitest'
import { parse } from './markdown'

const text = (words: string) => ({ kind: 'text', text: words })
const paragraph = (words: string) => ({ kind: 'text', spans: [text(words)] })

test('reads blocks with the line each starts at', () => {
  const blocks = parse('# Title\n\nOne\ntwo\n\n- a\n- b\n\n```ts\nlet x\n```\n> q\n\n---')
  expect(blocks.map(({ kind, line }) => [kind, line])).toEqual([
    ['heading', 1],
    ['text', 3],
    ['list', 6],
    ['code', 9],
    ['quote', 12],
    ['rule', 14]
  ])
  expect(blocks[1]).toMatchObject(paragraph('One two'))
  expect(blocks[3]).toMatchObject({ language: 'ts', lines: ['let x'] })
})

test('reads tables', () => {
  expect(parse('| A | B |\n| --- | --: |\n| `1` | 2 |')).toMatchObject([
    {
      kind: 'table',
      align: [null, 'right'],
      head: [[text('A')], [text('B')]],
      rows: [[[{ kind: 'code', text: '1' }], [text('2')]]]
    }
  ])
})

test('reads lists in lists, items over two lines, and tasks', () => {
  expect(parse('* a\n  goes on\n  1. inside\n* [x] done')).toMatchObject([
    {
      kind: 'list',
      ordered: false,
      loose: false,
      items: [
        { line: 1, blocks: [paragraph('a goes on'), { kind: 'list', ordered: true, line: 3 }] },
        { line: 4, checked: true, blocks: [paragraph('done')] }
      ]
    }
  ])
})

test('reads marks in marks, and links of every form', () => {
  const [block] = parse('*a **b*** ~~c~~ [`d`](d.md) [e][x] ![f](f.png)\n\n[x]: e.md')
  expect(block).toMatchObject({
    spans: [
      { kind: 'emphasis', spans: [text('a '), { kind: 'strong', spans: [text('b')] }] },
      text(' '),
      { kind: 'deleted', spans: [text('c')] },
      text(' '),
      { kind: 'link', to: 'd.md', spans: [{ kind: 'code', text: 'd' }] },
      text(' '),
      { kind: 'link', to: 'e.md', spans: [text('e')] },
      text(' '),
      { kind: 'link', to: 'f.png', spans: [text('f')] }
    ]
  })
})

test('HTML is text, and a comment is nothing', () => {
  expect(parse('<img src=x onerror=alert(1)>\n\n<!-- a -->\n\na <b>c</b>')).toMatchObject([
    paragraph('<img src=x onerror=alert(1)>'),
    { spans: [text('a '), text('<b>'), text('c'), text('</b>')] }
  ])
})

test('settings above the text are code, and lines keep their numbers', () => {
  expect(parse('---\nname: x\n---\n\n# Title')).toMatchObject([
    { kind: 'code', line: 1, language: 'yaml', lines: ['name: x'] },
    { kind: 'heading', line: 5 }
  ])
  expect(parse('---\n\nA text\n\n---').map(({ kind }) => kind)).toEqual(['rule', 'text', 'rule'])
})

test('a footnote shows its name in both places', () => {
  expect(parse('a[^1]\n\n[^1]: b')).toMatchObject([
    { spans: [text('a'), text('[1]')] },
    { spans: [text('[1] '), text('b')] }
  ])
})
