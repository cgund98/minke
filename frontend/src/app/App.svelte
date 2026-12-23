<script lang="ts">
  import { onMount } from 'svelte'
  import wordmark from '../assets/wordmark.svg?raw'
  import { Connection } from '../state/connection.svelte'

  const connection = new Connection()
  onMount(() => void connection.open())
</script>

<div class="titlebar" data-tauri-drag-region></div>
<main>
  <!-- eslint-disable-next-line svelte/no-at-html-tags -- our own file, bundled at build time -->
  <div class="wordmark" role="img" aria-label="Minke">{@html wordmark}</div>
  {#if connection.status.kind === 'starting'}
    <p role="status">Starting…</p>
  {:else if connection.status.kind === 'ready'}
    <p role="status">Connected to the local API, version {connection.status.version}</p>
  {:else}
    <div class="failed" role="alert">
      <h1>Minke could not start</h1>
      <p>{connection.status.reason}</p>
      <button type="button" onclick={() => connection.retry()}>Try again</button>
    </div>
  {/if}
</main>

<style>
  .titlebar {
    position: fixed;
    inset: 0 0 auto;
    height: 44px;
  }

  main {
    display: grid;
    align-content: center;
    justify-items: center;
    gap: 20px;
    min-height: 100%;
    padding: 44px var(--pad);
    color: var(--muted);
    text-align: center;
  }

  .wordmark {
    width: 180px;
    color: var(--strong);
  }

  .wordmark :global(svg) {
    display: block;
    width: 100%;
  }

  .wordmark :global(path) {
    fill: currentColor;
  }

  p {
    margin: 0;
  }

  .failed {
    display: grid;
    justify-items: center;
    gap: 8px;
    max-width: 52ch;
    overflow-wrap: anywhere;
  }

  h1 {
    margin: 0;
    color: var(--text);
    font-size: 16px;
    font-weight: 600;
  }

  button {
    margin-top: 8px;
    padding: 6px 14px;
    border: 0;
    border-radius: 8px;
    background: var(--button);
    color: var(--button-text);
  }

  button:hover {
    background: var(--button-hover);
  }

  button:focus-visible {
    outline: 2px solid var(--accent);
    outline-offset: 2px;
  }
</style>
