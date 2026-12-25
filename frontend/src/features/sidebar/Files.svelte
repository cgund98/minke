<script lang="ts">
  import { Collapsible } from 'bits-ui'
  import Icon from '../../components/ui/Icon.svelte'
  import { folderKey, type Sidebar } from '../../state/sidebar.svelte'
  import type { TreeEntry } from '../../state/types'
  import Blank from './Blank.svelte'
  import { focusTab } from './focus'
  import WindowBar from './WindowBar.svelte'
  import WindowBody from './WindowBody.svelte'

  interface Props {
    sidebar: Sidebar
    /** What the folder is called, and what it is. */
    title: string
    kind?: string
    tree: TreeEntry[]
    /** There is more at the top than `tree` has. */
    truncated?: boolean
    /** Files to mark, and the word for each. */
    marks: Map<string, 'Added' | 'Changed'>
    /** Said when there is nothing in the tree. */
    instead: string
    /** Folders start closed. This gets the path of one that is opened. */
    onfolder?: (path: string) => void
  }

  let {
    sidebar,
    title,
    kind = 'worktree',
    tree,
    truncated = false,
    marks,
    instead,
    onfolder
  }: Props = $props()

  const isOpen = (path: string) => sidebar.toggled.has(folderKey(path)) === !!onfolder

  function toggle(path: string) {
    sidebar.toggle(folderKey(path))
    if (isOpen(path)) onfolder?.(path)
  }

  function open(path: string) {
    sidebar.showFile({ path })
    void focusTab(`file:${path}`)
  }
</script>

{#snippet list(entries: TreeEntry[], depth: number, truncated = false)}
  {#each entries as { path, name, isFolder, entries: inside, truncated: more, problem } (path)}
    {#if isFolder}
      <Collapsible.Root bind:open={() => isOpen(path), () => toggle(path)}>
        <Collapsible.Trigger>
          {#snippet child({ props })}
            <button {...props} class="folder" style:--depth={depth}>
              <Icon name="down" size={12} /><span>{name}</span>
            </button>
          {/snippet}
        </Collapsible.Trigger>
        <Collapsible.Content>
          <!-- A closed folder may hold thousands of rows. -->
          {#if isOpen(path)}
            {#if inside?.length}{@render list(inside, depth + 1, more)}
            {:else}<p style:--depth={depth + 1}>{inside ? 'Empty' : problem || 'Loading…'}</p>{/if}
          {/if}
        </Collapsible.Content>
      </Collapsible.Root>
    {:else}
      {const mark = $derived(marks.get(path))}
      <button type="button" title={path} style:--depth={depth} onclick={() => open(path)}>
        <Icon name="file" /><span>{name}</span>
        {#if mark}
          <span class="sr">, {mark.toLowerCase()}</span>
          <span class={['mark', { added: mark === 'Added' }]} title={mark} aria-hidden="true">
            {mark.charAt(0).replace('C', 'M')}
          </span>
        {/if}
      </button>
    {/if}
  {/each}
  {#if truncated}
    <p style:--depth={depth}>Only the first {entries.length.toLocaleString('en-US')} are shown.</p>
  {/if}
{/snippet}

<WindowBar>
  <span>{title}</span>
  {#snippet end()}{kind}{/snippet}
</WindowBar>
<WindowBody {sidebar} id="files">
  {#if tree.length}
    <div class="tree">{@render list(tree, 0, truncated)}</div>
  {:else}
    <Blank>{instead}</Blank>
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

  p {
    margin: 0;
    padding: 4px 8px 4px calc(27px + var(--depth) * 17px);
    color: var(--muted);
    font-size: 12px;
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
