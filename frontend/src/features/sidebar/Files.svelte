<script lang="ts">
  import { Collapsible } from 'bits-ui'
  import Icon from '../../components/ui/Icon.svelte'
  import { treeOf, type Entry } from '../../mock/files'
  import type { SampleSession } from '../../state/types'
  import Blank from './Blank.svelte'
  import { focusTab } from './focus'
  import WindowBar from './WindowBar.svelte'
  import WindowBody from './WindowBody.svelte'

  let { session }: { session: SampleSession } = $props()

  const sidebar = $derived(session.sidebar)
  const tree = $derived(treeOf(session))
  const changed = $derived(
    new Map(session.branch.all.map(({ path, removed }) => [path, removed > 0]))
  )

  function open(path: string) {
    sidebar.show(`file:${path}`)
    void focusTab(`file:${path}`)
  }
</script>

{#snippet list(entries: Entry[], depth: number)}
  {#each entries as { path, name, entries: inside } (path)}
    {#if inside}
      <Collapsible.Root
        bind:open={() => !sidebar.toggled.has(`dir:${path}`), () => sidebar.toggle(`dir:${path}`)}
      >
        <Collapsible.Trigger>
          {#snippet child({ props })}
            <button {...props} class="folder" style:--depth={depth}>
              <Icon name="down" size={12} /><span>{name}</span>
            </button>
          {/snippet}
        </Collapsible.Trigger>
        <Collapsible.Content>{@render list(inside, depth + 1)}</Collapsible.Content>
      </Collapsible.Root>
    {:else}
      <button type="button" title={path} style:--depth={depth} onclick={() => open(path)}>
        <Icon name="file" /><span>{name}</span>
        {#if changed.has(path)}
          <span class="sr">, {changed.get(path) ? 'changed' : 'added'}</span>
          <span
            class={['mark', { added: !changed.get(path) }]}
            title={changed.get(path) ? 'Changed' : 'Added'}
            aria-hidden="true"
          >
            {changed.get(path) ? 'M' : 'A'}
          </span>
        {/if}
      </button>
    {/if}
  {/each}
{/snippet}

<WindowBar>
  <span>{session.worktree}</span>
  {#snippet end()}worktree{/snippet}
</WindowBar>
<WindowBody {sidebar} id="files">
  {#if tree.length}
    <div class="tree">{@render list(tree, 0)}</div>
  {:else}
    <Blank>This session's files are not in the sample data. HAR-142 has some.</Blank>
  {/if}
</WindowBody>

<style>
  .tree {
    padding: 6px 8px;
  }

  button {
    display: flex;
    align-items: center;
    gap: 7px;
    width: 100%;
    height: 28px;
    padding: 0 8px 0 calc(8px + var(--depth) * 17px);
    border-radius: 6px;
    text-align: left;
  }

  button:hover {
    background: var(--hover);
  }

  button:focus-visible {
    outline-offset: -2px;
  }

  button :global(svg) {
    color: var(--muted);
    transition: transform 0.12s;
  }

  .folder :global(svg) {
    margin: 0 2px;
  }

  .folder[aria-expanded='false'] :global(svg) {
    transform: rotate(-90deg);
  }

  .mark {
    margin-left: auto;
    color: var(--soft);
    font-size: 12px;
  }

  .added {
    color: var(--add);
  }
</style>
