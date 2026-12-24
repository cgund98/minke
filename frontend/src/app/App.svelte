<script lang="ts">
  import { onMount } from 'svelte'
  import Button from '../components/ui/Button.svelte'
  import QuitDialog from '../features/quit/QuitDialog.svelte'
  import Wordmark from '../components/ui/Wordmark.svelte'
  import { Connection } from '../state/connection.svelte'
  import { SampleWorkspace } from '../mock/workspace.svelte'
  import { LiveWorkspace } from '../state/live-workspace.svelte'
  import { Quitting } from '../state/quitting.svelte'
  import Workbench from './Workbench.svelte'

  const connection = new Connection()
  // Here, so that sessions outlive a restart of the API.
  // The parts that the API does not have yet can be seen with ?sample in the address.
  const live = new URLSearchParams(window.location.search).has('sample')
    ? undefined
    : new LiveWorkspace()
  const workspace = live ?? new SampleWorkspace()
  const quitting = new Quitting(() =>
    connection.status.kind === 'ready' ? connection.status.client : undefined
  )
  onMount(() => {
    void connection.open()
    void quitting.listen()
  })

  $effect(() => {
    if (connection.status.kind === 'ready') return live?.follow(connection.status.client)
  })
</script>

{#if connection.status.kind === 'ready' && workspace.ready}
  <Workbench {workspace} version={connection.status.version} />
{:else}
  <div class="titlebar" data-tauri-drag-region></div>
  <main>
    <div class="wordmark"><Wordmark /></div>
    {#if connection.status.kind === 'ready' && live?.problem}
      <div class="failed" role="alert">
        <h1>Minke could not load your sessions</h1>
        <p>{live.problem}</p>
      </div>
    {:else if connection.status.kind !== 'failed'}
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
<QuitDialog {quitting} nameOf={(id) => workspace.find(id)?.name} />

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
