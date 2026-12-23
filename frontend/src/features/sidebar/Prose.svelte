<script lang="ts">
  import Highlighted from './Highlighted.svelte'
  import { parse, type Span } from './markdown'

  interface Props {
    lines: string[]
    /** Where the text is from. Links in it start there. */
    path?: string
    /** Opens another file of the worktree. */
    onfile?: (path: string) => void
    /** Part of a page, not a page of its own. */
    inline?: boolean
  }

  let { lines, path = '', onfile, inline = false }: Props = $props()
</script>

{#snippet marked(spans: Span[])}
  {#each spans as span, index (index)}{#if span.kind === 'code'}<code>
        {span.text}
      </code>{:else if span.kind === 'strong'}<strong>
        {span.text}
      </strong>{:else if span.kind === 'link' && span.path && onfile}<button
        type="button"
        role="link"
        title={span.path}
        onclick={() => onfile(span.path!)}
      >
        {span.text}
      </button>{:else if span.kind === 'link'}<span title={span.to}>
        {span.text}
      </span>{:else}{span.text}{/if}{/each}
{/snippet}

<!-- data-line keeps the place when the view changes to the source. -->
<div class={inline ? 'prose' : 'page'}>
  {#each parse(lines, path) as block (block.line)}
    {#if block.kind === 'heading'}
      <svelte:element this={`h${Math.min(block.level + 1, 6)}`} data-line={block.line}>
        {@render marked(block.spans)}
      </svelte:element>
    {:else if block.kind === 'code'}
      <!-- svelte-ignore a11y_no_noninteractive_tabindex -->
      <pre
        data-line={block.line}
        tabindex="0"
        role="region"
        aria-label="Code">{#each block.lines as line, index (index)}<Highlighted
            text={`${line}\n`}
            language={block.language}
          />{/each}</pre>
    {:else if block.kind === 'list'}
      <svelte:element this={block.ordered ? 'ol' : 'ul'} data-line={block.line}>
        {#each block.items as item (item.line)}
          <li data-line={item.line}>{@render marked(item.spans)}</li>
        {/each}
      </svelte:element>
    {:else if block.kind === 'table'}
      <div class="table" data-line={block.line}>
        <table>
          <thead>
            <tr>
              {#each block.head as cell, index (index)}<th>{@render marked(cell)}</th>{/each}
            </tr>
          </thead>
          <tbody>
            {#each block.rows as row, index (index)}
              <tr>
                {#each row as cell, at (at)}<td>{@render marked(cell)}</td>{/each}
              </tr>
            {/each}
          </tbody>
        </table>
      </div>
    {:else if block.kind === 'quote'}
      <blockquote data-line={block.line}>{@render marked(block.spans)}</blockquote>
    {:else}
      <p data-line={block.line}>{@render marked(block.spans)}</p>
    {/if}
  {/each}
</div>

<style>
  .prose {
    min-width: 0;
    line-height: 1.6;
  }

  .page {
    max-width: 708px;
    margin: 0 auto;
    padding: 20px 24px 48px;
    font-size: 14px;
    line-height: 1.65;
  }

  :is(.page, .prose) > :global(*) {
    margin: 0 0 12px;
    color: var(--soft);
    overflow-wrap: anywhere;
  }

  :is(.page, .prose) > :global(:is(h2, h3, h4, h5, h6)) {
    margin: 22px 0 6px;
    color: var(--text);
    font-size: 14px;
    font-weight: 600;
    line-height: 1.3;
    text-wrap: balance;
  }

  :is(.page, .prose) > :global(h2) {
    margin: 0 0 12px;
    font-size: 21px;
  }

  :is(.page, .prose) > :global(h3) {
    margin: 28px 0 8px;
    font-size: 16px;
  }

  :is(.page, .prose) > :global(:is(ul, ol)) {
    padding-left: 22px;
  }

  .prose > :global(:first-child) {
    margin-top: 0;
  }

  .prose > :global(:last-child) {
    margin-bottom: 0;
  }

  li {
    margin-bottom: 3px;
    padding-left: 3px;
  }

  li::marker {
    color: var(--muted);
  }

  strong {
    color: var(--text);
    font-weight: 600;
  }

  code {
    color: var(--code);
    font-size: 12.5px;
  }

  button {
    color: var(--text);
    text-decoration: underline;
    text-decoration-color: var(--muted);
    text-underline-offset: 3px;
  }

  button:hover {
    text-decoration-color: currentcolor;
  }

  pre {
    padding: 11px 14px;
    overflow-x: auto;
    border-radius: 8px;
    background: var(--field);
    font: 12px/20px var(--mono);
    overflow-wrap: normal;
  }

  blockquote {
    padding-left: 14px;
    border-left: 2px solid var(--field-line);
  }

  .table {
    overflow-x: auto;
  }

  table {
    width: 100%;
    border-collapse: collapse;
    font-size: 13px;
    line-height: 1.5;
    overflow-wrap: normal;
  }

  th,
  td {
    padding: 7px 14px 7px 0;
    border-bottom: 1px solid var(--line);
    text-align: left;
    vertical-align: top;
  }

  th {
    color: var(--muted);
    font-weight: 500;
  }
</style>
