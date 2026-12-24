<script lang="ts">
  import { onDestroy } from 'svelte'
  import type { Answer } from '../../api/request'
  import Button from '../../components/ui/Button.svelte'
  import Dot from '../../components/ui/Dot.svelte'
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
    /** Lets Claude write the message. Without it, there is no button for that. */
    write?: (signal: AbortSignal) => Promise<Answer<CommitMessage>>
  }

  let { id, label, message, disabled = false, oninput, onsubmit, write }: Props = $props()

  let asked = $state.raw<AbortController>()
  let problem = $state('')
  /** What Claude's message has replaced, until somebody types. */
  let replaced = $state.raw<CommitMessage>()

  const stop = () => asked?.abort()
  onDestroy(stop)
  // A commit or Claude's next turn makes the changes that it describes out of date.
  $effect(() => {
    if (disabled || !write) stop()
  })

  async function ask() {
    if (asked) return stop()
    if (!write) return
    const own = (asked = new AbortController())
    problem = ''
    replaced = undefined
    own.signal.addEventListener('abort', () => (asked = undefined))
    const before = { ...message }
    const answer = await write(own.signal)
    if (own.signal.aborted) return
    asked = undefined
    if (answer.data) {
      oninput({ subject: answer.data.subject, body: answer.data.body })
      replaced = before
    } else problem = answer.problem ?? ''
  }

  function type(typed: Partial<CommitMessage>) {
    replaced = undefined
    oninput(typed)
  }

  function restore() {
    if (replaced) type(replaced)
  }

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
    disabled={disabled || !!asked}
    value={message.subject}
    oninput={(event) => type({ subject: event.currentTarget.value })}
    {onkeydown}
  />
  <textarea
    aria-label="Description"
    placeholder="Description"
    spellcheck="false"
    rows={4}
    disabled={disabled || !!asked}
    value={message.body}
    oninput={(event) => type({ body: event.currentTarget.value })}
    {onkeydown}></textarea>
  {#if write}
    <footer>
      <!-- One button, so that it keeps the focus. -->
      <Button size="small" kind="plain" {disabled} onclick={() => void ask()}>
        {asked ? 'Stop writing' : 'Write with Claude'}
      </Button>
      {#if replaced}
        <Button size="small" kind="plain" {disabled} onclick={restore}>
          Put the old text back
        </Button>
      {/if}
      <span role="status">
        {#if asked}<Dot kind="working" /> Claude is writing{/if}
      </span>
    </footer>
  {/if}
</div>
{#if problem}<p role="alert">{problem}</p>{/if}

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

  footer {
    display: flex;
    align-items: center;
    gap: 4px;
    padding: 0 4px 6px;
  }

  span {
    display: flex;
    margin-left: 4px;
    align-items: center;
    gap: 6px;
    color: var(--muted);
    font-size: 12px;
  }

  p {
    margin: 6px 0 0;
    color: var(--soft);
    font-size: 12.5px;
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
