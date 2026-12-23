<script lang="ts">
  import { Dialog } from 'bits-ui'
  import { onMount } from 'svelte'
  import Button from '../../components/ui/Button.svelte'
  import { chooseFolder } from '../../infra/shell'
  import type { FolderAnswer } from '../../state/workspace.svelte'

  interface Props {
    /** Asks with the system's folder picker, and not with a field for the path. */
    picker: boolean
    /** Opens a folder as a project, or says why it cannot be one. */
    open: (path: string) => FolderAnswer | Promise<FolderAnswer>
    onclose: () => void
    onopen: (project: string) => void
  }

  let { picker, open, onclose, onopen }: Props = $props()

  let path = $state('')
  let answer = $state.raw<FolderAnswer>({})
  let busy = false

  async function choose(folder: string) {
    if (busy) return
    busy = true
    answer = await open(folder)
    busy = false
    if (answer.project) onopen(answer.project)
  }

  /** Lets the person pick a folder. Canceling keeps what the dialog says, if it is open. */
  async function pick() {
    try {
      const folder = await chooseFolder()
      if (folder) await choose(folder)
      else if (!answer.problem) onclose()
    } catch (error) {
      answer = { problem: String(error) } // Tauri rejects with a sentence.
    }
  }

  onMount(() => {
    if (picker) void pick()
  })

  function submit(event: SubmitEvent) {
    event.preventDefault()
    if (picker) return void pick()
    void choose(path.trim().replace(/(.)\/+$/, '$1'))
  }
</script>

<!-- After the system's picker, there is only something to say when the folder was refused. -->
<Dialog.Root open={!picker || !!answer.problem} onOpenChange={(open) => !open && onclose()}>
  <Dialog.Portal>
    <Dialog.Overlay class="overlay" />
    <Dialog.Content class="dialog">
      <Dialog.Title class="dialog-title">Open Folder</Dialog.Title>
      <form onsubmit={submit}>
        {#if !picker}<input
            type="text"
            aria-label="Folder path"
            aria-describedby="path-hint"
            aria-invalid={!!answer.problem}
            placeholder="~/Code/my-project"
            autocomplete="off"
            autocapitalize="off"
            spellcheck="false"
            bind:value={path}
          />{/if}
        <p class={{ bad: answer.problem }} id="path-hint" aria-live="polite">
          {answer.problem ?? 'A Git repository on the computer running Minke.'}
          {#if answer.repository}
            {const repository = $derived(answer.repository)}
            <button type="button" onclick={() => choose(repository)}>
              Open {repository.split('/').pop()}
            </button>
          {/if}
        </p>
        <div class="dialog-actions">
          <Button kind="plain" onclick={onclose}>Cancel</Button>
          <Button type="submit">{picker ? 'Choose Another Folder…' : 'Open'}</Button>
        </div>
      </form>
    </Dialog.Content>
  </Dialog.Portal>
</Dialog.Root>

<style>
  input {
    width: 100%;
    height: 36px;
    margin-top: 8px;
    padding: 0 11px;
    border: 1px solid var(--input-line);
    border-radius: 7px;
    background: var(--input);
    font: 13px var(--mono);
  }

  input::placeholder {
    color: var(--muted);
    opacity: 1;
  }

  p {
    min-height: 20px;
    margin: 8px 0 0;
    color: var(--muted);
    font-size: 12.5px;
    line-height: 20px;
  }

  .bad {
    color: var(--error);
  }

  p button {
    color: var(--text);
    text-decoration: underline;
    text-underline-offset: 2px;
  }
</style>
