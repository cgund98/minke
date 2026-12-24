<script lang="ts">
  import type { Snippet } from 'svelte'

  interface Props {
    /** Leaves room for longer names. */
    wide?: boolean
    /** Pairs of dt and dd. */
    children: Snippet
  }

  let { wide = false, children }: Props = $props()
</script>

<dl class={{ wide }}>{@render children()}</dl>

<style>
  dl {
    display: grid;
    grid-template-columns: 92px minmax(0, 1fr);
    align-items: center;
    gap: 0 12px;
    margin: 0;
  }

  .wide {
    /* Long paths take several lines. */
    row-gap: 6px;
    grid-template-columns: 128px minmax(0, 1fr);
  }

  dl :global(:is(dt, dd)) {
    display: flex;
    align-items: center;
    min-height: 26px;
    margin: 0;
  }

  dl :global(dt) {
    color: var(--soft);
  }

  dl :global(dd) {
    gap: 4px;
  }

  dl :global(code) {
    min-width: 0;
    font-size: 12px;
    overflow-wrap: anywhere;
  }

  dl :global(dd.second) {
    grid-column: 2;
    min-height: 30px;
  }
</style>
