import { expect, test } from 'vitest'
import { fileOfCode, fileOfLink } from './file-links'

const chat = { folder: '/work/app/.minke/worktrees/first' }
const guide = { path: 'docs/guide.md' }

test.each([
  ['docs/a.md', 'docs/a.md', undefined],
  ['./docs//a.md', 'docs/a.md', undefined],
  ['Makefile', 'Makefile', undefined],
  ['a.ts:12', 'a.ts', 12],
  ['src/a.ts:12:3', 'src/a.ts', 12],
  ['src/a.ts:12-20', 'src/a.ts', 12],
  ['src/a.ts#L12-L20', 'src/a.ts', 12],
  ['docs/a.md#heading', 'docs/a.md', undefined],
  ['with%20space.md', 'with space.md', undefined],
  ['a%23b.md', 'a#b.md', undefined],
  ['50%.md', '50%.md', undefined],
  [`${chat.folder}/src/a.ts:12`, 'src/a.ts', 12]
])('a link in the chat to %s', (to, path, line) => {
  expect(fileOfLink(to, chat)).toEqual({ path, line })
})

test.each([
  'https://example.com/a.md',
  '//example.com/a.md',
  'javascript:alert(1)',
  'mailto:me@example.com',
  'tel:123',
  'localhost:3000',
  '#heading',
  '',
  '.',
  '../a.md',
  'src/../../a.md',
  '%2e%2e/a.md',
  '/etc/passwd',
  `${chat.folder}/../second/a.ts`,
  `${chat.folder}-2/a.ts`
])('a link in the chat to %s leads nowhere', (to) => {
  expect(fileOfLink(to, chat)).toBeUndefined()
})

test('links in a file start in its folder, or with a slash at the top', () => {
  expect(fileOfLink('../src/a.ts', guide)?.path).toBe('src/a.ts')
  expect(fileOfLink('b.md', guide)?.path).toBe('docs/b.md')
  expect(fileOfLink('/src/a.ts', guide)?.path).toBe('src/a.ts')
  expect(fileOfLink('../../etc/passwd', guide)).toBeUndefined()
})

test.each([
  ['src/a.ts', 'src/a.ts', undefined],
  ['./src/a.ts:12', 'src/a.ts', 12],
  ['.github/workflows/ci.yml', '.github/workflows/ci.yml', undefined],
  ['app/[id]/page.tsx', 'app/[id]/page.tsx', undefined],
  [`${chat.folder}/a.ts`, undefined, undefined],
  [`${chat.folder}/src/a.ts`, 'src/a.ts', undefined]
])('code in the chat that says %s', (text, path, line) => {
  expect(fileOfCode(text, chat)).toEqual(path && { path, line })
})

test.each([
  'node.js',
  'README.md',
  'origin/main',
  'application/json',
  'src/**/*.ts',
  'cat src/a.ts',
  'https://example.com/a.html',
  '../other/a.ts',
  '/etc/hosts.conf'
])('code in the chat that says %s is only code', (text) => {
  expect(fileOfCode(text, chat)).toBeUndefined()
})
