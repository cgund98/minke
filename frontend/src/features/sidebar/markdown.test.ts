import { expect, test } from 'vitest'
import { parse } from './markdown'

const read = (text: string) => parse(text.split('\n'), 'docs/guide.md')

test('reads blocks with the line each starts at', () => {
  const blocks = read('# Title\n\nOne\ntwo\n\n- a\n- b\n\n```ts\nlet x\n```\n> q')
  expect(blocks.map(({ kind, line }) => [kind, line])).toEqual([
    ['heading', 1],
    ['text', 3],
    ['list', 6],
    ['code', 9],
    ['quote', 12]
  ])
  expect(blocks[1]).toMatchObject({ spans: [{ kind: 'text', text: 'One two' }] })
})

test('reads tables', () => {
  expect(read('| A | B |\n| --- | --- |\n| `1` | 2 |')).toMatchObject([
    { kind: 'table', head: [[{ text: 'A' }], [{ text: 'B' }]], rows: [[[{ kind: 'code' }], [{}]]] }
  ])
})

test('only links within the worktree lead to a file', () => {
  const [block] = read('[a](../src/a.ts) [b](https://example.com) [c](javascript:alert(1)) [d](#x)')
  if (block?.kind !== 'text') throw new Error('not text')
  const links = block.spans.flatMap((span) => (span.kind === 'link' ? [span.path] : []))
  expect(links).toEqual(['src/a.ts', undefined, undefined, undefined])
})

test('ends on input it does not understand', () => {
  expect(read('####### seven\n#\n>\n```').length).toBeGreaterThan(0)
})
