// Draws a Mermaid diagram as an image. The text of a diagram is not trusted, so what comes out is
// never put in the page as markup: it is a Blob that an `img` shows, and an image runs nothing and
// loads nothing.

import type { MermaidConfig } from 'mermaid'

type Mermaid = typeof import('mermaid').default

/** The colors of the window that a diagram takes, as hex. */
export interface Colors {
  background: string
  /** The edges, and text on a line. */
  soft: string
  text: string
  /** Blue, green, yellow, magenta, cyan, and red last, which says that something is wrong. */
  hues: string[]
  dark: boolean
}

export type Drawn = { svg: Blob; width: number; height: number } | { error: string }

/** More makes Mermaid slow enough to freeze the window for a diagram that nobody reads. */
export const MAX_TEXT = 20_000
const MAX_EDGES = 300
export const TIMEOUT_MS = 5_000
const CACHE_SIZE = 50
/** An image cannot use the fonts of the page. */
const FONT = 'ui-sans-serif, system-ui, -apple-system, "Segoe UI", sans-serif'

const HUES = ['blue', 'green', 'yellow', 'magenta', 'cyan', 'red']
const [BLUE, GREEN, YELLOW, MAGENTA, CYAN] = [0, 1, 2, 3, 4]

const rgb = (hex: string) => {
  const digits = hex.replace('#', '')
  const full = digits.length <= 4 ? [...digits].map((digit) => digit + digit).join('') : digits
  return [0, 2, 4].map((at) => parseInt(full.slice(at, at + 2), 16))
}

const brightness = (hex: string) => {
  const [r = 0, g = 0, b = 0] = rgb(hex)
  return (r * 299 + g * 587 + b * 114) / 1000
}

/** `part` of `color`, the rest `base`. Mermaid needs hex, so `color-mix` is not an option. */
export function mix(color: string, base: string, part: number): string {
  const [from, to] = [rgb(color), rgb(base)]
  return `#${from
    .map((value, at) => Math.round(value * part + to[at]! * (1 - part)))
    .map((value) => value.toString(16).padStart(2, '0'))
    .join('')}`
}

/** From the tokens in effect, which depend on the palette. */
export function colorsOf(style: CSSStyleDeclaration): Colors {
  const token = (name: string) => style.getPropertyValue(name).trim()
  const background = token('--field')
  return {
    background,
    soft: token('--soft'),
    text: token('--text'),
    hues: HUES.map((name) => token(`--ansi-${name}`)),
    dark: brightness(background) < 128
  }
}

/** A node: the hue shows in its edge, and a tint of it fills the node, so that the text reads. */
const tintOf = ({ background }: Colors, hue: string, part = 0.38) => mix(hue, background, part)

export function configOf(colors: Colors): MermaidConfig {
  const { background, hues, text } = colors
  const [blue, green, yellow, magenta] = hues as [string, string, string, string]
  const tint = (hue: string, part?: number) => tintOf(colors, hue, part)
  // For what has no edge, such as the slices of a pie.
  const slices = Array.from({ length: 12 }, (_, at) =>
    tint(hues[at % hues.length]!, at < 6 ? 0.65 : 0.4)
  )
  return {
    startOnLoad: false,
    securityLevel: 'strict',
    theme: 'base',
    fontFamily: FONT,
    maxTextSize: MAX_TEXT,
    maxEdges: MAX_EDGES,
    flowchart: { useMaxWidth: false },
    themeVariables: {
      darkMode: colors.dark,
      background,
      fontFamily: FONT,
      primaryColor: tint(blue),
      primaryBorderColor: blue,
      primaryTextColor: text,
      secondaryColor: tint(green),
      secondaryBorderColor: green,
      secondaryTextColor: text,
      tertiaryColor: tint(magenta),
      tertiaryBorderColor: magenta,
      tertiaryTextColor: text,
      lineColor: colors.soft,
      textColor: text,
      mainBkg: tint(blue),
      nodeBorder: blue,
      clusterBkg: tint(green, 0.16),
      clusterBorder: green,
      titleColor: text,
      edgeLabelBackground: background,
      noteBkgColor: tint(yellow),
      noteBorderColor: yellow,
      noteTextColor: text,
      actorBkg: tint(blue),
      actorBorder: blue,
      actorTextColor: text,
      actorLineColor: colors.soft,
      signalColor: colors.soft,
      signalTextColor: text,
      labelBoxBkgColor: tint(green),
      labelBoxBorderColor: green,
      labelTextColor: text,
      pieStrokeColor: background,
      pieSectionTextColor: text,
      pieTitleTextColor: text,
      pieLegendTextColor: text,
      ...Object.fromEntries(
        slices.flatMap((color, at) => [
          [`pie${at + 1}`, color],
          [`cScale${at}`, color],
          [`cScaleLabel${at}`, text]
        ])
      )
    }
  }
}

let loaded: Promise<Mermaid> | undefined
/** Only when the first diagram is there. */
const mermaid = () => (loaded ??= import('mermaid').then((module) => module.default))

/** Mermaid draws one at a time. */
let queue: Promise<unknown> = Promise.resolve()
let counter = 0
const cache = new Map<string, Promise<Drawn>>()

