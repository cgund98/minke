<script lang="ts" module>
  /** More lines than this take the window too long to show without being asked. */
  export const MOST_LINES = 2_000
</script>

<script lang="ts">
  import { linesOf, lookOf, placeIn } from '../../state/calls'

  interface Props {
    text: string
    /** `command` keeps its end, where the outcome is. `results` starts lines with places. */
    look?: 'command' | 'results'
    /** How many lines show at first. */
    most?: number
    /** It shows in full. */
    whole: boolean
    ontoggle: () => void
    /** It is the command and not what it printed. */
    prompt?: boolean
  }

  let { text, look, most = MOST_LINES, whole, ontoggle, prompt = false }: Props = $props()

  const lines = $derived(linesOf(text))
  // A button for a few more lines would take almost as much room as they do.
  const long = $derived(lines.length > most + 4)
  const atEnd = $derived(look === 'command')
  const shown = $derived(!long || whole ? lines : atEnd ? lines.slice(-most) : lines.slice(0, most))
</script>

{#snippet more()}
  {#if long}
    <button type="button" class="more" onclick={ontoggle}>
      {whole ? 'Show less' : `Show all ${lines.length} lines`}
    </button>
  {/if}
{/snippet}

<div class={['output', { prompt }]}>
  {#if atEnd}{@render more()}{/if}
  {#each shown as line, index (index)}
    {const found = $derived(look === 'results' ? placeIn(line) : undefined)}
    <div class={['line', look === 'command' && lookOf(line)]}>
      {#if found}<span>{found.place}</span> {found.text.trim()}{:else}{line || ' '}{/if}
    </div>
  {/each}
  {#if !atEnd}{@render more()}{/if}
</div>

<style>
  .output {
    padding: 8px 12px;
    color: var(--soft);
    font: 12px/19px var(--mono);
  }

  .line {
    overflow-wrap: anywhere;
    white-space: pre-wrap;
  }

  .prompt {
    padding-bottom: 0;
    color: var(--text);
  }

  .prompt .line:first-child::before {
    color: var(--muted);
    content: '$ ';
  }

  .good {
    color: var(--add);
  }

  .bad {
    color: var(--del);
  }

  span {
    color: var(--muted);
  }

  .more {
    display: block;
    width: 100%;
    height: 26px;
    margin: 2px 0 2px -6px;
    padding: 0 6px;
    border-radius: 5px;
    color: var(--muted);
    font: 12px/26px var(--sans);
    text-align: left;
  }

  .more:hover {
    background: var(--veil);
    color: var(--text);
  }
</style>
