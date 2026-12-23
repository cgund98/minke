<script lang="ts">
  import { highlight } from './syntax'

  let { text, language }: { text: string; language: string } = $props()
</script>

{#each highlight(text, language) as { text: part, look }, index (index)}{#if look}<span
      class={look}
    >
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
