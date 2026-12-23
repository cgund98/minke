<script lang="ts">
  import Counts from '../../components/ui/Counts.svelte'
  import Icon from '../../components/ui/Icon.svelte'
  import { sum } from '../../state/branch.svelte'
  import type { ToolId } from '../../state/sidebar.svelte'
  import type { SampleSession } from '../../state/types'
  import { TOOLS } from './windows'

  /** Lists what the sidebar can show, while no window is open. */
  let { session, onopen }: { session: SampleSession; onopen: (id: ToolId) => void } = $props()
</script>

<div>
  <h2>Open a window</h2>
  {#each TOOLS as { id, title, icon, about } (id)}
    <button type="button" onclick={() => onopen(id)}>
      <Icon name={icon} />{title}
      <span>
        {#if id === 'changes' && session.branch.all.length}
          <Counts {...sum(session.branch.all)} />
        {:else}{about(session)}{/if}
      </span>
    </button>
  {/each}
</div>

<style>
  div {
    max-width: 340px;
    margin: 0 auto;
    padding: 48px 16px;
  }

  h2 {
    margin: 0 0 8px 10px;
    font-size: 13px;
    font-weight: 550;
  }

  button {
    display: flex;
    align-items: center;
    gap: 10px;
    width: 100%;
    height: 36px;
    padding: 0 10px;
    border-radius: 6px;
    text-align: left;
  }

  button:hover {
    background: var(--hover);
  }

  button :global(svg) {
    color: var(--muted);
  }

  span {
    margin-left: auto;
    color: var(--muted);
    font-size: 12px;
  }
</style>
