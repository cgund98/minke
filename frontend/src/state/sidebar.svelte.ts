import { SvelteSet } from 'svelte/reactivity'
import type { FilePlace } from './file-links'

export type ToolId =
  'changes' | 'files' | 'branch' | 'activity' | 'terminal' | 'review' | 'environment'
/** A window in the sidebar. Each open file and each terminal is one of its own. */
export type WindowId =
  Exclude<ToolId, 'terminal'> | `file:${string}` | SkillWindow | AttachmentWindow | TerminalWindow
/** The SKILL.md of a skill, by the skill's name. It need not be in the worktree. */
type SkillWindow = `skill:${string}`

/** The ID of a file that was sent, and its name, so that its tab has one before it is read. */
type AttachmentWindow = `attachment:${string}/${string}`

/** The number of a terminal, which people see, and its ID. */
export type TerminalWindow = `terminal:${number}/${string}`

export const isFile = (id: WindowId): id is `file:${string}` => id.startsWith('file:')
export const pathOf = (id: `file:${string}`): string => id.slice('file:'.length)

export const isSkill = (id: WindowId): id is SkillWindow => id.startsWith('skill:')
export const skillOf = (id: SkillWindow): string => id.slice('skill:'.length)

export const isAttachment = (id: WindowId): id is AttachmentWindow => id.startsWith('attachment:')
export const attachmentWindow = ({ id, name }: { id: string; name: string }): AttachmentWindow =>
  `attachment:${id}/${name}`
export function attachmentOf(id: AttachmentWindow): { id: string; name: string } {
  const at = id.indexOf('/')
  return { id: id.slice('attachment:'.length, at), name: id.slice(at + 1) }
}

export const isTerminal = (id: WindowId): id is TerminalWindow => id.startsWith('terminal:')
export const terminalWindow = ({ id, number }: { id: string; number: number }): TerminalWindow =>
  `terminal:${number}/${id}`
export function terminalOf(window: TerminalWindow): { id: string; number: number } {
  const at = window.indexOf('/')
  return { id: window.slice(at + 1), number: Number(window.slice('terminal:'.length, at)) }
}

/** The name in `toggled` of a folder in Files. */
export const folderKey = (path: string): string => `dir:${path}`

/** Tabs over one window. */
export class Pane {
  tabs = $state.raw<WindowId[]>([])
  active = $state.raw<WindowId>()

  /** Puts a tab before another, or last, and brings it to the front. */
  add(id: WindowId, before?: WindowId): void {
    if (id !== before) {
      const rest = this.tabs.filter((tab) => tab !== id)
      const at = before ? rest.indexOf(before) : -1
      this.tabs = at < 0 ? [...rest, id] : [...rest.slice(0, at), id, ...rest.slice(at)]
    }
    this.active = id
  }

  drop(id: WindowId): void {
    const at = this.tabs.indexOf(id)
    if (at < 0) return
    this.tabs = this.tabs.filter((tab) => tab !== id)
    if (this.active === id) this.active = this.tabs[at] ?? this.tabs[at - 1]
  }

  /** Puts another tab in the place of one. */
  replace(id: WindowId, by: WindowId): void {
    this.tabs = this.tabs.map((tab) => (tab === id ? by : tab))
    if (this.active === id) this.active = by
  }

  /** Moves a tab one place left or right. */
  shift(id: WindowId, by: -1 | 1): void {
    const at = this.tabs.indexOf(id)
    const other = this.tabs[at + by]
    if (at < 0 || !other) return
    this.tabs = this.tabs.map((tab) => (tab === id ? other : tab === other ? id : tab))
  }
}

/** Which changes the Changes window shows: these, or one commit's by its hash. */
export type Scope = 'all' | 'uncommitted' | 'push' | (string & {})

/** The windows a session has open, and how the person left them. */
export class Sidebar {
  open = $state(false)
  top = $state.raw(new Pane())
  /** Shows only while it holds a tab. */
  bottom = $state.raw(new Pane())

  scope = $state<Scope>('all')
  /** The file that Changes has to scroll to. */
  target = $state.raw<string>()
  /** The line that a file's window has to scroll to. */
  place = $state.raw<FilePlace>()
  /** Parts that are not as they start, folded or unfolded. Each window prefixes its own. */
  toggled = new SvelteSet<string>()
  /** Markdown files that show their source. */
  sources = new SvelteSet<string>()
  /** A terminal that takes the keyboard as soon as it can. */
  entering = $state.raw<TerminalWindow>()
  /** Which arrow has just brought a picture, 0 for the previous one. Nothing on screen reads it. */
  stepped?: 0 | 1
  /** How far each window is scrolled. Nothing on screen reads it. */
  // eslint-disable-next-line svelte/prefer-svelte-reactivity -- nothing on screen reads it
  readonly scrolled = new Map<string, number>()

