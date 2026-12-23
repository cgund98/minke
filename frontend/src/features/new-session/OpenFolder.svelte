<script lang="ts">
  import { Dialog } from 'bits-ui'
  import Button from '../../components/ui/Button.svelte'
  import { checkFolder, folderName, type FolderCheck } from '../../mock/rules'

  interface Props {
    onclose: () => void
    onopen: (project: string) => void
  }

  let { onclose, onopen }: Props = $props()

  let path = $state('')
  let result = $state.raw<FolderCheck>({})

  function submit(event: SubmitEvent) {
    event.preventDefault()
    const wanted = path.trim().replace(/(.)\/+$/, '$1')
    result = checkFolder(wanted)
    if (!result.problem) onopen(folderName(wanted))
  }
</script>

<!-- The design has the system's folder picker in the app, and this field in a browser. The picker
     needs the shell, so for now this is used in both. -->
<Dialog.Root open onOpenChange={(open) => !open && onclose()}>
  <Dialog.Portal>
    <Dialog.Overlay class="overlay" />
    <Dialog.Content class="dialog">
      <Dialog.Title class="dialog-title">Open Folder</Dialog.Title>
      <form onsubmit={submit}>
        <input
          type="text"
          aria-label="Folder path"
          aria-describedby="path-hint"
          aria-invalid={!!result.problem}
          placeholder="~/Code/my-project"
          autocomplete="off"
          autocapitalize="off"
          spellcheck="false"
          bind:value={path}
        />
        <p class={{ bad: result.problem }} id="path-hint" aria-live="polite">
          {result.problem ?? 'A Git repository on the computer running Minke.'}
          {#if result.root}
            {const name = $derived(folderName(result.root))}
            <button type="button" onclick={() => onopen(name)}>Open {name}</button>
          {/if}
        </p>
        <div class="dialog-actions">
          <Button kind="plain" onclick={onclose}>Cancel</Button>
          <Button type="submit">Open</Button>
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
