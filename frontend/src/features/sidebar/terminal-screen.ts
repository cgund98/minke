// Loaded when a terminal is first shown, because xterm.js is large.
import { FitAddon } from '@xterm/addon-fit'
import { Terminal, type ITheme } from '@xterm/xterm'
import '@xterm/xterm/css/xterm.css'
import { openInBrowser } from '../../infra/shell'
import type { Screen } from '../../state/live-terminal.svelte'

const ANSI = ['black', 'red', 'green', 'yellow', 'blue', 'magenta', 'cyan', 'white'] as const

interface Options {
  /** What it is called, and how the keyboard gets out. */
  label: string
  ontype: (bytes: Uint8Array) => void
  onresize: (size: Screen['size']) => void
  /** The person wants to go back to the tabs. */
  onleave: () => void
}

export interface TerminalScreen extends Screen {
  focus: () => void
  /** Reads the colors of the palette again. */
  recolor: () => void
  /** Turns the text for screen readers on or off. */
  setReadable: (on: boolean) => void
  dispose: () => void
}

export function terminalScreen(
  element: HTMLElement,
  { label, ontype, onresize, onleave }: Options
): TerminalScreen {
  const terminal = new Terminal({
    theme: themeOf(element),
    fontFamily: getComputedStyle(element).getPropertyValue('--mono'),
    fontSize: 12,
    lineHeight: 1.3,
    cursorBlink: false,
    scrollback: 5000,
    // Programs choose colors for a background that they do not know.
    minimumContrastRatio: 4.5,
    // A program can print a link. It opens as one in the chat does.
    linkHandler: { activate: (_event, url) => void openInBrowser(url) }
  })
  const fit = new FitAddon()
  terminal.loadAddon(fit)
  terminal.open(element)
  terminal.textarea?.setAttribute('aria-label', label)
  fit.fit()

  // A key that takes the focus elsewhere is let go there. Until xterm.js hears of that, it drops
  // text that comes without a key, such as from the emoji picker.
  terminal.textarea?.addEventListener('blur', ({ target }) =>
    target?.dispatchEvent(new KeyboardEvent('keyup'))
  )
  terminal.attachCustomKeyEventHandler((event) => {
    if (event.type === 'keyup' && !event.isTrusted) return false // The one above.
    if (event.metaKey && event.key.toLowerCase() === 'k') return false // The search.
    if (event.key !== 'Tab' || !event.ctrlKey || !event.shiftKey) return true
    event.preventDefault()
    if (event.type === 'keydown') onleave()
    return false
  })
  const encoder = new TextEncoder()
  terminal.onData((text) => ontype(encoder.encode(text)))
  // Bytes that are no text, such as where the mouse is.
  terminal.onBinary((text) => ontype(Uint8Array.from(text, (letter) => letter.charCodeAt(0))))
  terminal.onResize(({ cols, rows }) => onresize({ columns: cols, rows }))
  // In the next frame: a new size changes the page, which an observer must not do at once.
  let frame = 0
  const observer = new ResizeObserver(() => {
    cancelAnimationFrame(frame)
    frame = requestAnimationFrame(() => fit.fit())
  })
  observer.observe(element)

  return {
    get size() {
      return { columns: terminal.cols, rows: terminal.rows }
    },
    // In its turn: a reset at once would leave what still waits to be drawn, and that would come after.
    clear: () => terminal.write('', () => terminal.reset()),
    draw: (bytes, done) => terminal.write(bytes, done),
    focus: () => terminal.focus(),
    recolor: () => (terminal.options.theme = themeOf(element)),
    setReadable: (on) => (terminal.options.screenReaderMode = on),
    dispose() {
      observer.disconnect()
      cancelAnimationFrame(frame)
      terminal.dispose()
    }
  }
}

/** xterm.js takes colors, not names. */
function themeOf(element: HTMLElement): ITheme {
  const style = getComputedStyle(element)
  const color = (name: string) => style.getPropertyValue(name).trim()
  const colors = ANSI.flatMap((name) => [
    [name, color(`--ansi-${name}`)],
    [`bright${name[0]!.toUpperCase()}${name.slice(1)}`, color(`--ansi-bright-${name}`)]
  ])
  return {
    ...Object.fromEntries(colors),
    background: color('--input'),
    foreground: color('--text'),
    cursor: color('--accent'),
    cursorAccent: color('--input'),
    selectionBackground: `${color('--accent')}55`
  }
}
