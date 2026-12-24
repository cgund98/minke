<script lang="ts">
  import { tick, untrack } from 'svelte'
  import type { Activity } from '../../state/activity.svelte'
  import { copyOf, factsOf, verbOf, type Call, type CallDetail } from '../../state/calls'
  import type { FilePlace } from '../../state/file-links'
  import CallBody from './CallBody.svelte'
  import CallName from './CallName.svelte'
  import { markWords } from './found-words'

  interface Props {
    activity: Activity
    call: Call
    /** Whether the window's list of calls shows beside it. */
    listed: boolean
    folder: string
    onfile: (place: FilePlace) => void
    /** What scrolls. */
    element?: HTMLElement
  }

  let { activity, call, listed, folder, onfile, element = $bindable() }: Props = $props()

  /** The stream can be ahead of what the CLI has saved. */
  const TRIES = 5
  const WAIT_MS = 500

  let loaded = $state.raw<{ key: string; detail: CallDetail; problem?: string }>()

  // The chat makes new calls for every word that Claude writes. These stay the same.
  const key = $derived(call.key)
  const { state: callState } = $derived(call)
  $effect(() => {
    void [key, callState]
    let isOver = false
    void untrack(async () => {
      const wanted = call
      let detail: CallDetail | undefined
      for (let i = 0; i < TRIES; i++) {
        detail = await activity.detailOf(wanted)
        if (isOver) return
        if (detail && (detail.result || !wanted.result)) break
        // Until then, what the chat has of it is better than nothing.
        loaded = { key, detail: { input: detail?.input ?? '', result: wanted.result } }
        await new Promise((resolve) => setTimeout(resolve, WAIT_MS))
        if (isOver) return
      }
      const isAll = detail && (detail.result || !wanted.result)
      loaded = isAll
        ? { key, detail: detail! }
        : {
            key,
            detail: { input: detail?.input ?? '', result: wanted.result },
            problem: 'All of this call could not be read. What follows may be cut.'
          }
      await tick()
      if (isOver || !element) return
      // A command that failed says why at its end.
      if (!activity.words.trim())
        element.scrollTop =
          callState === 'failed' && call.kind === 'command' ? element.scrollHeight : 0
    })
    return () => (isOver = true)
  })

  const shown = $derived(loaded?.key === key ? loaded : undefined)
  const raw = $derived(activity.raw.has(key))
  /** With no list beside it, a call needs a name, unless its own text starts with it. */
  const named = $derived(
    !listed &&
      (!!call.path || !!call.attachment || call.kind === 'agent' || call.title.includes('\n'))
  )
  const canOpen = $derived(!!call.path && !call.path.startsWith('/'))

  let copied = $state(false)
  let timer: ReturnType<typeof setTimeout>
  async function copy() {
    if (!shown) return
    const { detail } = shown
    const said = !raw && detail.result?.background ? activity.saidBy(call) : undefined
    await navigator.clipboard.writeText(said ?? copyOf(call, detail, raw))
    copied = true
    clearTimeout(timer)
    timer = setTimeout(() => (copied = false), 1_400)
  }
</script>

{#if named}<p class="name">{verbOf(call)} <CallName {call} /></p>{/if}
<div class="top">
  <span class="facts">{factsOf(call).join(' · ')}</span>
  {#if canOpen}
    <button type="button" onclick={() => onfile({ path: call.path! })}>Open file</button>
  {/if}
  <button type="button" disabled={!shown} onclick={copy}>{copied ? 'Copied' : 'Copy'}</button>
  <button
    type="button"
    aria-pressed={raw}
    title="Exactly what was sent and returned"
    onclick={() => {
      if (!activity.raw.delete(key)) activity.raw.add(key)
    }}
  >
    Raw
  </button>
</div>
<!-- It takes focus so that the keyboard can scroll it. -->
<!-- svelte-ignore a11y_no_noninteractive_tabindex -->
<div
  class="body"
  role="region"
  aria-label="The call in full"
  aria-busy={!shown}
  tabindex="0"
  bind:this={element}
  {@attach shown && markWords(raw ? '' : activity.words.trim())}
>
  {#if shown?.problem}<p class="problem">{shown.problem}</p>{/if}
  {#if shown}
    <CallBody {activity} {call} detail={shown.detail} withInner={!listed} {folder} {onfile} />
  {/if}
</div>

<style>
  .name {
    flex: none;
    margin: 0;
    padding: 9px 12px 0;
    color: var(--muted);
    overflow-wrap: anywhere;
  }

  .top {
    display: flex;
    flex: none;
    align-items: center;
    gap: 2px;
    min-height: 36px;
    padding: 0 8px 0 12px;
    border-bottom: 1px solid var(--line);
    color: var(--muted);
    font-size: 12px;
  }

  .facts {
    flex: 1;
    min-width: 0;
    overflow: hidden;
    font-variant-numeric: tabular-nums;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  button {
    flex: none;
    height: 22px;
    padding: 0 7px;
    border-radius: 5px;
  }

  button:hover {
    background: var(--veil);
    color: var(--text);
  }

  button[aria-pressed='true'] {
    background: var(--active);
    color: var(--text);
  }

  .body {
    flex: 1;
    min-height: 0;
    overflow: hidden auto;
    scrollbar-color: var(--send) transparent;
    scrollbar-width: thin;
  }

  .body:focus-visible {
    outline-offset: -2px;
  }

  .problem {
    margin: 0;
    padding: 8px 12px 0;
    color: var(--muted);
  }
</style>
