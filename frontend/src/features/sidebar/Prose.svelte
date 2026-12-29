<script lang="ts">
  import { fileOfCode, fileOfLink, type FilePlace } from '../../state/file-links'
  import LazyPicture from '../../components/ui/LazyPicture.svelte'
  import type { PictureAnswer } from '../../components/ui/picture-loading'
  import CodeLines from './CodeLines.svelte'
  import Diagram from './Diagram.svelte'
  import { parse, type Block, type Span } from './markdown'
  import { withPictures } from './pictures'
  import { languageNamed } from './syntax'
  import { base } from './windows'

  interface Props {
    text: string
    /** The file that the text is from. Links in it start there. */
    path?: string
    /**
     * For a chat, which is part of a page and not one of its own: the folder of its worktree. Code
     * that looks like a path is a link there too.
     */
    chatIn?: string
    /** Opens a file of the worktree. */
    onfile?: (place: FilePlace) => void
    /** Draws pictures of the worktree, instead of links to them. */
    picture?: (path: string) => Promise<PictureAnswer>
    /** Claude is still at work, and may make a picture that is missing. */
    waits?: boolean
    /** Claude is at work somewhere, and may change a picture. */
    changing?: boolean
  }

  let { text, path, chatIn, onfile, picture, waits = false, changing = false }: Props = $props()

  // A chat makes new messages for every piece that Claude writes. Most have the same text, and
  // then this stops them from being parsed again.
  const same = $derived(text)
  const parsed = $derived(parse(same))
  const source = $derived({ path, folder: chatIn })
  const blocks = $derived(picture ? withPictures(parsed, source) : parsed)
  const linked = (to: string) => (onfile ? fileOfLink(to, source) : undefined)
  const named = (code: string) =>
    onfile && chatIn !== undefined ? fileOfCode(code, source) : undefined
  const wordsFor = ({ path, line }: FilePlace) => (line ? `${path}, line ${line}` : path)
</script>

{#snippet file(place: FilePlace, content: Span[])}<button
    type="button"
    role="link"
    title={wordsFor(place)}
    onclick={() => onfile?.(place)}
  >
    {@render marked(content, true)}
  </button>{/snippet}

{#snippet marked(spans: Span[], inLink = false)}
  {#each spans as span, index (index)}{#if span.kind === 'text'}{span.text}{:else if span.kind === 'code'}{const place =
        $derived(inLink ? undefined : named(span.text))}{#if place}{@render file(place, [
          span
        ])}{:else}<code>{span.text}</code>{/if}{:else if span.kind === 'strong'}<strong>
        {@render marked(span.spans, inLink)}
      </strong>{:else if span.kind === 'emphasis'}<em>
        {@render marked(span.spans, inLink)}
      </em>{:else if span.kind === 'deleted'}<del>
        {@render marked(span.spans, inLink)}
      </del>{:else if span.kind === 'break'}<br />{:else if span.kind === 'link'}{const place =
        $derived(inLink ? undefined : linked(span.to))}{#if place}{@render file(
          place,
          span.spans
        )}{:else}<span title={span.to}>
          {@render marked(span.spans, true)}
        </span>{/if}{/if}{/each}
{/snippet}

<!-- data-line keeps the place when the view changes to the source. -->
{#snippet list(blocks: Block[], tight: boolean)}
  {#each blocks as block, index (index)}
    {#if block.kind === 'heading'}
      <svelte:element this={`h${Math.min(block.level + 1, 6)}`} data-line={block.line}>
        {@render marked(block.spans)}
      </svelte:element>
    {:else if block.kind === 'code' && block.language === 'mermaid'}
      <div class="figure" data-line={block.line}><Diagram lines={block.lines} {waits} /></div>
    {:else if block.kind === 'code'}
      <!-- svelte-ignore a11y_no_noninteractive_tabindex -->
      <pre data-line={block.line} tabindex="0" role="region" aria-label="Code"><CodeLines
          lines={block.lines}
          language={languageNamed(block.language)}
        /></pre>
    {:else if block.kind === 'list'}
      <svelte:element
        this={block.ordered ? 'ol' : 'ul'}
        start={block.ordered ? block.start : undefined}
        data-line={block.line}
      >
        {#each block.items as item, index (index)}
          <li data-line={item.line} class={{ task: item.checked !== undefined }}>
            {#if item.checked !== undefined}
              <input type="checkbox" checked={item.checked} disabled aria-label="Done" />
            {/if}
            {@render list(item.blocks, !block.loose)}
          </li>
        {/each}
      </svelte:element>
    {:else if block.kind === 'table'}
      <div class="table" data-line={block.line}>
        <table>
          <thead>
            <tr>
              {#each block.head as cell, at (at)}
                <th style:text-align={block.align[at]}>{@render marked(cell)}</th>
              {/each}
            </tr>
          </thead>
          <tbody>
            {#each block.rows as row, index (index)}
              <tr>
                {#each row as cell, at (at)}
                  <td style:text-align={block.align[at]}>{@render marked(cell)}</td>
                {/each}
              </tr>
            {/each}
          </tbody>
        </table>
      </div>
    {:else if block.kind === 'quote'}
      <blockquote data-line={block.line}>{@render list(block.blocks, false)}</blockquote>
    {:else if block.kind === 'pictures'}
      <div class={['pictures', { pairs: block.pictures.length > 1 }]} data-line={block.line}>
        {#each block.pictures as { path, label }, index (index)}
          <figure>
            <LazyPicture
              id={path}
              name={path}
              label={label || base(path)}
              load={picture!}
              height={440}
              named
              {waits}
              {changing}
              onopen={onfile && (() => onfile({ path }))}
            />
            <figcaption>{base(path)}</figcaption>
          </figure>
        {/each}
      </div>
    {:else if block.kind === 'rule'}
      <hr data-line={block.line} />
    {:else if tight}
      {@render marked(block.spans)}
    {:else}
      <p data-line={block.line}>{@render marked(block.spans)}</p>
    {/if}
  {/each}
{/snippet}

<div class={chatIn === undefined ? 'page' : 'prose'}>{@render list(blocks, false)}</div>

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

  :is(.page, .prose) :global(:is(p, ul, ol, pre, blockquote, hr, .table, .pictures, .figure)) {
    margin: 0 0 12px;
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

  /* A list or a paragraph in another part takes no room of its own at the end. */
  :is(li, blockquote) > :global(:last-child) {
    margin-bottom: 0 !important;
  }

  li > :global(:is(ul, ol)) {
    margin: 3px 0 0 !important;
    padding-left: 20px;
  }

  li {
    margin-bottom: 3px;
    padding-left: 3px;
  }

  .task {
    list-style: none;
  }

  .task input {
    margin: 0 6px 0 -20px;
    accent-color: var(--muted);
    vertical-align: -2px;
  }

  del {
    color: var(--muted);
  }

  hr {
    border: 0;
    border-top: 1px solid var(--line);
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

  .pictures {
    display: grid;
    gap: 8px;
  }

  .pairs {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }

  figure {
    min-width: 0;
    margin: 0;
  }

  figcaption {
    margin-top: 6px;
    overflow: hidden;
    color: var(--muted);
    font-size: 12px;
    line-height: 1.4;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  button {
    display: inline;
    text-align: inherit;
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
