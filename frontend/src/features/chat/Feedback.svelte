<script lang="ts">
  import Icon from '../../components/ui/Icon.svelte'
  import type { FeedbackItem } from '../../state/types'

  /** Code review feedback that was sent to Claude, as one bubble. */
  interface Props {
    /** What the person says about it. */
    lead: string
    /** Why Claude does not have it yet. */
    note?: string
    items: FeedbackItem[]
    linkTo: (path: string) => (() => void) | undefined
  }

  let { lead, note, items, linkTo }: Props = $props()

  const FEW = 4
  let all = $state(false)
  /** What does not fit into three lines, or is only for who asks. */
  const isLong = ({ text, output }: FeedbackItem) =>
    !!output || text.length > 240 || text.split('\n').length > 3
  const hasMore = $derived(items.length > FEW || items.some(isLong))
  const place = ({ file, line }: FeedbackItem) =>
    file && [file.split('/').pop(), line].filter(Boolean).join(':')
  const shown = $derived(all || items.length <= FEW ? items : items.slice(0, 3))
</script>

<section aria-label={lead}>
  <h3><span class="sr">You:</span> {lead}</h3>
  <ul>
    {#each shown as item, index (index)}
      {const { kind, from, file, line, text, output } = $derived(item)}
      {const open = $derived(file ? linkTo(file) : undefined)}
      <li class={kind}>
        <Icon name={kind === 'check' ? 'failed' : 'comment'} size={14} />
        <div>
          <p class="top">
            <b>{from}</b>{kind === 'check' ? ' failed' : ''}
            {#if file}
              <code title={line ? `${file}:${line}` : file}>
                {#if open}
                  <button type="button" class="place" onclick={open}>{place(item)}</button>
                {:else}{place(item)}{/if}
              </code>
            {/if}
          </p>
          <p class={['text', { cut: !all }]}>{text}</p>
          {#if all && output}<pre>{output}</pre>{/if}
        </div>
      </li>
    {/each}
  </ul>
  {#if hasMore}
    <button type="button" class="all" aria-expanded={all} onclick={() => (all = !all)}>
      {all ? 'Show less' : items.length > FEW ? `Show all ${items.length}` : 'Show all'}
    </button>
  {/if}
  {#if note}<small>{note}</small>{/if}
</section>

<style>
  section {
    max-width: 560px;
    margin: 24px 0 24px auto;
    border-radius: 10px;
    background: var(--bubble);
    font-size: 13px;
    line-height: 20px;
  }

  h3 {
    margin: 0;
    padding: 10px 14px 9px;
    font-size: 13px;
    font-weight: 550;
  }

  ul {
    margin: 0;
    padding: 0;
    list-style: none;
  }

  li {
    display: flex;
    gap: 10px;
    padding: 9px 14px 11px;
    border-top: 1px solid var(--line);
  }

  li > :global(svg) {
    margin-top: 3px;
    color: var(--muted);
  }

  .check > :global(svg) {
    color: var(--del);
  }

  div {
    flex: 1;
    min-width: 0;
  }

  p {
    margin: 0;
  }

  .top {
    display: flex;
    align-items: baseline;
    gap: 5px;
    color: var(--muted);
  }

  b {
    color: var(--text);
    font-weight: 550;
  }

  code {
    min-width: 0;
    margin-left: auto;
    overflow: hidden;
    font-size: 12px;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .text {
    color: var(--soft);
    overflow-wrap: anywhere;
    white-space: pre-line;
  }

  .cut {
    display: -webkit-box;
    overflow: hidden;
    -webkit-box-orient: vertical;
    -webkit-line-clamp: 3;
    line-clamp: 3;
  }

  pre {
    max-height: 320px;
    margin: 6px 0 0;
    overflow: auto;
    color: var(--soft);
    font-size: 12px;
    line-height: 18px;
  }

  .place:hover {
    color: var(--text);
    text-decoration: underline;
    text-underline-offset: 3px;
  }

  .all {
    width: 100%;
    height: 32px;
    padding: 0 14px 0 38px;
    border-top: 1px solid var(--line);
    border-radius: 0 0 10px 10px;
    color: var(--soft);
    font-size: 12.5px;
    text-align: left;
  }

  small {
    display: block;
    padding: 6px 14px 9px;
    border-top: 1px solid var(--line);
    color: var(--muted);
    font-size: 12.5px;
  }

  .all:hover {
    background: var(--veil);
    color: var(--text);
  }
</style>
