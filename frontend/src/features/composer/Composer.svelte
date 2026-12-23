<script lang="ts">
  import type { Snippet } from 'svelte'
  import Icon from '../../components/ui/Icon.svelte'
  import IconButton from '../../components/ui/IconButton.svelte'
  import type { Draft } from '../../state/draft.svelte'
  import type { Model, ModelChoice } from '../../state/types'
  import { attach } from './attachments'
  import ContextUsage from './ContextUsage.svelte'
  import ModelMenu from './ModelMenu.svelte'

  interface Props {
    /** Changed in place. */
    draft: Draft
    /** The models to choose from. Without any, there is no choice. */
    models: Model[]
    /** Without it, the choice is the draft's. */
    choice?: ModelChoice
    onchoice?: (choice: ModelChoice) => void
    /** Whether files can be sent. */
    attachments?: boolean
    /** What the send button does. */
    action?: string
    /** Starts with room for several lines. */
    tall?: boolean
    /** Thousands of tokens the conversation holds. Without it there is no context usage. */
    tokens?: number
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
    attachments = true,
    action = 'Send message',
    tall = false,
    tokens,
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

  async function add(files: Iterable<File>) {
    // The draft of now: the person may be in another session once the files are read.
    const target = draft
    target.files.push(...(await attach(files)))
  }

  function submit(event: SubmitEvent) {
    event.preventDefault()
    if (!empty) onsend()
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
        const files = event.clipboardData?.files
        if (!files?.length || !attachments) return
        event.preventDefault()
        void add(files)
      }}></textarea>
    <button type="submit" class="send" aria-label={action} title={action} disabled={empty}>
      <Icon name="send" />
    </button>
  </form>

  {#if draft.files.length}
    <ul aria-label="Files to send">
      {#each draft.files as file (file.id)}
        <li>
          {#if file.image}<img src={file.image} alt="" />{:else}<Icon name="file" size={14} />{/if}
          <span title={file.name}>{file.name}</span>
          <button
            type="button"
            aria-label="Remove {file.name}"
            onclick={() => (draft.files = draft.files.filter(({ id }) => id !== file.id))}
          >
            <Icon name="close" size={12} />
          </button>
        </li>
      {/each}
    </ul>
  {/if}

  <div class="row">
    <input
      type="file"
      multiple
      hidden
      bind:this={picker}
      onchange={async (event) => {
        const input = event.currentTarget
        await add(input.files ?? [])
        input.value = '' // So that the same file can be picked again.
      }}
    />
    {#if attachments}
      <IconButton icon="attach" label="Attach files" onclick={() => picker?.click()} />
    {/if}
    <div class="right">
      {#if models.length}<ModelMenu {models} {choice} onchange={onchoice} />{/if}
      {#if tokens !== undefined}<ContextUsage messages={tokens} />{/if}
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

  ul {
    display: flex;
    flex-wrap: wrap;
    gap: 6px;
    max-height: 96px;
    margin: 8px 0 0;
    padding: 0 10px;
    overflow-y: auto;
    font-size: 12.5px;
    list-style: none;
  }

  li {
    display: flex;
    align-items: center;
    gap: 7px;
    height: 28px;
    padding: 0 4px 0 8px;
    border: 1px solid var(--line);
    border-radius: 7px;
    color: var(--soft);
  }

  li span {
    max-width: 180px;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  li img {
    width: 28px;
    height: 20px;
    margin-left: -4px;
    border-radius: 4px;
    object-fit: cover;
  }

  li button {
    display: grid;
    place-items: center;
    width: 20px;
    height: 20px;
    border-radius: 5px;
    color: var(--muted);
  }

  li button:hover {
    background: var(--selected);
    color: var(--text);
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
