import { expect, test } from 'vitest'
import type { Message } from '../../state/types'
import { parse } from './markdown'
import { picturesIn, withPictures } from './pictures'

/** What a chat shows, as words and as paths in brackets. */
const shown = (text: string) =>
  withPictures(parse(text), { folder: '/work' }).map((block) => {
    if (block.kind === 'pictures') return block.pictures.map(({ path }) => path)
    return block.kind === 'text'
      ? block.spans.map((span) => ('text' in span ? span.text : span.kind)).join('')
      : block.kind
  })

test('pictures stand where the text has them, and in one group if nothing is between them', () => {
  expect(shown('Both: ![](a.png) and\n![](/work/b/c.JPG)\nthere')).toEqual([
    'Both: ',
    ['a.png'],
    ' and ',
    ['b/c.JPG'],
    ' there'
  ])
  expect(shown('Look\n\n![](a.png)\n![](b.webp)\n\n![](c.gif)\n\nDone')).toEqual([
    'Look',
    ['a.png', 'b.webp', 'c.gif'],
    'Done'
  ])
})

test('only pictures of the worktree are drawn', () => {
  for (const to of [
    'https://example.com/a.png',
    '//example.com/a.png',
    'data:image/png;base64,AAAA',
    'file:///work/a.png',
    '/etc/a.png',
    '../a.png',
    'a.svg',
    'a'
  ])
    expect(shown(`![x](${to})`), to).toEqual(['link'])
  expect(shown('[![x](a.png)](b.md)')).toEqual(['link'])
  expect(shown('[x](a.png)')).toEqual(['link'])
})

test('a picture says what the text says that it shows', () => {
  const [block] = withPictures(parse('![Dark theme](a.png) ![](b.png)'), {})
  expect(block).toMatchObject({
    pictures: [
      { path: 'a.png', label: 'Dark theme' },
      { path: 'b.png', label: undefined }
    ]
  })
})

test('finds every picture of a chat once, in its order', () => {
  const files = [
    { id: '1', name: 'mine.png', isImage: true },
    { id: '2', name: 'table.csv', isImage: false }
  ]
  const says = (text: string): Message => ({ kind: 'agent', parts: [{ kind: 'markdown', text }] })
  const messages: Message[] = [
    { kind: 'user', text: '', files },
    says('- one\n  > ![](/work/a.png)\n\n![](https://example.com/x.png)'),
    says('![](b.png) ![](a.png)')
  ]
  expect(picturesIn(messages, '/work')).toEqual([
    'attachment:1/mine.png',
    'file:a.png',
    'file:b.png'
  ])
})
