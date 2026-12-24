<script lang="ts">
  import { DropdownMenu, ToggleGroup } from 'bits-ui'
  import { tick, untrack, type Snippet } from 'svelte'
  import Counts from '../../components/ui/Counts.svelte'
  import IconButton from '../../components/ui/IconButton.svelte'
  import type { Branch } from '../../state/branch.svelte'
  import type { FilePlace } from '../../state/file-links'
  import type { Sidebar } from '../../state/sidebar.svelte'
  import type { FileText } from '../../state/types'
  import Blank from './Blank.svelte'
  import { focusTab } from './focus'
  import Prose from './Prose.svelte'
  import Source from './Source.svelte'
  import { languageOf } from './syntax'
  import WindowBar from './WindowBar.svelte'
  import WindowBody from './WindowBody.svelte'
  import { base, folder } from './windows'

  interface Props {
    sidebar: Sidebar
    branch: Branch
    path: string
    file?: FileText
    /** Said in place of the file, such as that it is missing. */
    instead?: string
    /** Reads the file again. Ends once that is on the page. */
    refresh?: () => Promise<void>
    /** Menu items above the others. */
    actions?: Snippet
  }

  let { sidebar, branch, path, file, instead, refresh, actions }: Props = $props()

  const change = $derived(branch.all.find((each) => each.path === path))
  const markdown = $derived(languageOf(path) === 'md' && !!file && !file.excerpt)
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
    scrollTo(at)
  }

  function scrollTo(line: number) {
    if (!body) return
    const place = numbered().findLast((element) => lineOf(element) <= line)
    if (line === 1 || !place) body.scrollTop = 0
    else body.scrollTop += place.getBoundingClientRect().top - body.getBoundingClientRect().top - 12
  }

  // A link has asked for a line. The file may not be there yet, and what is shown may be older
  // than the link.
  const hasFile = $derived(!!file)
  $effect(() => {
    const { place } = sidebar
    if (place?.path !== path || !hasFile || !body) return
    let isOver = false
    void (async () => {
      await untrack(() => refresh?.())
      await tick()
      if (isOver) return
      scrollTo(place.line ?? 1)
      sidebar.place = undefined
    })()
    return () => (isOver = true)
  })

  function open(place: FilePlace) {
    sidebar.showFile(place, sidebar.paneOf(`file:${path}`))
    void focusTab(`file:${place.path}`)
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
          {@render actions?.()}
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

<WindowBody {sidebar} id="file:{path}" label={file ? base(path) : undefined} bind:element={body}>
  {#if !file}
    <Blank>{instead}</Blank>
  {:else if view === 'rendered'}
    <Prose text={file.lines.join('\n')} {path} onfile={open} />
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
