import { readFileSync } from 'node:fs'
import { beforeEach, expect, test } from 'vitest'
import { PALETTES, slug, Theme } from './theme.svelte'

beforeEach(() => localStorage.clear())

test('remembers the palette', () => {
  new Theme().use('Deep water')
  expect(new Theme().palette).toBe('Deep water')
  expect(document.documentElement.dataset.palette).toBe('deep-water')
})

test('falls back to Umber when the saved palette is gone', () => {
  localStorage.setItem('minke.palette', 'Mauve')
  expect(new Theme().palette).toBe('Umber')
})

const read = (file: string) => readFileSync(`src/styles/${file}`, 'utf8')
const names = (css: string) => [...css.matchAll(/^\s*(--[\w-]+):/gm)].map((match) => match[1]!)

test.each(PALETTES.filter((palette) => palette !== 'Umber'))('%s sets every color', (palette) => {
  // Not colors, right in every palette, or shared by all that are dark and all that are light.
  const shared = /^--(sans|mono|pad|column|syntax-.*|ansi-.*|danger-text|backdrop)$/
  const wanted = names(read('tokens.css')).filter((name) => !shared.test(name))
  const block = read('palettes.css').split(`:root[data-palette='${slug(palette)}'] {`)[1]!

  expect(names(block.split('}')[0]!).sort()).toEqual(wanted.sort())
})

test('light palettes have terminal colors of their own', () => {
  const ansi = (css: string) => names(css).filter((name) => name.startsWith('--ansi-'))
  expect(ansi(read('palettes.css'))).toEqual(ansi(read('tokens.css')))
})
