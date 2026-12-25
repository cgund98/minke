import { expect, test } from 'vitest'
import { languageNamed, languageOf } from './syntax'

test.each([
  ['src/a.ts', 'typescript'],
  ['README.MD', 'markdown'],
  ['a/Dockerfile', 'docker'],
  ['Dockerfile.dev', 'docker'],
  ['Makefile', 'make'],
  ['Cargo.lock', 'toml'],
  ['src/ts', undefined],
  ['.gitignore', undefined],
  ['a.constructor', undefined]
])('the language of %s is %s', (path, language) => {
  expect(languageOf(path)).toBe(language)
})

test.each([
  ['ts', 'typescript'],
  ['Go', 'go'],
  ['rust,ignore', 'rust'],
  ['c++', 'cpp'],
  ['shell', 'shellscript'],
  ['', undefined],
  ['mermaid', undefined]
])('a code block in "%s" is %s', (info, language) => {
  expect(languageNamed(info)).toBe(language)
})
