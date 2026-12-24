<script lang="ts">
  import type { Snippet } from 'svelte'

  /** The bar at the top of a window: what it shows, and facts or controls at the right. */
  let { children, end }: { children: Snippet; end?: Snippet } = $props()
</script>

<div class="bar">
  <div class="lead">{@render children()}</div>
  {#if end}<div class="end">{@render end()}</div>{/if}
</div>

<style>
  .bar {
    display: flex;
    flex: none;
    align-items: center;
    justify-content: space-between;
    gap: 12px;
    height: 36px;
    padding: 0 14px;
    border-bottom: 1px solid var(--line);
    white-space: nowrap;
  }

  .lead {
    display: flex;
    align-items: center;
    flex: 1;
    gap: 8px;
    min-width: 0;
  }

  .end {
    display: flex;
    flex: none;
    align-items: center;
    gap: 6px;
    color: var(--muted);
    font-size: 12px;
    font-variant-numeric: tabular-nums;
  }
</style>
