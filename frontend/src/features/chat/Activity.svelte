<script lang="ts">
  import { Collapsible } from 'bits-ui'
  import Icon from '../../components/ui/Icon.svelte'
  import type { ActivityDetail } from '../../state/types'

  interface Props {
    label: string
    time: string
    details: ActivityDetail[]
  }

  let { label, time, details }: Props = $props()
</script>

<Collapsible.Root>
  <Collapsible.Trigger>
    {#snippet child({ props })}
      <button {...props}><Icon name="right" size={12} />{label}<span>{time}</span></button>
    {/snippet}
  </Collapsible.Trigger>
  <Collapsible.Content>
    <ul>
      {#each details as detail, index (index)}
        {#if detail.kind === 'file'}
          <li><span>{detail.path}</span><span class="count">{detail.changes}</span></li>
        {:else}
          <li class={detail.kind}><span>{detail.text}</span></li>
        {/if}
      {/each}
    </ul>
  </Collapsible.Content>
</Collapsible.Root>

<style>
  button {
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

  button:hover {
    background: var(--hover);
    color: var(--text);
  }

  button :global(svg) {
    transition: transform 0.12s;
  }

  button[aria-expanded='true'] :global(svg) {
    transform: rotate(90deg);
  }

  button span {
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

  .count {
    flex: none;
    color: var(--muted);
  }

  .command span::before {
    color: var(--muted);
    content: '$ ';
  }
</style>
