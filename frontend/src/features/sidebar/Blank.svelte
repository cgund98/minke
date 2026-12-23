<script lang="ts">
  import type { Snippet } from 'svelte'

  /** Says why a window has nothing to show. */
  let { children }: { children: Snippet } = $props()
</script>

<p>{@render children()}</p>

<style>
  p {
    max-width: 300px;
    margin: 48px auto;
    padding: 0 16px;
    color: var(--muted);
    text-align: center;
    text-wrap: balance;
  }
</style>
