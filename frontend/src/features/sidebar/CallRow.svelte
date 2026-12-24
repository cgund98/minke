<script lang="ts">
  import type { HTMLButtonAttributes } from 'svelte/elements'
  import Counts from '../../components/ui/Counts.svelte'
  import Dot from '../../components/ui/Dot.svelte'
  import {
    isSettled,
    lasted,
    secondsOf,
    verbOf,
    type Call,
    type CallGroup
  } from '../../state/calls'
  import { many } from '../../state/status'
  import CallName from './CallName.svelte'
  import Elapsed from '../chat/Elapsed.svelte'

  interface Props extends HTMLButtonAttributes {
    call: Call
    /** The calls it is one of. One that worked later settles one that failed. */
    among: CallGroup['calls']
    /** Whether Activity shows it. */
    current: boolean
    /** How many calls a subagent has made, as far as they were read. */
    inner?: number
  }

  let { call, among, current, inner = 0, ...rest }: Props = $props()

  const { state, result } = $derived(call)
  const seconds = $derived(secondsOf(call))
  const outcome = $derived.by(() => {
    if (state === 'running') return ''
    if (state === 'stopped') return 'Stopped'
    if (state === 'denied') return 'Denied'
    if (state === 'failed')
      return result?.exitCode === undefined ? 'Failed' : `Failed, exit ${result.exitCode}`
    const calls = result?.calls ?? inner
    if (call.kind === 'agent') return calls ? many(calls, 'call') : ''
    if (result?.files) return many(result.files, 'file')
    return result?.lines ? many(result.lines, 'line') : ''
  })
</script>

<button type="button" data-call={call.key} aria-current={current} {...rest}>
  {#if state === 'running'}<Dot kind="working" />{/if}
  <span class="verb">{verbOf(call)}</span>
  <span class="what"><CallName {call} /></span>
  <span class={['result', { open: state === 'failed' && !isSettled(call, among) }]}>
    {#if state === 'done' && result?.created}<span class="added">+{result.added ?? 0}</span>
    {:else if state === 'done' && call.kind === 'edit'}
      <Counts added={result?.added ?? 0} removed={result?.removed ?? 0} />
    {:else}{outcome}{/if}
  </span>
  <span class="took">
    {#if state === 'running' && call.at !== undefined}<Elapsed since={call.at} />
    {:else if seconds !== undefined && seconds >= 1}{lasted(seconds)}{/if}
  </span>
</button>

<style>
  button {
    display: flex;
    align-items: center;
    gap: 8px;
    width: 100%;
    height: 28px;
    padding: 0 8px;
    border-radius: 6px;
    color: var(--muted);
    font-size: 13px;
    line-height: 28px;
    text-align: left;
    /* A step in Activity scrolls to it: below the top bar, and above the strip. */
    scroll-margin: 40px 0 80px;
  }

  button:hover {
    background: var(--hover);
  }

  button:focus-visible {
    outline-offset: -2px;
  }

  button[aria-current='true'] {
    background: var(--selected);
  }

  button:hover .verb,
  button[aria-current='true'] .verb {
    color: var(--text);
  }

  /* One width, so that names line up. */
  .verb {
    flex: none;
    min-width: 58px;
  }

  .what {
    flex: 1;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .result,
  .took {
    flex: none;
    font-size: 12.5px;
    font-variant-numeric: tabular-nums;
  }

  .took {
    min-width: 34px;
    color: var(--faint);
    text-align: right;
  }

  button[aria-current='true'] .took {
    color: var(--muted);
  }

  .open {
    color: var(--error);
  }

  .added {
    color: var(--add);
  }
</style>
