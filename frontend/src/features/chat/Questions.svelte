<script lang="ts">
  import Button from '../../components/ui/Button.svelte'
  import type { Schemas } from '../../api/events'
  import StripFrame from './StripFrame.svelte'

  interface Props {
    questions: Schemas['ChatQuestion'][]
    /** Gets the answer to each question, or nothing when the person skips them. */
    onanswer: (answers?: Record<string, string>) => void
  }

  let { questions, onanswer }: Props = $props()

  const id = $props.id()
  /** By question: the options that are chosen, and the person's own words. */
  const chosen = $state<string[][]>([])
  const own = $state<string[]>([])

  const answers = $derived(
    questions.map((_, index) =>
      [...(chosen[index] ?? []), own[index]?.trim()].filter(Boolean).join(', ')
    )
  )

  function choose(index: number, label: string, multiple = false) {
    const now = chosen[index] ?? []
    if (!multiple) chosen[index] = [label]
    else chosen[index] = now.includes(label) ? now.filter((one) => one !== label) : [...now, label]
  }

  function submit(event: SubmitEvent) {
    event.preventDefault()
    onanswer(Object.fromEntries(questions.map(({ text }, index) => [text, answers[index]!])))
  }
</script>

<StripFrame ask={id}>
  <h2 {id}>Claude has {questions.length === 1 ? 'a question' : 'questions'}</h2>
  <form onsubmit={submit}>
    {#each questions as { text, options, multiSelect }, index (index)}
      <fieldset>
        <legend>{text}</legend>
        {#each options ?? [] as { label, description } (label)}
          <label>
            <input
              type={multiSelect ? 'checkbox' : 'radio'}
              name="{id}-{index}"
              checked={chosen[index]?.includes(label) ?? false}
              onchange={() => choose(index, label, multiSelect)}
            />
            <span>
              {label}{#if description}<small>{description}</small>{/if}
            </span>
          </label>
        {/each}
        <input
          type="text"
          placeholder={options?.length ? 'Something else' : 'Your answer'}
          aria-label="Your own answer to: {text}"
          autocomplete="off"
          bind:value={
            () => own[index] ?? '',
            (value) => {
              own[index] = value
              // One answer only: words of one's own take the place of an option.
              if (value && !multiSelect) chosen[index] = []
            }
          }
        />
      </fieldset>
    {/each}
    <div class="row">
      <div class="actions">
        <Button size="large" kind="plain" onclick={() => onanswer()}>Skip</Button>
        <Button size="large" type="submit" disabled={answers.some((answer) => !answer)}>
          Answer
        </Button>
      </div>
    </div>
  </form>
</StripFrame>

<style>
  form {
    max-height: 50vh;
    overflow-y: auto;
  }

  fieldset {
    display: grid;
    gap: 6px;
    margin: 8px 0 12px;
    padding: 0;
    border: 0;
  }

  legend {
    padding: 0 0 6px;
    color: var(--text);
    font-size: 13.5px;
  }

  label {
    display: flex;
    align-items: baseline;
    gap: 8px;
    color: var(--soft);
  }

  label input {
    accent-color: var(--needs);
  }

  small {
    display: block;
    color: var(--muted);
    font-size: 12.5px;
  }

  input[type='text'] {
    height: 30px;
    padding: 0 9px;
    border: 1px solid var(--input-line);
    border-radius: 6px;
    background: var(--input);
  }
</style>
