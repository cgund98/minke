<script lang="ts">
  import { DropdownMenu, ToggleGroup } from 'bits-ui'
  import { tick } from 'svelte'
  import Counts from '../../components/ui/Counts.svelte'
  import IconButton from '../../components/ui/IconButton.svelte'
  import { readFile } from '../../mock/files'
  import type { SampleSession } from '../../state/types'
  import Blank from './Blank.svelte'
  import { focusTab } from './focus'
  import Prose from './Prose.svelte'
  import Source from './Source.svelte'
  import { languageOf } from './syntax'
  import WindowBar from './WindowBar.svelte'
  import WindowBody from './WindowBody.svelte'
  import { base, folder } from './windows'

  let { session, path }: { session: SampleSession; path: string } = $props()

  const sidebar = $derived(session.sidebar)
  const file = $derived(readFile(session, path))
  const change = $derived(session.branch.all.find((each) => each.path === path))
  const markdown = $derived(languageOf(path) === 'md' && file.kind === 'text' && !file.excerpt)
  const view = $derived(markdown && !sidebar.sources.has(path) ? 'rendered' : 'source')
  const wrap = $derived(!sidebar.toggled.has('wrap'))

  let body = $state<HTMLElement>()

  /** Both views number their parts by source line, so the place is kept between them. */
  const numbered = () => [...(body?.querySelectorAll<HTMLElement>('[data-line]') ?? [])]
  const lineOf = (element: HTMLElement) => Number(element.dataset.line)

  async function show(next: string) {
    if (!body || next === view || !next) return
    const top = body.getBoundingClientRect().top
    const line = body.scrollTop
      ? numbered().find((element) => element.getBoundingClientRect().bottom > top + 8)
      : undefined
    const at = line ? lineOf(line) : 1
    if (next === 'source') sidebar.sources.add(path)
    else sidebar.sources.delete(path)
    await tick()
    const place = numbered().findLast((element) => lineOf(element) <= at)
    if (at === 1 || !place) body.scrollTop = 0
    else body.scrollTop += place.getBoundingClientRect().top - top - 12
  }

  function open(other: string) {
    sidebar.show(`file:${other}`, sidebar.paneOf(`file:${path}`))
    void focusTab(`file:${other}`)
  }
</script>

<WindowBar>
  <span class="path" title={path}>
    {#if folder(path)}{folder(path).replaceAll('/', ' / ')} /{/if} <b>{base(path)}</b>
  </span>
  {#snippet end()}
    {#if markdown}
      <ToggleGroup.Root
        type="single"
        aria-label="View"
        bind:value={() => view, (next) => void show(next)}
      >
        {#each ['Rendered', 'Source'] as label (label)}
          <ToggleGroup.Item value={label.toLowerCase()}>
            {#snippet child({ props })}<button {...props}>{label}</button>{/snippet}
          </ToggleGroup.Item>
        {/each}
      </ToggleGroup.Root>
    {/if}
    {#if change}
      <button
        type="button"
        title="Show changes"
        aria-label="Show changes: {change.added} added, {change.removed} removed"
        onclick={() => sidebar.showChange(path)}
      >
        <Counts added={change.added} removed={change.removed} />
      </button>
    {/if}
    <DropdownMenu.Root>
      <DropdownMenu.Trigger>
        {#snippet child({ props })}
          <IconButton {...props} icon="more" label="File actions" />
        {/snippet}
      </DropdownMenu.Trigger>
      <DropdownMenu.Portal>
        <DropdownMenu.Content class="popover" style="width: 210px" align="end" sideOffset={4}>
          <DropdownMenu.Group>
            <DropdownMenu.GroupHeading class="group">Open in</DropdownMenu.GroupHeading>
            <!-- These need a real worktree. -->
            {#each ['VS Code', 'Zed', 'Finder'] as app (app)}
              <DropdownMenu.Item class="item">{app}</DropdownMenu.Item>
            {/each}
          </DropdownMenu.Group>
          <DropdownMenu.Separator class="separator" />
          <DropdownMenu.Item class="item" onSelect={() => navigator.clipboard.writeText(path)}>
            Copy path
          </DropdownMenu.Item>
          {#if view === 'source'}
            <DropdownMenu.Item class="item" onSelect={() => sidebar.toggle('wrap')}>
              {wrap ? 'Do not wrap long lines' : 'Wrap long lines'}
            </DropdownMenu.Item>
          {/if}
        </DropdownMenu.Content>
      </DropdownMenu.Portal>
    </DropdownMenu.Root>
  {/snippet}
</WindowBar>

<WindowBody
  {sidebar}
  id="file:{path}"
  label={file.kind === 'text' ? base(path) : undefined}
  bind:element={body}
>
  {#if file.kind === 'missing'}
    <Blank>
      This file is not in the worktree. It may have been moved or deleted, or not written yet.
    </Blank>
  {:else if file.kind === 'unknown'}
    <Blank>This file's contents are not in the sample data.</Blank>
  {:else if view === 'rendered'}
    <Prose lines={file.lines} {path} onfile={open} />
  {:else}
    <Source lines={file.lines} first={file.first} {path} edits={file.edits} {wrap} />
    {#if file.excerpt}<p>An excerpt. The rest of the file is not in the sample data.</p>{/if}
  {/if}
</WindowBody>

<style>
  .path {
    overflow: hidden;
    color: var(--muted);
    text-overflow: ellipsis;
  }

  b {
    color: var(--text);
    font-weight: 500;
  }

  button {
    height: 24px;
    padding: 0 8px;
    border-radius: 6px;
    color: var(--muted);
    font-variant-numeric: tabular-nums;
  }

  button:hover {
    background: var(--hover);
    color: var(--text);
  }

  button[data-state='on'] {
    background: var(--selected);
    color: var(--text);
  }

  p {
    margin: 0;
    padding: 0 14px 12px 44px;
    color: var(--muted);
    font-size: 12px;
  }
</style>
