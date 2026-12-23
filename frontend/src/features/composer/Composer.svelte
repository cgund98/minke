<script lang="ts">
  import type { Snippet } from 'svelte'
  import Icon from '../../components/ui/Icon.svelte'
  import IconButton from '../../components/ui/IconButton.svelte'
  import type { Draft } from '../../state/draft.svelte'
  import { attach } from './attachments'
  import ContextUsage from './ContextUsage.svelte'
  import ModelMenu from './ModelMenu.svelte'

  interface Props {
    /** Changed in place. */
    draft: Draft
    /** What the send button does. */
    action?: string
    /** Starts with room for several lines. */
    tall?: boolean
    /** Thousands of tokens the conversation holds. Without it there is no context usage. */
    tokens?: number
    onsend: () => void
    /** Sits behind the top edge of the message box. */
    strip?: Snippet
  }

  let { draft, action = 'Send message', tall = false, tokens, onsend, strip }: Props = $props()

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
  {@render strip?.()}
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
        if (!files?.length) return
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
    <IconButton icon="attach" label="Attach files" onclick={() => picker?.click()} />
    <div class="right">
      <ModelMenu choice={draft.choice} onchange={(choice) => (draft.choice = choice)} />
      {#if tokens !== undefined}<ContextUsage messages={tokens} />{/if}
    </div>
  </div>
</div>

<style>
  .dock {
    width: 100%;
    max-width: calc(var(--column) + 2 * var(--pad) + 2px);
    margin: 0 auto;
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
</style>
