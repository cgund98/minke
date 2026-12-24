import { untrack } from 'svelte'
import { SvelteMap, SvelteSet } from 'svelte/reactivity'
import type { Call, CallDetail, CallGroup } from './calls'
import type { Sidebar } from './sidebar.svelte'

/** Which calls the window lists. */
export const FILTERS = {
  'All calls': () => true,
  Commands: ({ kind }) => kind === 'command',
  Edits: ({ kind }) => kind === 'edit',
  'Reads and searches': ({ kind }) => ['read', 'search', 'web'].includes(kind),
  Failed: ({ state }) => state === 'failed'
} satisfies Record<string, (call: Call) => boolean>
export type Filter = keyof typeof FILTERS

export interface SubagentWork {
  calls: Call[]
  /** What it has said since the last call. */
  said?: string
}

/** Where the calls of a session come from. What it returns nothing for could not be read. */
export interface CallSource {
  /** Those that are loaded, without the calls of subagents. */
  readonly groups: CallGroup[]
  /** There are earlier ones. */
  readonly hasOlder: boolean
  /** Claude works, or waits for the person. A subagent in the background may go on. */
  readonly working: boolean
  /** Whether it has loaded any. */
  loadOlder: () => Promise<boolean>
  detail: (call: Call) => Promise<CallDetail | undefined>
  /** What the subagent of a call has done so far. */
  inner: (call: Call) => Promise<SubagentWork | undefined>
  /** The keys of all calls with a text in their whole input or output. */
  find: (text: string) => Promise<string[] | undefined>
}

/** How often the calls of a subagent that works are read. */
export const POLL_MS = 2_000
/** How long the person has to pause while typing before the API searches. */
export const FIND_MS = 200
/** How long after a call has ended the API searches again. The CLI saves the output meanwhile. */
export const FIND_AGAIN_MS = 1_000
/** How often the calls of a subagent that has ended are read before those that miss are given up. */
const SAVE_READS = 5

/** The Activity window of a session, and the lists of calls in its chat, which follow each other. */
export class Activity {
  /** The call that the person chose. */
  pick = $state.raw<string>()
  filter = $state<Filter>('All calls')
  /** The window's own list shows. */
  listed = $state(false)
  /** Calls whose groups are open in the chat. One of a group is enough. */
  readonly unfolded = new SvelteSet<string>()
  /** Long parts that show in full, by a name that the part chooses. */
  readonly whole = new SvelteSet<string>()
  /** Calls that show as they were exchanged with the tool. */
  readonly raw = new SvelteSet<string>()
  /** What the chat has to scroll to: a call, or the summary of its group. */
  target = $state.raw<{ key: string; focus: boolean; isGroup?: boolean }>()
  /** The window has to take the focus. */
  wantsFocus = $state(false)

  #words = $state('')
  /** What the API has found, for these words. */
  #found = $state.raw<{ words: string; keys: Set<string> }>()
  /** The words that the API could not look for. */
  #unsearched = $state.raw<string>()
  #timer?: ReturnType<typeof setTimeout>
  #searches = 0
  /** How many calls had ended at the last search. */
  #searchedCalls = 0
  /** By the key of the subagent's call. */
  readonly #inner = new SvelteMap<string, SubagentWork>()
  readonly #source: CallSource
  readonly #sidebar: Sidebar

  constructor(source: CallSource, sidebar: Sidebar) {
    this.#source = source
    this.#sidebar = sidebar
  }

