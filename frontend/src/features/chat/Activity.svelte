<script lang="ts">
  import { Collapsible } from 'bits-ui'
  import Icon from '../../components/ui/Icon.svelte'
  import type { ActivityDetail } from '../../state/types'

  interface Props {
    label: string
    time: string
    details: ActivityDetail[]
    linkTo: (path: string) => (() => void) | undefined
  }

  let { label, time, details, linkTo }: Props = $props()
</script>

<Collapsible.Root>
  <Collapsible.Trigger>
    {#snippet child({ props })}
      <button {...props} class="summary">
        <Icon name="right" size={12} />{label}<span>{time}</span>
      </button>
    {/snippet}
  </Collapsible.Trigger>
  <Collapsible.Content>
    <ul>
      {#each details as detail, index (index)}
        {#if detail.kind === 'file'}
          {const open = $derived(linkTo(detail.path))}
          <li>
            {#if open}
              <button type="button" class="file" title="Show changes" onclick={open}>
                {detail.path}
              </button>
            {:else}<span>{detail.path}</span>{/if}
            <span class="count">{detail.changes}</span>
          </li>
        {:else}
          <li class={detail.kind}>
            <span title={detail.text}>{detail.text}</span>
            {#if detail.result}<span class="count">{detail.result}</span>{/if}
          </li>
        {/if}
      {/each}
    </ul>
  </Collapsible.Content>
</Collapsible.Root>

<style>
  .summary {
    display: flex;
    align-items: center;
    gap: 7px;
    min-height: 28px;
    margin-left: -6px;
    padding: 0 9px 0 6px;
    border-radius: 6px;
    color: var(--muted);
    font-size: 13px;
  }

  .summary:hover {
    background: var(--hover);
    color: var(--text);
  }

  .summary :global(svg) {
    transition: transform 0.12s;
  }

  .summary[aria-expanded='true'] :global(svg) {
    transform: rotate(90deg);
  }

  .summary span {
    color: var(--faint);
    font-variant-numeric: tabular-nums;
  }

  ul {
    margin: 4px 0 4px 6px;
    padding: 4px 0 4px 15px;
    border-left: 1px solid var(--line);
    color: var(--soft);
    font: 12.5px/26px var(--mono);
    list-style: none;
  }

  li {
    display: flex;
    justify-content: space-between;
    gap: 12px;
  }

  li > :first-child {
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .file {
    text-align: left;
  }

  .file:hover {
    color: var(--text);
    text-decoration: underline;
    text-underline-offset: 3px;
  }

  .count {
    flex: none;
    color: var(--muted);
  }

  .command span:first-child::before {
    color: var(--muted);
    content: '$ ';
  }
</style>