  readonly #onclose?: (id: WindowId) => void

  /** `onclose` hears of windows that the person closes, and not of those that move. */
  constructor(onclose?: (id: WindowId) => void) {
    this.#onclose = onclose
  }

  readonly terminals = $derived([...this.top.tabs, ...this.bottom.tabs].filter(isTerminal))

  paneOf(id: WindowId): Pane | undefined {
    return [this.top, this.bottom].find((pane) => pane.tabs.includes(id))
  }

  /** Whether a window is on screen, not behind another. */
  shows(id: WindowId): boolean {
    return this.open && this.paneOf(id)?.active === id
  }

  /** Opens a window, in `pane` unless it is already open somewhere. */
  show(id: WindowId, pane = this.top): void {
    const place = this.paneOf(id) ?? pane
    if (place.tabs.includes(id)) place.active = id
    else place.add(id)
    this.open = true
  }

  /** Opens what was chosen from a list, and returns its window. A terminal is a new one each time. */
  showTool(tool: ToolId, pane = this.top): WindowId {
    if (tool !== 'terminal') {
      this.show(tool, pane)
      return tool
    }
    const taken = this.terminals.map((window) => terminalOf(window).number)
    let number = 1
    while (taken.includes(number)) number++
    const id = terminalWindow({ id: crypto.randomUUID(), number })
    this.show(id, pane)
    return id
  }

  /** Opens Changes at a file. */
  showChange(path: string, scope: Scope = 'all'): void {
    this.scope = scope
    this.toggled.delete(`diff:${path}`)
    this.target = path
    this.show('changes')
  }

  /** Opens a file in a window of its own, at a line if there is one. */
  showFile(place: FilePlace, pane = this.top): void {
    this.place = place.line ? place : undefined
    this.show(`file:${place.path}`, pane)
  }

  close(id: WindowId): void {
    this.paneOf(id)?.drop(id)
    this.#settle()
    this.#onclose?.(id)
  }

  /** Shows a window in the place of another. If it is open elsewhere, it moves. */
  replace(id: WindowId, by: WindowId): void {
    if (id === by) return
    this.paneOf(by)?.drop(by)
    this.paneOf(id)?.replace(id, by)
    this.#settle()
  }

  /** Puts a tab in a pane, before another tab or last. */
  move(id: WindowId, to: Pane, before?: WindowId): void {
    const from = this.paneOf(id)
    if (from !== to) from?.drop(id)
    to.add(id, before)
    this.#settle()
  }

  toggle(key: string): void {
    if (!this.toggled.delete(key)) this.toggled.add(key)
  }

  /** An empty pane gives its place to the other. */
  #settle(): void {
    if (this.top.tabs.length || !this.bottom.tabs.length) return
    const { top, bottom } = this
    this.top = bottom
    this.bottom = top
  }
}

export const NAVBAR_WIDTH = 228
const CHAT_MIN = 440
export const SIDE_MIN = 360
const SIDE_WIDTH = 480
export const PANE_MIN = 140
const PANE_HEIGHT = 300

/** How large the sidebar is. The same for every session. */
export class SidebarSize {
  /** The size of the whole window. */
  outer = $state({ width: 1280, height: 820 })
  /** Asked for by the person. */
  filled = $state(false)
  #width = $state(SIDE_WIDTH)
  #height = $state(PANE_HEIGHT)

  widthMax = $derived(this.outer.width - NAVBAR_WIDTH - CHAT_MIN)
  heightMax = $derived(Math.max(PANE_MIN, this.outer.height - 240))
  /** Too narrow for a chat and a sidebar side by side. */
  cramped = $derived(this.widthMax < SIDE_MIN)
  /** The sidebar covers the chat. */
  fills = $derived(this.filled || this.cramped)

  /** The chat keeps its smallest width, whatever was asked for. */
  get width(): number {
    return Math.max(SIDE_MIN, Math.min(this.#width, this.widthMax))
  }
  set width(width: number) {
    this.#width = Math.max(SIDE_MIN, Math.min(width, this.widthMax))
  }

  get height(): number {
    return Math.max(PANE_MIN, Math.min(this.#height, this.heightMax))
  }
  set height(height: number) {
    this.#height = Math.max(PANE_MIN, Math.min(height, this.heightMax))
  }

  resetWidth(): void {
    this.#width = SIDE_WIDTH
  }
  resetHeight(): void {
    this.#height = PANE_HEIGHT
  }
}
