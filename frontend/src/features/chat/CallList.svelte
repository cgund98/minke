<script lang="ts">
  import { Collapsible } from 'bits-ui'
  import { tick } from 'svelte'
  import Icon from '../../components/ui/Icon.svelte'
  import type { Activity } from '../../state/activity.svelte'
  import {
    latestOf,
    spentOn,
    summaryOf,
    troubleOf,
    type Call,
    type CallGroup
  } from '../../state/calls'
  import CallRow from '../sidebar/CallRow.svelte'

  interface Props {
    group: CallGroup
    activity: Activity
    /** Nothing follows the group in the chat. */
    isLast: boolean
    /** Claude is still at work, and may add to the group while it is the last. */
    working: boolean
    /** Shows a call in Activity. */
    oncall: (call: Call, line: HTMLElement) => void
  }

  let { group, activity, isLast, working, oncall }: Props = $props()

  /** How many calls an open list shows before the rest is asked for. */
  const MOST = 20

  const { key, calls } = $derived(group)
  const open = $derived(activity.isUnfolded(group))
  const running = $derived(calls.filter(({ state }) => state === 'running'))
  const latest = $derived(latestOf(calls, isLast))
  // A button for a few more would take as much room as they do.
  const cut = $derived(calls.length > MOST + 4 && !activity.showsAll(group))
  const shown = $derived(
    !open
      ? latest
      : cut
        ? [...calls.slice(0, MOST), ...latest.filter((call) => calls.indexOf(call) >= MOST)]
        : calls
  )
  const hidden = $derived(open ? calls.length - shown.length : 0)
  const trouble = $derived(troubleOf(calls))
  /** The line that stands for the call in Activity: the call itself, or the subagent that made it. */
  const marked = $derived.by(() => {
    const { marked } = activity
    return marked && calls.find((call) => call.key === marked.key || call.key === marked.inside)
  })

  let root = $state<HTMLElement>()

  // Activity has stepped to a call of this group, or leads back to it.
  $effect(() => {
    const { target } = activity
    if (!target) return
    const { isGroup, focus } = target
    const line = calls.find((call) => call.key === target.key || hasMade(call, target.key))
    if (isGroup ? target.key !== key : !line) return
    void tick().then(() => {
      if (activity.target !== target) return
      activity.target = undefined
      const rows = [...(root?.querySelectorAll<HTMLElement>('[data-call]') ?? [])]
      const element =
        (!isGroup && rows.find(({ dataset }) => dataset.call === line!.key)) ||
        root?.querySelector<HTMLElement>('.summary')
      element?.scrollIntoView?.({ block: 'nearest' })
      if (focus) element?.focus({ preventScroll: true })
    })
  })
  const hasMade = (call: Call, wanted: string) =>
    activity.innerOf(call).some((inner) => inner.key === wanted)

  async function showAll() {
    activity.showAll(group)
    await tick()
    root?.querySelectorAll<HTMLElement>('li > button')[MOST]?.focus({ preventScroll: true })
  }
</script>

<div bind:this={root}>
  <Collapsible.Root bind:open={() => open, (next) => activity.fold(group, next)}>
    <Collapsible.Trigger>
      {#snippet child({ props })}
        <button {...props} class={['summary', { marked: marked && !shown.includes(marked) }]}>
          <Icon name="right" size={12} />{summaryOf(calls)}
          {#if trouble}<span class={['trouble', { open: trouble.open }]}>{trouble.text}</span>{/if}
          <!-- With quick calls it would come and go, and wrap the line anew each time. -->
          {#if !running.length && !(isLast && working)}<span class="time">
              {spentOn(calls)}
            </span>{/if}
        </button>
      {/snippet}
    </Collapsible.Trigger>
  </Collapsible.Root>
  <!-- What runs, or ran last, shows in a closed list too. -->
  {#if shown.length}
    <ul>
      {#each shown as call, index (call.key)}
        {#if hidden && index === MOST}{@render more()}{/if}
        <li>
          <CallRow
            {call}
            among={calls}
            current={call === marked}
            inner={activity.innerOf(call).length}
            title="Show in Activity"
            onclick={(event) => oncall(call, event.currentTarget)}
          />
        </li>
      {/each}
      {#if hidden && shown.length <= MOST}{@render more()}{/if}
    </ul>
  {/if}
</div>

{#snippet more()}
  <li><button type="button" class="more" onclick={showAll}>Show {hidden} more calls</button></li>
{/snippet}

<style>
  .summary {
    display: flex;
    align-items: center;
    gap: 7px;
    min-height: 28px;
    margin-left: -6px;
    padding: 0 9px 0 6px;
    border-radius: 6px;
    color: var(--muted);
    font-size: 13px;
    text-align: left;
    scroll-margin: 40px 0 80px;
  }

  .summary:hover {
    background: var(--hover);
    color: var(--text);
  }

  .summary.marked {
    background: var(--selected);
    color: var(--text);
  }

  .summary :global(svg) {
    transition: transform 0.12s;
  }

  .summary[aria-expanded='true'] :global(svg) {
    transform: rotate(90deg);
  }

  .time {
    color: var(--faint);
    font-variant-numeric: tabular-nums;
    white-space: nowrap;
  }

  .marked .time {
    color: var(--muted);
  }

  .trouble::before {
    margin-right: 7px;
    color: var(--muted);
    content: '·';
  }

  .trouble.open {
    color: var(--error);
  }

  ul {
    margin: 2px 0 0;
    padding: 0 0 0 10px;
    border-left: 1px solid var(--line);
    list-style: none;
  }

  .more {
    width: 100%;
    height: 26px;
    padding: 0 8px;
    border-radius: 5px;
    color: var(--muted);
    font-size: 12px;
    text-align: left;
  }

  .more:hover {
    background: var(--veil);
    color: var(--text);
  }
</style>
