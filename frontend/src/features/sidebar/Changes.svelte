<script lang="ts">
  import { Select } from 'bits-ui'
  import Counts from '../../components/ui/Counts.svelte'
  import Icon from '../../components/ui/Icon.svelte'
  import { shortSha, sum, type Branch } from '../../state/branch.svelte'
  import type { Sidebar } from '../../state/sidebar.svelte'
  import { many } from '../../state/status'
  import type { FileCount, Hunk } from '../../state/types'
  import Blank from './Blank.svelte'
  import FileDiff from './FileDiff.svelte'
  import WindowBar from './WindowBar.svelte'
  import WindowBody from './WindowBody.svelte'
  import { base } from './windows'

  interface Props {
    sidebar: Sidebar
    branch: Branch
    files: (FileCount & { hunks: Hunk[]; note?: string })[]
    /** Said in place of the files, such as that they are not there yet. */
    instead?: string
  }

  let { sidebar, branch, files, instead }: Props = $props()

  const all = $derived({ value: 'all', label: 'All changes', note: branch.base })
  const scopes = $derived([
    ...(branch.paused
      ? [{ value: 'conflict', label: 'Conflict', note: many(branch.paused.files.length, 'file') }]
      : []),
    all,
    { value: 'uncommitted', label: 'Uncommitted', note: many(branch.files.length, 'file') },
    ...(branch.remote ? [{ value: 'push', label: 'Since last push', note: 'origin' }] : [])
  ])
  const commit = $derived(branch.commitOf(sidebar.scope))
  // A squashed commit is gone, and so is what it showed.
  const scope = $derived(scopes.find(({ value }) => value === sidebar.scope) ?? all)
  const none = $derived(
    { uncommitted: 'Everything is committed.', push: 'Nothing has changed since the last push.' }[
      scope.value
    ] ?? 'No changes yet.'
  )

  let body = $state<HTMLElement>()

  function jump(path: string) {
    const card = [...(body?.querySelectorAll<HTMLElement>('[data-path]') ?? [])].find(
      (element) => element.dataset.path === path
    )
    if (body && card)
      body.scrollTop += card.getBoundingClientRect().top - body.getBoundingClientRect().top
  }

  // Something elsewhere, such as a file in the chat, asked for one file.
  $effect(() => {
    if (!sidebar.target || !body) return
    jump(sidebar.target)
    sidebar.target = undefined
  })
</script>

<WindowBar>
  <Select.Root
    type="single"
    allowDeselect={false}
    bind:value={
      () => (commit ? commit.sha : scope.value),
      (value) => {
        sidebar.scope = value
        sidebar.scrolled.delete('changes')
      }
    }
  >
    <Select.Trigger
      class="trigger"
      style="margin-left: -7px; color: var(--text)"
      aria-label="Show: {commit ? `Commit ${shortSha(commit)}` : scope.label}"
    >
      {#if commit}Commit <code>{shortSha(commit)}</code>
      {:else if scope.value === 'uncommitted' || scope.value === 'conflict'}{scope.label}
      {:else}{scope.note} <span class="arrow">→</span> working tree{/if}
      <Icon name="down" size={12} />
    </Select.Trigger>
    <Select.Portal>
      <Select.Content class="popover" style="width: 210px" align="start" sideOffset={4}>
        {#each scopes as { value, label, note } (value)}
          <Select.Item class="item" {value} {label}>
            <span>{label}</span>
            <small>{note}</small>
            {#if !commit && value === scope.value}<Icon name="check" size={14} />{/if}
          </Select.Item>
        {/each}
      </Select.Content>
    </Select.Portal>
  </Select.Root>
  {#snippet end()}
    <span>{many(files.length, 'file')} <Counts {...sum(files)} /></span>
  {/snippet}
</WindowBar>

<div class="review">
  {#if files.length}
    <!-- Only where there is room for it beside the diff. -->
    <nav aria-label="Changed files">
      {#each files as file (file.path)}
        <button type="button" title={file.path} onclick={() => jump(file.path)}>
          <span class="name">{base(file.path)}</span>
          <span class="counts"><Counts added={file.added} removed={file.removed} /></span>
        </button>
      {/each}
    </nav>
  {/if}
  <WindowBody {sidebar} id="changes" label="Diff" bind:element={body}>
    {#each files as file (file.path)}
      <FileDiff
        {file}
        open={!sidebar.toggled.has(`diff:${file.path}`)}
        ontoggle={() => sidebar.toggle(`diff:${file.path}`)}
      />
    {:else}
      <Blank>{instead ?? none}</Blank>
    {/each}
  </WindowBody>
</div>

<style>
  .arrow {
    color: var(--muted);
  }

  .review {
    display: flex;
    flex: 1;
    min-height: 0;
  }

  nav {
    display: none;
  }

  @container window (min-width: 760px) {
    nav {
      display: block;
      flex: none;
      width: 240px;
      padding: 8px;
      overflow-y: auto;
      border-right: 1px solid var(--line);
    }
  }

  button {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 10px;
    width: 100%;
    height: 28px;
    padding: 0 8px;
    border-radius: 6px;
    color: var(--soft);
  }

  button:hover {
    background: var(--hover);
    color: var(--text);
  }

  .name {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .counts {
    flex: none;
    font-size: 12px;
    font-variant-numeric: tabular-nums;
  }
</style>
