<script lang="ts">
  import Icon from '../../components/ui/Icon.svelte'
  import type { FeedbackItem } from '../../state/types'

  /** Pull request feedback that was sent to Claude, as one bubble. */
  interface Props {
    pr: number
    items: FeedbackItem[]
    linkTo: (path: string) => (() => void) | undefined
  }

  let { pr, items, linkTo }: Props = $props()

  const FEW = 4
  let all = $state(false)
  const shown = $derived(all || items.length <= FEW ? items : items.slice(0, 3))
  const lead = $derived(`Address this feedback on PR #${pr}`)
</script>

<section aria-label={lead}>
  <h3><span class="sr">You:</span> {lead}</h3>
  <ul>
    {#each shown as { kind, from, file, line, text }, index (index)}
      {const open = $derived(linkTo(file))}
      <li class={kind}>
        <Icon name={kind === 'check' ? 'failed' : 'comment'} size={14} />
        <div>
          <p class="top">
            <b>{from}</b>{kind === 'check' ? ' failed' : ''}
            <code title="{file}:{line}">
              {#if open}
                <button type="button" class="place" onclick={open}>
                  {file.split('/').pop()}:{line}
                </button>
              {:else}{file.split('/').pop()}:{line}{/if}
            </code>
          </p>
          <p class="text">{text}</p>
        </div>
      </li>
    {/each}
  </ul>
  {#if items.length > FEW}
    <button type="button" class="all" aria-expanded={all} onclick={() => (all = !all)}>
      {all ? 'Show less' : `Show all ${items.length}`}
    </button>
  {/if}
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

  .all:hover {
    background: var(--veil);
    color: var(--text);
  }
</style>
