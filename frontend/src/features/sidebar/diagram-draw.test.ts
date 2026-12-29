import { readFileSync } from 'node:fs'
import { afterEach, beforeEach, expect, test, vi } from 'vitest'
import { PALETTES, slug } from '../../state/theme.svelte'

const tool = vi.hoisted(() => ({
  initialize: vi.fn(),
  render: vi.fn()
}))

const SVG = (viewBox = '0 0 200 100') =>
  `<svg xmlns="http://www.w3.org/2000/svg" width="100%" style="max-width: 200px; --_l: #123456" viewBox="${viewBox}"><g/></svg>`

const colors = {
  background: '#25211d',
  soft: '#c5bdb5',
  text: '#e8e3de',
  hues: ['#7fa9dc', '#86b58c', '#e0b565', '#c99ad6', '#74bcc0', '#e5867a'],
  dark: true
}

// Each test gets its own cache and queue.
beforeEach(() => {
  vi.resetModules()
  vi.doMock('mermaid', () => ({ default: tool }))
  tool.initialize.mockReset()
  tool.render.mockReset()
  tool.render.mockImplementation(async () => ({ svg: SVG() }))
})
afterEach(() => {
  vi.useRealTimers()
})

const load = () => import('./diagram')

test('draws an image that has the size of the diagram, and not markup', async () => {
  const { draw } = await load()
  const drawn = await draw('graph TD\n A-->B', colors)
  if ('error' in drawn) throw new Error(drawn.error)
  expect(drawn).toMatchObject({ width: 200, height: 100 })
  expect(drawn.svg.type).toBe('image/svg+xml')
  const text = await drawn.svg.text()
  expect(text).toContain('width="200"')
  expect(text).not.toContain('max-width')
  // Mermaid sets its colors as variables here. Without them, the lines and text have none.
  expect(text).toContain('--_l: #123456')
})

