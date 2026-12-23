<script lang="ts">
  import { onMount } from 'svelte'
  import Button from '../components/ui/Button.svelte'
  import Wordmark from '../components/ui/Wordmark.svelte'
  import { Connection } from '../state/connection.svelte'
  import { Workspace } from '../state/workspace.svelte'
  import Workbench from './Workbench.svelte'

  const connection = new Connection()
  // Here, so that sessions outlive a restart of the API.
  const workspace = new Workspace()
  onMount(() => void connection.open())
</script>

{#if connection.status.kind === 'ready'}
  <Workbench {workspace} version={connection.status.version} />
{:else}
  <div class="titlebar" data-tauri-drag-region></div>
  <main>
    <div class="wordmark"><Wordmark /></div>
    {#if connection.status.kind === 'starting'}
      <p role="status">Starting…</p>
    {:else}
      <div class="failed" role="alert">
        <h1>Minke could not start</h1>
        <p>{connection.status.reason}</p>
        <Button onclick={() => connection.retry()}>Try again</Button>
      </div>
    {/if}
  </main>
{/if}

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
</style>
