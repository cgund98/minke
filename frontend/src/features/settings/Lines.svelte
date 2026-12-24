<script lang="ts">
  import { tick } from 'svelte'
  import Button from '../../components/ui/Button.svelte'
  import IconButton from '../../components/ui/IconButton.svelte'

  interface Props {
    title: string
    hint: string
    /** What one is called, such as "command". */
    one: string
    placeholder: string
    lines: string[]
  }

  let { title, hint, one, placeholder, lines = $bindable() }: Props = $props()

  const id = $props.id()
  let list = $state<HTMLElement>()

  async function add() {
    lines.push('')
    await tick()
    list?.querySelector<HTMLElement>('li:last-of-type textarea')?.focus()
  }

  async function remove(index: number) {
    lines.splice(index, 1)
    await tick()
    list?.querySelector<HTMLElement>('.add button')?.focus()
  }
</script>

<div class="field" role="group" aria-labelledby={id} bind:this={list}>
  <h4 {id}>{title}</h4>
  <p>{hint}</p>
  {#if lines.length}
    <ul>
      {#each lines, index (index)}
        <li>
          <!-- Not an input, which would take the line breaks out of a long command. -->
          <textarea
            aria-label="{title}, {index + 1}"
            rows={lines[index]!.split('\n').length}
            {placeholder}
            autocomplete="off"
            autocapitalize="off"
            spellcheck="false"
            bind:value={lines[index]}></textarea>
          <IconButton icon="close" label="Remove {one} {index + 1}" onclick={() => remove(index)} />
        </li>
      {/each}
    </ul>
  {/if}
  <div class="add"><Button size="compact" kind="second" onclick={add}>Add {one}</Button></div>
</div>

<style>
  ul {
    margin: 0;
    padding: 0;
    list-style: none;
  }

  li {
    display: flex;
    align-items: flex-start;
    gap: 6px;
    margin-bottom: 6px;
  }

  textarea {
    flex: 1;
    white-space: pre;
  }
</style>
