<script lang="ts">
  import type { Snippet } from 'svelte'
  import Icon from '../../components/ui/Icon.svelte'
  import type { Draft } from '../../state/draft.svelte'
  import type { ContextUsage as Usage, Model, ModelChoice } from '../../state/types'
  import ContextUsage from './ContextUsage.svelte'
  import { handedFiles } from './handed-files'
  import DraftFiles from './DraftFiles.svelte'
  import ModelMenu from './ModelMenu.svelte'

  interface Props {
    /** Changed in place. */
    draft: Draft
    /** The models to choose from. Without any, there is no choice. */
    models: Model[]
    /** Without it, the choice is the draft's. */
    choice?: ModelChoice
    onchoice?: (choice: ModelChoice) => void
    /** What the send button does. */
    action?: string
    /** Starts with room for several lines. */
    tall?: boolean
    /** What fills the context. Without it there is no ring. */
    usage?: Usage
    onsend: () => void
    /** Floats above the message box, tucked behind its top edge. It takes no room of its own. */
    strip?: Snippet
    /** How much the strip covers of what is above the message box, in pixels. */
    covered?: number
  }

  let {
    draft,
    models,
    choice = draft.choice,
    onchoice = (next) => (draft.choice = next),
    action = 'Send message',
    tall = false,
    usage,
    onsend,
    strip,
    covered = $bindable(0)
  }: Props = $props()

  let box = $state<HTMLTextAreaElement>()
  let picker = $state<HTMLInputElement>()
  const empty = $derived(!draft.text.trim() && !draft.files.length)

  export function focus() {
    box?.focus()
  }

  // The box grows with its text, up to a limit set in the styles.
  $effect(() => {
    void draft.text
    if (!box) return
    box.style.height = ''
    if (box.scrollHeight > box.clientHeight) box.style.height = `${box.scrollHeight}px`
  })

  function submit(event: SubmitEvent) {
    event.preventDefault()
    if (!empty && !draft.blocked) onsend()
  }
</script>

<div class="dock">
  {#if strip}<div class="strip" bind:clientHeight={covered}>{@render strip()}</div>{/if}
  <form onsubmit={submit}>
    <textarea
      class={{ tall }}
      rows="1"
      placeholder="Message Claude…"
      aria-label="Message Claude"
      bind:this={box}
      bind:value={draft.text}
      onkeydown={(event) => {
        if (event.key !== 'Enter' || event.shiftKey || event.isComposing) return
        event.preventDefault()
        event.currentTarget.form?.requestSubmit()
      }}
      onpaste={(event) => {
        const data = event.clipboardData
        // Office apps add a picture of the text that was copied.
        const isText = data?.types.includes('text/html') && data.getData('text/plain').trim()
        if (!data || isText) return
        const { files, folders } = handedFiles(data)
        if (!files.length && !folders.length) return
        event.preventDefault()
        draft.paste(files, folders)
      }}></textarea>
    <button
      type="submit"
      class="send"
      aria-label={action}
      title={draft.blocked ? 'Not every file is copied' : action}
      disabled={empty || draft.blocked}
    >
      <Icon name="send" />
    </button>
  </form>

  {#if draft.files.length}<DraftFiles {draft} onfocus={focus} />{/if}

  <div class="row">
    <input
      type="file"
      multiple
      hidden
      bind:this={picker}
      onchange={({ currentTarget }) => {
        draft.attach([...(currentTarget.files ?? [])])
        currentTarget.value = '' // So that the same file can be picked again.
        focus()
      }}
    />
    <button
      type="button"
      class="trigger"
      aria-label="Attach files"
      title="Attach files"
      onclick={() => picker?.click()}
    >
      <Icon name="attach" />Attach
    </button>
    <div class="right">
      {#if models.length}<ModelMenu {models} {choice} onchange={onchoice} />{/if}
      {#if usage}<ContextUsage {usage} />{/if}
    </div>
  </div>
</div>

<style>
  .dock {
    position: relative;
    width: 100%;
    max-width: calc(var(--column) + 2 * var(--pad) + 2px);
    margin: 0 auto;
  }

  .strip {
    position: absolute;
    right: 0;
    bottom: 100%;
    left: 0;
  }

  form {
    position: relative;
    display: grid;
    grid-template-columns: minmax(0, 1fr) auto;
    align-items: end;
    gap: 4px;
    padding: 9px 10px;
    border: 1px solid var(--field-line);
    border-radius: 14px;
    background: var(--field);
  }

  textarea {
    display: block;
    width: 100%;
    height: 32px;
    max-height: 200px;
    padding: 5px 4px;
    border: 0;
    outline: none;
    background: none;
    line-height: 22px;
    resize: none;
  }

  .tall {
    height: 76px;
  }

  textarea::placeholder {
    color: var(--muted);
    opacity: 1;
  }

  .send {
    display: grid;
    place-items: center;
    width: 32px;
    height: 32px;
    border-radius: 7px;
    background: var(--send);
  }

  .send:hover {
    background: var(--send-hover);
  }

  .send:disabled {
    background: none;
    color: var(--faint);
    cursor: default;
  }

  .row,
  .right {
    display: flex;
    align-items: center;
    gap: 2px;
  }

  .row {
    justify-content: space-between;
    margin-top: 6px;
    padding: 0 10px;
  }

  .right {
    margin-left: auto;
  }
</style>
