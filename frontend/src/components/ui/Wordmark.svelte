<script lang="ts">
  import wordmark from '../../assets/wordmark.svg?raw'
</script>

<!-- eslint-disable-next-line svelte/no-at-html-tags -- our own file, bundled at build time -->
<div role="img" aria-label="Minke">{@html wordmark}</div>

<style>
  div {
    color: var(--strong);
    pointer-events: none;
  }

  div :global(svg) {
    display: block;
    width: 100%;
    height: 100%;
  }

  div :global(path) {
    fill: currentColor;
  }
</style>
