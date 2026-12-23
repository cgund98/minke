<script lang="ts">
  import type { Snippet } from 'svelte'

  /** Something Claude says, under its name. */
  let { children }: { children: Snippet } = $props()
</script>

<article>
  <div>Claude</div>
  {@render children()}
</article>

<style>
  div {
    margin-bottom: 4px;
    color: var(--muted);
    font-size: 12.5px;
  }
</style>
