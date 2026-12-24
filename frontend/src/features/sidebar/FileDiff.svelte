<script lang="ts">
  import { Collapsible } from 'bits-ui'
  import Counts from '../../components/ui/Counts.svelte'
  import Icon from '../../components/ui/Icon.svelte'
  import type { FileCount, Hunk } from '../../state/types'
  import DiffLines from './DiffLines.svelte'
  import { base, folder } from './windows'

  interface Props {
    file: FileCount & {
      hunks: Hunk[]
      /** Said below the lines, such as why there are none. */
      note?: string
    }
    open: boolean
    ontoggle: () => void
  }

  let { file, open, ontoggle }: Props = $props()
</script>

<div class="file" data-path={file.path}>
  <Collapsible.Root bind:open={() => open, ontoggle}>
    <Collapsible.Trigger>
      {#snippet child({ props })}
        <button {...props} title={file.path}>
          <Icon name="down" size={12} />
          <span class="name">{base(file.path)}</span>
          <span class="folder">{folder(file.path)}</span>
          <span class="counts"><Counts added={file.added} removed={file.removed} /></span>
        </button>
      {/snippet}
    </Collapsible.Trigger>
    <Collapsible.Content>
      <DiffLines hunks={file.hunks} />
      {#if file.note}<p>{file.note}</p>{/if}
    </Collapsible.Content>
  </Collapsible.Root>
</div>

<style>
  .file {
    border-bottom: 1px solid var(--line);
  }

  button {
    position: sticky;
    z-index: 1;
    top: 0;
    display: flex;
    align-items: center;
    gap: 8px;
    width: 100%;
    height: 34px;
    padding: 0 14px;
    background: var(--rail);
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

  button[aria-expanded='false'] :global(svg) {
    transform: rotate(-90deg);
  }

  .name {
    flex: none;
  }

  .folder {
    min-width: 0;
    overflow: hidden;
    color: var(--muted);
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .counts {
    flex: none;
    margin-left: auto;
    font-size: 12px;
    font-variant-numeric: tabular-nums;
  }

  p {
    margin: 0;
    padding: 0 14px 8px 60px;
    color: var(--muted);
    font: 12px/20px var(--sans);
  }
</style>
