<script lang="ts">
  import type { CommitMessage } from '../../state/types'

  interface Props {
    /** Of the first line. */
    id?: string
    /** What the first line is called. */
    label: string
    message: CommitMessage
    disabled?: boolean
    oninput: (typed: Partial<CommitMessage>) => void
    /** Enter in the first line, or Cmd+Enter anywhere. */
    onsubmit: () => void
  }

  let { id, label, message, disabled = false, oninput, onsubmit }: Props = $props()

  function onkeydown(event: KeyboardEvent) {
    if (event.key !== 'Enter' || event.isComposing) return
    const inSubject = event.currentTarget instanceof HTMLInputElement
    if (!inSubject && !event.metaKey && !event.ctrlKey) return
    event.preventDefault()
    onsubmit()
  }
</script>

<div>
  <input
    {id}
    type="text"
    aria-label={label}
    placeholder={label}
    autocomplete="off"
    spellcheck="false"
    {disabled}
    value={message.subject}
    oninput={(event) => oninput({ subject: event.currentTarget.value })}
    {onkeydown}
  />
  <textarea
    aria-label="Description"
    placeholder="Description"
    spellcheck="false"
    rows={4}
    {disabled}
    value={message.body}
    oninput={(event) => oninput({ body: event.currentTarget.value })}
    {onkeydown}></textarea>
</div>

<style>
  div {
    overflow: hidden;
    border: 1px solid var(--field-line);
    border-radius: 8px;
    background: var(--input);
  }

  div:focus-within {
    border-color: var(--accent);
  }

  input,
  textarea {
    display: block;
    width: 100%;
    padding: 4px 12px 9px;
    border: 0;
    outline: none;
    background: none;
    color: var(--soft);
    font: 13px/20px var(--sans);
    resize: none;
  }

  /* As tall as its text, where the browser can. */
  textarea {
    max-height: 240px;
    field-sizing: content;
  }

  input {
    padding: 9px 12px 4px;
    color: var(--text);
    font-weight: 550;
  }

  :disabled {
    opacity: 0.6;
  }

  ::placeholder {
    color: var(--muted);
    opacity: 1;
  }
</style>
