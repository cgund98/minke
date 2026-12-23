<script lang="ts">
  import { Popover } from 'bits-ui'
  import { CONTEXT_FIXED, CONTEXT_LIMIT } from '../../mock/rules'

  /** Thousands of tokens the conversation holds. */
  let { messages }: { messages: number } = $props()

  const parts = $derived<[string, number][]>([['Messages', messages], ...CONTEXT_FIXED])
  const used = $derived(parts.reduce((sum, [, size]) => sum + size, 0))
  const percent = $derived(Math.round((used / CONTEXT_LIMIT) * 100))
</script>

<Popover.Root>
  <Popover.Trigger>
    {#snippet child({ props })}
      <button {...props} class="ring" aria-label="Context usage: {percent}%" title="Context usage">
        <svg width="16" height="16" viewBox="0 0 16 16" aria-hidden="true">
          <circle cx="8" cy="8" r="6" />
          <circle
            class="used"
            cx="8"
            cy="8"
            r="6"
            pathLength="100"
            stroke-dasharray="{percent} 100"
            transform="rotate(-90 8 8)"
          />
        </svg>
      </button>
    {/snippet}
  </Popover.Trigger>
  <Popover.Portal>
    <Popover.Content
      class="popover"
      style="width: 250px; padding: 12px 14px 10px"
      side="top"
      align="end"
      sideOffset={4}
      collisionPadding={8}
      aria-label="Context usage"
    >
      <div class="top">
        <span>Context</span><small>{used}k of 1M tokens</small><b>{percent}%</b>
      </div>
      <div class="bar" aria-hidden="true"><i style:width="{percent}%"></i></div>
      <ul>
        {#each parts as [name, size] (name)}<li><span>{name}</span><span>{size}k</span></li>{/each}
        <li class="free"><span>Free</span><span>{CONTEXT_LIMIT - used}k</span></li>
      </ul>
    </Popover.Content>
  </Popover.Portal>
</Popover.Root>

<style>
  .ring {
    display: grid;
    place-items: center;
    width: 28px;
    height: 28px;
    border-radius: 6px;
  }

  .ring:hover,
  .ring[aria-expanded='true'] {
    background: var(--selected);
  }

  circle {
    fill: none;
    stroke: var(--outline);
    stroke-width: 2;
  }

  .used {
    stroke: var(--text);
  }

  .top {
    display: flex;
    align-items: baseline;
    gap: 8px;
  }

  small {
    margin-left: auto;
    color: var(--muted);
    font-size: 12px;
  }

  b {
    font-weight: 550;
  }

  .bar {
    height: 4px;
    margin: 8px 0 9px;
    overflow: hidden;
    border-radius: 2px;
    background: var(--active);
  }

  i {
    display: block;
    height: 100%;
    background: var(--text);
  }

  ul {
    margin: 0;
    padding: 0;
    color: var(--soft);
    font-variant-numeric: tabular-nums;
    line-height: 24px;
    list-style: none;
  }

  li {
    display: flex;
    justify-content: space-between;
  }

  .free {
    margin-top: 6px;
    padding-top: 6px;
    border-top: 1px solid var(--line);
    color: var(--muted);
  }
</style>
