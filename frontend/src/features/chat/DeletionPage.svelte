<script lang="ts">
  import Button from '../../components/ui/Button.svelte'
  import CopyButton from '../../components/ui/CopyButton.svelte'
  import Dot from '../../components/ui/Dot.svelte'
  import { deletionWords, type DeletionStep } from '../../state/deletion'
  import type { LiveSession } from '../../state/live-session.svelte'
  import ErrorEntry from './ErrorEntry.svelte'

  /** Stands in for the chat of a session that is being deleted. */
  let { session }: { session: LiveSession } = $props()

  const words = $derived(
    session.deletion && deletionWords({ ...session.info, deletion: session.deletion })
  )

  let busy = $state(false)

  const labels: Record<DeletionStep, string> = {
    'keep-session': 'Keep session',
    'try-again': 'Try again',
    discard: 'Delete anyway',
    'leave-folder': 'Leave the folder'
  }

  async function take(step: DeletionStep) {
    busy = true
    if (step === 'keep-session') await session.keep()
    else if (step === 'discard') await session.goOnDeleting('discard')
    // For what was decided before, the API ignores that this asks for more care.
    else await session.goOnDeleting(step === 'leave-folder' ? 'keep' : 'remove')
    busy = false
  }
</script>

<header data-tauri-drag-region>
  <h1 title={session.name}>{session.name}</h1>
  <span>{session.project}</span>
</header>

<main aria-label="Deletion">
  {#if words}
    {#snippet buttons()}
      {#each words.steps as step, index (step)}
        <Button
          size="compact"
          kind={step === 'discard' ? 'danger' : index ? 'second' : 'primary'}
          disabled={busy}
          onclick={() => take(step)}
        >
          {labels[step]}
        </Button>
      {/each}
    {/snippet}
    {#if session.deletion?.problem}
      <ErrorEntry title={words.title} text={words.text} output={words.output} {buttons}>
        {#if words.folder}
          <div class="folder">
            <code>{words.folder}</code>
            <CopyButton text={words.folder} what="path" />
          </div>
        {/if}
      </ErrorEntry>
    {:else}
      <section>
        <div class="line" role="status">
          {#if session.deletion?.state === 'working'}<Dot kind="working" />{/if}
          <span>{words.title}</span>
        </div>
        {#if words.text}<p>{words.text}</p>{/if}
        {#if words.steps.length}<div class="buttons">{@render buttons()}</div>{/if}
      </section>
    {/if}
    {#if session.problem}<p class="problem" role="alert">{session.problem}</p>{/if}
  {/if}
</main>

<style>
  header {
    display: flex;
    align-items: center;
    gap: 10px;
    min-width: 0;
    padding: 0 12px 0 20px;
    border-bottom: 1px solid var(--line);
    background: var(--bar);
    font-size: 13px;
  }

  h1 {
    min-width: 0;
    margin: 0;
    overflow: hidden;
    font-size: 13px;
    font-weight: 550;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  header span {
    flex: none;
    color: var(--muted);
  }

  main {
    box-sizing: border-box;
    width: 100%;
    max-width: calc(var(--column) + 2 * var(--pad));
    margin: 0 auto;
    padding: 0 var(--pad);
    overflow-y: auto;
  }

  section {
    margin-top: 22px;
  }

  .line {
    display: flex;
    align-items: center;
    gap: 10px;
  }

  p {
    margin: 0;
    color: var(--soft);
  }

  .folder {
    display: flex;
    align-items: center;
    gap: 4px;
    margin-top: 4px;
  }

  code {
    min-width: 0;
    font-size: 12px;
    overflow-wrap: anywhere;
  }

  .buttons {
    display: flex;
    gap: 6px;
    margin-top: 10px;
  }

  .problem {
    margin-top: 14px;
    color: var(--error);
    font-size: 13px;
  }
</style>
