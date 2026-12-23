<script lang="ts">
  /** Text in which `backticks` mark code. */
  let { text }: { text: string } = $props()

  const pieces = $derived(text.split(/`([^`]+)`/))
</script>

{#each pieces as piece, index (index)}{#if index % 2}<code>{piece}</code>{:else}{piece}{/if}{/each}

<style>
  code {
    color: var(--code);
  }
</style>
