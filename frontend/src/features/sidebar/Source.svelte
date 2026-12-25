<script lang="ts">
  import { SvelteSet } from 'svelte/reactivity'
  import type { Edit } from '../../state/types'
  import { coloring } from './coloring.svelte'
  import Highlighted from './Highlighted.svelte'
  import { languageOf } from './syntax'

  interface Props {
    lines: string[]
    /** The number of the first line. */
    first: number
    path: string
    /** What the session changed, marked beside the numbers. */
    edits: Edit[]
    wrap: boolean
  }

  let { lines, first, path, edits, wrap }: Props = $props()

  const language = $derived(languageOf(path))
  const parts = coloring(() => ({ lines, language }))
  /** The replaced lines of all edits, one after the other. */
  const oldParts = coloring(() => ({ lines: edits.flatMap(({ was }) => was), language }))
  const oldBefore = (at: number) =>
    edits.slice(0, at).reduce((count, { was }) => count + was.length, 0)
  /** Edits whose replaced lines show. */
  const open = new SvelteSet<number>()

  const editAt = (line: number) =>
    edits.findIndex(({ from, count }) => line >= from && line < from + Math.max(1, count))

  function label({ was }: Edit, index: number) {
    const what = was.length
      ? `show the ${was.length === 1 ? 'line' : `${was.length} lines`} it replaced`
      : 'added'
    return `Change ${index + 1} of ${edits.length}: ${what}`
  }

  function toggle(index: number) {
    if (!open.delete(index)) open.add(index)
  }

  // Wrapped lines hang under their own indent.
  const indent = (text: string) => `${text.search(/\S|$/) + (language === 'markdown' ? 0 : 2)}ch`
</script>

<div class={['lines', { wrap }]}>
  {#each lines as text, index (index)}
    {const number = $derived(first + index)}
    {const at = $derived(editAt(number))}
    {const edit = $derived(edits[at])}
    {#if edit && edit.from === number && open.has(at)}
      {#each edit.was as old, row (row)}
        <div class="line was">
          <span class="number"><span class="sr">Replaced:</span>−</span>
          <code style:--in={indent(old)}>
            <Highlighted tokens={oldParts(oldBefore(at) + row)} />
          </code>
        </div>
      {/each}
    {/if}
    <div class="line" data-line={number}>
      {#if edit?.was.length}
        <!-- One stop for the keyboard. The other lines of the change take the mouse too. -->
        <button
          type="button"
          class="mark"
          title="Show what it replaced"
          tabindex={edit.from === number ? 0 : -1}
          aria-hidden={edit.from !== number}
          aria-label={label(edit, at)}
          aria-expanded={open.has(at)}
          onclick={() => toggle(at)}
        ></button>
      {:else if edit}
        <span class="mark new" title="Added">
          {#if edit.from === number}<span class="sr">{label(edit, at)}</span>{/if}
        </span>
      {/if}
      <span class="number">{number}</span>
      <code style:--in={indent(text)}><Highlighted tokens={parts(index)} /></code>
    </div>
  {/each}
</div>

<style>
  .lines {
    padding: 0 0 8px;
    overflow-x: auto;
    font: 12px/20px var(--mono);
  }

  .line {
    position: relative;
    display: flex;
    min-height: 20px;
    width: max-content;
    min-width: 100%;
  }

  .wrap .line {
    width: auto;
  }

  .number {
    flex: none;
    width: 44px;
    padding-right: 10px;
    color: var(--muted);
    text-align: right;
    user-select: none;
  }

  code {
    flex: 1;
    min-width: 0;
    padding-right: 14px;
    font: inherit;
    white-space: pre;
  }

  .wrap code {
    padding-left: var(--in);
    overflow-wrap: anywhere;
    text-indent: calc(-1 * var(--in));
    white-space: pre-wrap;
  }

  .was {
    background: color-mix(in srgb, var(--del) 13%, transparent);
  }

  .was .number {
    color: var(--del);
  }

  .mark {
    position: absolute;
    inset: 0 auto 0 0;
    width: 12px;
  }

  .mark::before {
    position: absolute;
    inset: 0 auto 0 0;
    width: 3px;
    background: var(--busy);
    content: '';
  }

  .new::before {
    background: var(--add);
  }

  button:hover::before,
  button:focus-visible::before {
    width: 6px;
  }

  button:focus-visible {
    outline-offset: -2px;
  }
</style>
