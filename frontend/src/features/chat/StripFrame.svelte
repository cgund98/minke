<script lang="ts">
  import type { Snippet } from 'svelte'

  interface Props {
    /** The ID of the heading, when Claude waits for the person. Then the rows are the caller's. */
    ask?: string
    children: Snippet
  }

  let { ask, children }: Props = $props()
</script>

<!-- What state the session is in, with one next step. Tucked behind the message box. -->
{#if ask}
  <div class="strip ask" role="group" aria-labelledby={ask}>{@render children()}</div>
{:else}
  <div class="strip row">{@render children()}</div>
{/if}

<style>
  .strip {
    margin: 0 8px -14px;
    padding: 6px 8px 20px 12px;
    border: 1px solid var(--line);
    border-radius: 13px 13px 0 0;
    background: var(--strip);
    font-size: 13px;
    line-height: 20px;
  }

  .strip.row,
  .strip :global(.row) {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: space-between;
    gap: 10px 20px;
  }

  .strip :global(:is(p, .link)) {
    display: flex;
    align-items: center;
    gap: 9px;
    min-width: 0;
    margin: 0;
    color: var(--soft);
    font-variant-numeric: tabular-nums;
    overflow-wrap: anywhere;
  }

  .strip :global(.link:hover) {
    color: var(--text);
    text-decoration: underline;
    text-underline-offset: 3px;
  }

  .ask {
    max-height: 60vh;
    overflow-y: auto;
    padding: 12px 10px 24px 12px;
    border-color: var(--needs-line);
    background: var(--needs-bg);
  }

  .strip.ask :global(p) {
    display: block;
    color: var(--needs-soft);
  }

  .ask :global(h2) {
    margin: 0;
    color: var(--needs-text);
    font-size: 14.5px;
    font-weight: 550;
    line-height: 22px;
  }

  .ask :global(.actions) {
    display: flex;
    gap: 6px;
    margin-left: auto;
  }
</style>
