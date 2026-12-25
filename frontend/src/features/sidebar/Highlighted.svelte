<script lang="ts">
  import type { Token } from './syntax'

  /** The parts of one line, from `coloring`. */
  let { tokens }: { tokens: Token[] } = $props()
</script>

{#each tokens as { text: part, look }, index (index)}{#if look}<span class={look}>
      {part}
    </span>{:else}{part}{/if}{/each}

<style>
  .note {
    color: var(--muted);
  }

  .string {
    color: var(--code);
  }

  .word {
    color: var(--syntax-word);
  }

  .value {
    color: var(--syntax-value);
  }

  .heading {
    font-weight: 600;
  }
</style>