/** Never throws. The same text and colors are drawn once. */
export function draw(source: string, colors: Colors): Promise<Drawn> {
  if (source.length > MAX_TEXT) return Promise.resolve({ error: 'The diagram is too long.' })
  const key = JSON.stringify([source, colors])
  const known = cache.get(key)
  if (known) {
    cache.delete(key)
    cache.set(key, known)
    return known
  }
  const drawn = enqueue(source, colors)
  cache.set(key, drawn)
  if (cache.size > CACHE_SIZE) cache.delete(cache.keys().next().value!)
  void drawn.then((answer) => {
    // These may come out differently the next time: a slow first start, or a busy computer.
    if ('error' in answer && LATER.has(answer.error)) cache.delete(key)
  })
  return drawn
}

const NOT_LOADED = 'Mermaid could not be loaded.'
const TIMED_OUT = 'The diagram takes too long to draw.'
const LATER = new Set([NOT_LOADED, TIMED_OUT])

function enqueue(source: string, colors: Colors): Promise<Drawn> {
  const turn = queue.then(() => run(source, colors))
  // A render that never ends must not hold up the others.
  queue = turn
  return turn
}

/** The time is for drawing. Loading Mermaid takes what it takes. */
async function run(source: string, colors: Colors): Promise<Drawn> {
  let tool: Mermaid
  try {
    tool = await mermaid()
  } catch {
    loaded = undefined
    return { error: NOT_LOADED }
  }
  return withTimeout(render(tool, source, colors))
}

function withTimeout(drawn: Promise<Drawn>): Promise<Drawn> {
  let timer: ReturnType<typeof setTimeout>
  const late = new Promise<Drawn>((resolve) => {
    timer = setTimeout(() => resolve({ error: TIMED_OUT }), TIMEOUT_MS)
  })
  return Promise.race([drawn, late]).finally(() => clearTimeout(timer))
}

/** Cannot be stopped when it is late, so it may still run while the next one starts. */
async function render(tool: Mermaid, source: string, colors: Colors): Promise<Drawn> {
  const id = `diagram-${++counter}`
  try {
    tool.initialize(configOf(colors))
    const { svg } = await tool.render(id, source)
    return sized(svg, colors)
  } catch (error) {
    return { error: firstLine(error) }
  } finally {
    // Mermaid leaves the element that it measured with when a diagram fails.
    document.getElementById(`d${id}`)?.remove()
  }
}

const firstLine = (error: unknown) =>
  (error instanceof Error ? error.message : String(error))
    .split('\n')
    .find((line) => line.trim()) ?? 'The diagram cannot be read.'

/**
 * An image needs a size of its own, and Mermaid gives a width of 100%. The text is read only for
 * that. What is shown is its serialization, as a file.
 */
function sized(svg: string, colors: Colors): Drawn {
  const root = new DOMParser().parseFromString(svg, 'image/svg+xml').documentElement
  if (root.localName !== 'svg' || root.querySelector('parsererror'))
    return { error: 'The diagram cannot be drawn.' }
  const box = root
    .getAttribute('viewBox')
    ?.split(/[\s,]+/)
    .map(Number)
  const [width, height] = [box?.[2], box?.[3]]
  if (!width || !height || !Number.isFinite(width) || !Number.isFinite(height))
    return { error: 'The diagram cannot be drawn.' }
  root.setAttribute('width', String(width))
  root.setAttribute('height', String(height))
  // The colors are variables in the style. Only the width that it gives is not wanted.
  const style = (root.getAttribute('style') ?? '')
    .split(';')
    .filter((rule) => rule.trim() && !/^\s*max-width\s*:/i.test(rule))
    .join(';')
  if (style) root.setAttribute('style', style)
  else root.removeAttribute('style')
  if (root.getAttribute('aria-roledescription')?.startsWith('flowchart')) byShape(root, colors)
  const text = new XMLSerializer().serializeToString(root)
  return { svg: new Blob([text], { type: 'image/svg+xml' }), width, height }
}

/**
 * A flowchart has one color for all nodes, so that shapes say little. Here a shape says what it is
 * for: a decision is yellow, a start or end green. Only nodes that the author has not colored
 * change, since those have the theme's variables for their fill.
 */
function byShape(root: Element, colors: Colors): void {
  for (const node of root.querySelectorAll('g.node')) {
    const shapes = [...node.children].filter((child) =>
      ['rect', 'circle', 'ellipse', 'polygon', 'path'].includes(child.localName)
    )
    const body = shapes.find((shape) => shape.getAttribute('fill') === 'var(--_mb)')
    if (!body) continue
    const hue = colors.hues[hueOf(body)]!
    body.setAttribute('fill', tintOf(colors, hue))
    for (const shape of shapes)
      if (shape.getAttribute('stroke') === 'var(--_nb)') shape.setAttribute('stroke', hue)
  }
}

function hueOf(shape: Element): number {
  const number = (name: string) => Number(shape.getAttribute(name))
  switch (shape.localName) {
    case 'circle':
    case 'ellipse':
      return GREEN
    case 'rect': {
      const corner = number('rx')
      if (!corner) return BLUE
      // Round ends are a start or an end. Slightly round corners are a step like any other.
      return corner >= number('height') / 2 - 1 ? GREEN : CYAN
    }
    case 'polygon':
      return isDiamond(shape) ? YELLOW : MAGENTA
    default:
      return MAGENTA
  }
}

/** Four points, one on each axis. */
function isDiamond(shape: Element): boolean {
  const points = (shape.getAttribute('points') ?? '').split(' ').map((point) => point.split(','))
  return points.length === 4 && points.every(([x, y]) => Number(x) === 0 || Number(y) === 0)
}