  /** Every group, with the calls of subagents after the one that started them. */
  readonly groups = $derived.by((): CallGroup[] =>
    this.#source.groups.map(({ key, calls }) => ({
      key,
      calls: calls.flatMap((call) => [call, ...this.innerOf(call)])
    }))
  )
  readonly all = $derived(this.groups.flatMap(({ calls }) => calls))
  /** What the filter and the search leave. */
  readonly found = $derived.by((): CallGroup[] =>
    this.groups
      .map(({ key, calls }) => ({ key, calls: calls.filter((call) => this.#lists(call)) }))
      .filter(({ calls }) => calls.length)
  )
  readonly calls = $derived(this.found.flatMap(({ calls }) => calls))
  /** The call that the window shows in full. */
  readonly current = $derived(this.calls.find(({ key }) => key === this.pick) ?? this.calls[0])
  /** Its place among `calls`, or -1. */
  readonly index = $derived(this.current ? this.calls.indexOf(this.current) : -1)
  /** The call to mark in the chat, while the window shows it. */
  readonly marked = $derived.by(() => (this.#sidebar.shows('activity') ? this.current : undefined))

  get hasOlder(): boolean {
    return this.#source.hasOlder
  }
  loadOlder(): Promise<boolean> {
    this.pick = this.current?.key // Or the first of the earlier ones would be the current one.
    return this.#source.loadOlder()
  }

  get words(): string {
    return this.#words
  }
  /** Looks for a text. What is loaded is searched at once, and whole outputs a little later. */
  set words(words: string) {
    this.#words = words
    this.#findIn(FIND_MS)
  }
  /** Only the start of a long output was searched, because the API did not answer. */
  get searchFailed(): boolean {
    const words = this.#words.trim()
    return !!words && this.#unsearched === words
  }

  readonly #ended = $derived(this.all.filter(({ result }) => result).length)
  /** Looks again when a call has ended, whose output may have the words. Call it in an effect. */
  findAgain(): void {
    if (this.#ended !== this.#searchedCalls) untrack(() => this.#findIn(FIND_AGAIN_MS))
  }

  #findIn(ms: number) {
    clearTimeout(this.#timer)
    this.#searchedCalls = this.#ended
    const words = this.#words.trim()
    if (words) this.#timer = setTimeout(() => void this.#find(words), ms)
  }

  async #find(words: string) {
    const search = ++this.#searches
    const keys = await this.#source.find(words)
    if (search !== this.#searches || words !== this.#words.trim()) return
    this.#unsearched = keys ? undefined : words
    // eslint-disable-next-line svelte/prefer-svelte-reactivity -- it is never changed, only replaced
    if (keys) this.#found = { words, keys: new Set(keys) }
  }

  #lists(call: Call): boolean {
    if (!FILTERS[this.filter](call)) return false
    const words = this.#words.trim()
    if (!words) return true
    const { name, title, description, result } = call
    return (
      [name, title, description, result?.output ?? '']
        .join('\n')
        .toLowerCase()
        .includes(words.toLowerCase()) ||
      // While someone types on, what was found for the text so far is not shown.
      (this.#found?.words === words && this.#found.keys.has(call.key))
    )
  }

  innerOf(call: Call): Call[] {
    return this.#inner.get(call.key)?.calls ?? []
  }
  /** What a subagent has said since its last call. Its answer, once it has ended. */
  saidBy(call: Call): string {
    return this.#inner.get(call.key)?.said ?? ''
  }

  /** Whether a group is open in the chat. Its key changes when earlier calls of it are loaded. */
  isUnfolded({ calls }: CallGroup): boolean {
    return calls.some(({ key }) => this.unfolded.has(key))
  }
  fold({ key, calls }: CallGroup, open: boolean): void {
    if (open) this.unfolded.add(key)
    else for (const call of calls) this.unfolded.delete(call.key)
  }
  /** Whether an open group shows all of its calls, however many. */
  showsAll({ calls }: CallGroup): boolean {
    return calls.some(({ key }) => this.whole.has(`list:${key}`))
  }
  showAll({ key }: Pick<CallGroup, 'key'>): void {
    this.whole.add(`list:${key}`)
  }

  /** Shows a call in the window. One that the filter or the search would hide ends both. */
  show(key: string): void {
    if (!this.calls.some((call) => call.key === key)) {
      this.filter = 'All calls'
      this.words = ''
    }
    this.pick = key
    this.wantsFocus = true
    this.#sidebar.show('activity')
  }

  /**
   * Shows the call before or after, and has the chat follow. Before the first one, it loads earlier
   * messages until there is a call that the window lists.
   */
  async step(by: -1 | 1): Promise<void> {
    if (by < 0 && this.index < 1 && this.hasOlder) return this.#stepToOlder()
    const next = this.calls[this.index + by]
    if (next) this.choose(next.key)
  }

  async #stepToOlder() {
    const { filter, words } = this
    const from = this.current?.key
    let before: Call | undefined
    while (!before && this.hasOlder) {
      if (!(await this.loadOlder())) return
      // The person has gone on.
      if (this.pick !== from || this.filter !== filter || this.words !== words) return
      before = from ? this.calls[this.index - 1] : this.calls.at(-1)
    }
    if (before) this.choose(before.key)
  }

  /** Shows a call that the window lists. */
  choose(key: string): void {
    this.pick = key
    this.target = { key, focus: false }
  }

  /**
   * Leads back to a group in the chat, at the call that the window shows if it is in there.
   * `closes`: there is no room for the chat beside the sidebar.
   */
  goTo(group: string, closes: boolean): void {
    if (closes) this.#sidebar.open = false
    this.unfolded.add(group)
    const { current } = this
    const isIn = this.groups.some(
      ({ key, calls }) => key === group && calls.some((call) => call.key === current?.key)
    )
    if (isIn) this.showAll({ key: group })
    this.target = isIn
      ? { key: current!.key, focus: true }
      : { key: group, focus: true, isGroup: true }
  }

  detailOf(call: Call): Promise<CallDetail | undefined> {
    return this.#source.detail(call)
  }

  /** What `follow` depends on. It does not change with every word that Claude writes. */
  readonly #subagents = $derived.by(() =>
    this.#source.groups
      .flatMap(({ calls }) => calls)
      .filter(({ kind }) => kind === 'agent')
      .map((call) => `${call.key}:${this.goesOn(call)}`)
      .join()
  )

  /** Whether a subagent may do more. In the background, it goes on after its call has ended. */
  goesOn({ state, result }: Call): boolean {
    return state === 'running' || (!!result?.background && this.#source.working)
  }

  /** Those whose calls are all known. One in the background never is: nothing says that it ended. */
  // eslint-disable-next-line svelte/prefer-svelte-reactivity -- nothing on screen reads it
  readonly #complete = new Set<string>()
  /** How often one that has ended was read. */
  // eslint-disable-next-line svelte/prefer-svelte-reactivity -- nothing on screen reads it
  readonly #reads = new Map<string, number>()

  /** Notes that the calls of a subagent were read, and returns whether to read them again. */
  #readsAgain(call: Call, known: number): boolean {
    if (this.goesOn(call)) return true
    if (call.result?.background) return false
    const reads = (this.#reads.get(call.key) ?? 0) + 1
    this.#reads.set(call.key, reads)
    // The CLI may not have saved the last ones yet.
    if (known < (call.result?.calls ?? 0) && reads < SAVE_READS) return true
    this.#complete.add(call.key)
    return false
  }

  /**
   * Reads what subagents have done, as long as the window shows. Call it in an effect. Returns what
   * ends it.
   */
  follow(): () => void {
    void this.#subagents
    let timer: ReturnType<typeof setTimeout> | undefined
    let isOver = false
    const read = async () => {
      const calls = this.#source.groups
        .flatMap(({ calls }) => calls)
        .filter(({ key, kind }) => kind === 'agent' && !this.#complete.has(key))
      let again = false
      for (const call of calls) {
        const inner = await this.#source.inner(call)
        if (isOver) return
        if (inner) this.#inner.set(call.key, inner)
        if (inner ? this.#readsAgain(call, inner.calls.length) : this.goesOn(call)) again = true
      }
      if (again) timer = setTimeout(() => void read(), POLL_MS)
    }
    untrack(() => void read())
    return () => {
      isOver = true
      clearTimeout(timer)
    }
  }
}
