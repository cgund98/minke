import { expect, test } from 'vitest'
import { LANGUAGES, type Language } from './syntax'
import { tokenize } from './tokenize'

/** The parts that have a look, for each line. */
async function looks(language: Language, ...lines: string[]) {
  const all = await tokenize(lines, language)
  return all.map((line) => line.flatMap(({ text, look }) => (look ? [`${look}:${text}`] : [])))
}

test('marks keywords, strings, values, and comments', async () => {
  expect(await looks('go', 'func main() { return nil } // end', 'x := `a`')).toEqual([
    ['word:func', 'word:return', 'value:nil', 'note:// end'],
    ['string:`a`']
  ])
  expect(await looks('typescript', "const a = 'one' + typeof 30_000", 'for (; i-- > 0;)')).toEqual([
    ['word:const', "string:'one'", 'word:typeof', 'value:30_000'],
    ['word:for', 'value:0']
  ])
})

test('knows what goes on over several lines', async () => {
  expect(await looks('typescript', '/* a', ' * for the old one', ' */ const b')).toEqual([
    ['note:/* a'],
    ['note: * for the old one'],
    ['note: */', 'word:const']
  ])
  expect(await looks('typescript', 'x = `one ${b + 1}', 'const`')).toEqual([
    ['string:`one ', 'value:1'],
    ['string:const`']
  ])
})

test('leaves plain what only grammars call a string', async () => {
  expect(await looks('yaml', 'image: http://x.io/a # pinned', "b: 'c'")).toEqual([
    ['note:# pinned'],
    ["string:'c'"]
  ])
  expect(await looks('yaml', 'branches: [main, dev]')).toEqual([[]])
  expect(await looks('shellscript', 'git checkout -- file', '# comment')).toEqual([
    [],
    ['note:# comment']
  ])
  expect(await looks('json', '{ "a": "b" }')).toEqual([['string:"b"']])
})

test('marks headings, code, and where links lead in Markdown', async () => {
  expect(await looks('markdown', '# Head', 'a `b` [c](d.md)')).toEqual([
    ['heading:# Head'],
    ['string:`b`', 'note:d.md']
  ])
})

test('colors scripts and styles in Svelte', async () => {
  const lines = ['<script lang="ts">', 'let a: number = 1', '</script>', '<p>let</p>']
  expect((await looks('svelte', ...lines)).slice(1)).toEqual([['word:let', 'value:1'], [], []])
})

test('leaves a very long line plain', async () => {
  const [line] = await tokenize(['a=1;'.repeat(300)], 'javascript')
  expect(line).toEqual([{ text: 'a=1;'.repeat(300) }])
})

test.each(LANGUAGES)('has a grammar for %s, and loses no text', async (language) => {
  const lines = ['', '  a "b" /* c', "\t<d e='f'>${1}</d> # g", '', '*/ `h` {{ i }} \\ é 😀 ']
  const all = await tokenize(lines, language)
  expect(all.map((line) => line.map(({ text }) => text).join(''))).toEqual(lines)
})

test('marks operators only if they are words', async () => {
  expect(await looks('java', 'a instanceof B && !c')).toEqual([['word:instanceof']])
  expect(await looks('php', '<?php $a and !$b;')).toEqual([['word:and']])
  expect(await looks('cpp', 'delete p; a = sizeof(b) + 1;')).toEqual([
    ['word:delete', 'word:sizeof', 'value:1']
  ])
  expect(await looks('shellscript', '[ -f a ]')).toEqual([[]])
})

test('leaves the names of types plain in Java', async () => {
  expect(await looks('java', 'final int a; Map<String, Foo> b = new Foo<Bar>(); Foo[] c;')).toEqual(
    [['word:final', 'word:int', 'word:new']]
  )
})

test('colors a text the same, whatever came before it', async () => {
  const lines = ['```ts', 'const a = 1', '```']
  const before = await tokenize(lines, 'markdown')
  await tokenize(['const a = 1'], 'typescript')
  expect(await tokenize(lines, 'markdown')).toEqual(before)
  expect(before.flat().some(({ look }) => look)).toBe(false)
})