test('reads at the strict level, with the colors of the palette', async () => {
  const { draw } = await load()
  await draw('graph TD\n A-->B', colors)
  expect(tool.initialize).toHaveBeenCalledWith(
    expect.objectContaining({
      securityLevel: 'strict',
      theme: 'base',
      themeVariables: expect.objectContaining({
        darkMode: true,
        // The edge has the hue, and a tint of it fills the node.
        primaryBorderColor: '#7fa9dc',
        primaryColor: expect.stringMatching(/^#[0-9a-f]{6}$/),
        secondaryBorderColor: '#86b58c',
        textColor: '#e8e3de'
      })
    })
  )
})

test('takes the colors from the tokens, and knows light from dark', async () => {
  const { colorsOf } = await load()
  const style = (values: Record<string, string>) =>
    ({ getPropertyValue: (name: string) => ` ${values[name]} ` }) as CSSStyleDeclaration
  const tokens = {
    '--soft': '#555',
    '--text': '#222',
    '--ansi-blue': '#1f62b3',
    '--ansi-green': '#196a39',
    '--ansi-yellow': '#7a5200',
    '--ansi-magenta': '#8a3a9c',
    '--ansi-cyan': '#1b6673',
    '--ansi-red': '#b3322c'
  }
  expect(colorsOf(style({ ...tokens, '--field': '#f1ede8' }))).toMatchObject({
    background: '#f1ede8',
    soft: '#555',
    text: '#222',
    hues: ['#1f62b3', '#196a39', '#7a5200', '#8a3a9c', '#1b6673', '#b3322c'],
    dark: false
  })
  expect(colorsOf(style({ ...tokens, '--field': '#25211d' })).dark).toBe(true)
})

const css = (file: string) => readFileSync(`src/styles/${file}`, 'utf8')
const DARK = ['Umber', 'Deep water', 'Graphite', 'Krill']

test.each(PALETTES)('%s gives colors that Mermaid can use', async (palette) => {
  // Dark palettes take the terminal colors of tokens.css, the light ones those of their own block.
  const own =
    palette === 'Umber'
      ? ''
      : css('palettes.css')
          .split(`:root[data-palette='${slug(palette)}'] {`)[1]!
          .split('}')[0]!
  const light = ['Fog', 'Countershade'].includes(palette)
  const block = [
    own,
    light ? css('palettes.css').split('light palettes. */')[1]! : '',
    css('tokens.css')
  ].join('\n')
  const style = {
    getPropertyValue: (name: string) =>
      new RegExp(`${name}:\\s*([^;]+);`).exec(block)?.[1]?.trim() ?? ''
  } as CSSStyleDeclaration
  const { colorsOf } = await load()
  const { dark, hues, ...rest } = colorsOf(style)
  expect(hues).toHaveLength(6)
  for (const value of [...hues, ...Object.values(rest)]) expect(value).toMatch(/^#[0-9a-f]{3,8}$/i)
  expect(dark).toBe(DARK.includes(palette))
})

test('draws the same text and colors once, and another palette again', async () => {
  const { draw } = await load()
  await Promise.all([draw('a', colors), draw('a', colors)])
  await draw('a', colors)
  expect(tool.render).toHaveBeenCalledTimes(1)
  await draw('a', { ...colors, text: '#000', dark: false })
  expect(tool.render).toHaveBeenCalledTimes(2)
})

test('says what is wrong with text that cannot be read', async () => {
  tool.render.mockRejectedValue(new Error('Parse error on line 2\n  ^'))
  const { draw } = await load()
  expect(await draw('graph TD\n ???', colors)).toEqual({ error: 'Parse error on line 2' })
})

test('does not draw text that is too long', async () => {
  const { draw, MAX_TEXT } = await load()
  expect(await draw('a'.repeat(MAX_TEXT + 1), colors)).toEqual({
    error: 'The diagram is too long.'
  })
  expect(tool.render).not.toHaveBeenCalled()
})

test('gives an error for a diagram without a size', async () => {
  tool.render.mockResolvedValue({ svg: '<svg xmlns="http://www.w3.org/2000/svg"/>' })
  const { draw } = await load()
  expect(await draw('a', colors)).toEqual({ error: 'The diagram cannot be drawn.' })
})

test('a render that never ends gives an error, and the next one goes on', async () => {
  vi.useFakeTimers()
  tool.render.mockImplementationOnce(() => new Promise(() => {}))
  const { draw, TIMEOUT_MS } = await load()
  const slow = draw('slow', colors)
  const next = draw('next', colors)
  await vi.advanceTimersByTimeAsync(TIMEOUT_MS)
  expect(await slow).toEqual({ error: 'The diagram takes too long to draw.' })
  expect(await next).toMatchObject({ width: 200 })
})

test('a late answer is not kept, and the same diagram is drawn again later', async () => {
  vi.useFakeTimers()
  tool.render.mockImplementationOnce(() => new Promise(() => {}))
  const { draw, TIMEOUT_MS } = await load()
  const first = draw('slow', colors)
  await vi.advanceTimersByTimeAsync(TIMEOUT_MS)
  expect(await first).toHaveProperty('error')
  expect(await draw('slow', colors)).toMatchObject({ width: 200 })
  expect(tool.render).toHaveBeenCalledTimes(2)
})

test('the time does not count what it takes to load Mermaid', async () => {
  vi.useFakeTimers()
  const { TIMEOUT_MS } = await load()
  vi.doMock('mermaid', async () => {
    await new Promise((resolve) => setTimeout(resolve, TIMEOUT_MS + 1_000))
    return { default: tool }
  })
  vi.resetModules()
  const { draw } = await load()
  const drawn = draw('a', colors)
  await vi.advanceTimersByTimeAsync(TIMEOUT_MS + 1_000)
  expect(await drawn).toMatchObject({ width: 200 })
})

test('takes away what Mermaid measured with, also when the diagram is wrong', async () => {
  tool.render.mockImplementation(async (id: string) => {
    document.body.insertAdjacentHTML('beforeend', `<div id="d${id}"></div>`)
    throw new Error('Parse error')
  })
  const { draw } = await load()
  await draw('a', colors)
  expect(document.querySelector('[id^="ddiagram-"]')).toBeNull()
})

test('draws one at a time', async () => {
  let running = 0
  let most = 0
  tool.render.mockImplementation(async () => {
    most = Math.max(most, ++running)
    await new Promise((resolve) => setTimeout(resolve, 5))
    running--
    return { svg: SVG() }
  })
  const { draw } = await load()
  await Promise.all(['a', 'b', 'c'].map((text) => draw(text, colors)))
  expect(most).toBe(1)
})

test('loads Mermaid with the first diagram, and not before', async () => {
  let imports = 0
  // The factory runs when `mermaid` is imported.
  vi.doMock('mermaid', () => {
    imports++
    return { default: tool }
  })
  const { draw } = await load()
  expect(imports).toBe(0)
  await draw('a', colors)
  await draw('b', colors)
  expect(imports).toBe(1)
})

test('mixes a color into another', async () => {
  const { mix } = await load()
  expect(mix('#ffffff', '#000000', 0.5)).toBe('#808080')
  expect(mix('#102030', '#ffffff', 1)).toBe('#102030')
  expect(mix('#102030', '#ffffff', 0)).toBe('#ffffff')
})

const NODE = (shape: string, extra = '') =>
  `<g class="node default">${shape.replace('/>', ` fill="${extra || 'var(--_mb)'}" stroke="var(--_nb)"/>`)}</g>`

test('colors the nodes of a flowchart by their shape, and not those that the author colored', async () => {
  tool.render.mockResolvedValue({
    svg: `<svg xmlns="http://www.w3.org/2000/svg" aria-roledescription="flowchart-v2" viewBox="0 0 10 10"><g class="nodes">${[
      NODE('<rect x="0" y="0" width="10" height="10"/>'),
      NODE('<rect x="0" y="0" width="10" height="34" rx="17"/>'),
      NODE('<polygon points="0,-8 8,0 0,8 -8,0"/>'),
      NODE('<rect x="0" y="0" width="10" height="10"/>', '#ff0000')
    ].join('')}</g></svg>`
  })
  const { draw, mix } = await load()
  const drawn = await draw('graph TD', colors)
  if ('error' in drawn) throw new Error(drawn.error)
  const text = await drawn.svg.text()
  const [blue, green, yellow] = colors.hues
  const filled = (hue: string) => `fill="${mix(hue, colors.background, 0.38)}" stroke="${hue}"`
  expect(text).toContain(filled(blue!))
  expect(text).toContain(filled(green!))
  expect(text).toContain(filled(yellow!))
  // The one with a fill of its own keeps it, and the theme's variables are not left on the others.
  expect(text).toContain('fill="#ff0000"')
  expect(text.match(/var\(--_mb\)/g)).toBeNull()
})

test('leaves the nodes of other diagrams as the theme draws them', async () => {
  tool.render.mockResolvedValue({
    svg: `<svg xmlns="http://www.w3.org/2000/svg" aria-roledescription="sequence" viewBox="0 0 10 10">${NODE('<rect x="0" y="0" width="5" height="5"/>')}</svg>`
  })
  const { draw } = await load()
  const drawn = await draw('sequenceDiagram', colors)
  if ('error' in drawn) throw new Error(drawn.error)
  expect(await drawn.svg.text()).toContain('var(--_mb)')
})
