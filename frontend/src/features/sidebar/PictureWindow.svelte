<script lang="ts">
  import { ToggleGroup } from 'bits-ui'
  import { onMount, untrack, type Snippet } from 'svelte'
  import BlobImage from '../../components/ui/BlobImage.svelte'
  import IconButton from '../../components/ui/IconButton.svelte'
  import { keepTrying, NOT_LOADED, type PictureAnswer } from '../../components/ui/picture-loading'
  import type { LiveSession } from '../../state/live-session.svelte'
  import type { WindowId } from '../../state/sidebar.svelte'
  import Blank from './Blank.svelte'
  import FileMenu from './FileMenu.svelte'
  import { picturesIn } from './pictures'
  import WindowBar from './WindowBar.svelte'
  import WindowBody from './WindowBody.svelte'
  import { base, folder } from './windows'

  /** A picture, and the way to the others in the chat. */
  interface Props {
    session: LiveSession
    id: WindowId
    path: string
    /** What Copy path copies, if it is not the path. */
    copied?: string
    /** Where the file is on this computer. */
    inFinder: string
    /** Another one when the picture has changed. */
    version: string
    load: () => Promise<PictureAnswer>
    /** Menu items above the others. */
    actions?: Snippet
  }

  let { session, id, path, copied = path, inFinder, version, load, actions }: Props = $props()

  /** Kept in `toggled`, so that it goes for every picture of the session. */
  const FULL = 'full-size'

  const { sidebar } = $derived(session)
  const isFull = $derived(sidebar.toggled.has(FULL))

  let shown = $state.raw<Blob | string>()
  const sameVersion = $derived(version)
  $effect(() => {
    void sameVersion
    return keepTrying(
      () => untrack(load),
      (answer) => {
        shown = answer ?? NOT_LOADED
        return answer !== undefined
      }
    )
  })

  const all = $derived(picturesIn(session.messages, session.info.folder))
  const at = $derived(all.indexOf(id))
  const steps = $derived([
    { icon: 'left', label: 'Previous picture', to: all[at - 1] },
    { icon: 'right', label: 'Next picture', to: all[at + 1] }
  ] as const)

  let arrows = $state<HTMLButtonElement[]>([])

  function step(to: WindowId, by: 0 | 1) {
    sidebar.stepped = by
    sidebar.replace(id, to)
  }

  // Another window was here, and the arrow that was pressed has gone with it. At the end, only the
  // way back is left.
  onMount(() => {
    const by = sidebar.stepped
    sidebar.stepped = undefined
    if (by === undefined || document.activeElement !== document.body) return
    const pressed = arrows[by]
    ;(pressed?.disabled ? arrows[1 - by] : pressed)?.focus()
  })
</script>

<WindowBar>
  <span class="path" title={path}>
    {#if folder(path)}{folder(path).replaceAll('/', ' / ')} /{/if} <b>{base(path)}</b>
  </span>
  {#snippet end()}
    <ToggleGroup.Root
      type="single"
      aria-label="Size"
      bind:value={
        () => (isFull ? 'full' : 'fit'),
        (next) => {
          if (next && (next === 'full') !== isFull) sidebar.toggle(FULL)
        }
      }
    >
      {#each [['fit', 'Fit'], ['full', 'Full size']] as [value = '', label] (value)}
        <ToggleGroup.Item {value}>
          {#snippet child({ props })}<button {...props}>{label}</button>{/snippet}
        </ToggleGroup.Item>
      {/each}
    </ToggleGroup.Root>
    {#if at >= 0 && all.length > 1}
      {#each steps as { icon, label, to }, index (icon)}
        <IconButton
          {icon}
          {label}
          disabled={!to}
          bind:element={arrows[index]}
          onclick={() => to && step(to, index as 0 | 1)}
        />
      {/each}
    {/if}
    <FileMenu
      path={copied}
      {inFinder}
      onproblem={(problem) => (session.problem = problem)}
      {actions}
    />
  {/snippet}
</WindowBar>

<WindowBody {sidebar} {id}>
  {#if shown instanceof Blob}
    <!-- The keyboard can scroll it. -->
    <!-- svelte-ignore a11y_no_noninteractive_tabindex -->
    <div class={{ full: isFull }} tabindex="0" role="region" aria-label={base(path)}>
      <BlobImage content={shown} alt={base(path)} onerror={() => (shown = 'Cannot be shown')} />
    </div>
  {:else}
    <Blank>{shown ?? 'Loading…'}</Blank>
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
  }

  button:hover {
    background: var(--hover);
    color: var(--text);
  }

  button[data-state='on'] {
    background: var(--selected);
    color: var(--text);
  }

  div {
    display: flex;
    height: 100%;
    padding: 16px;
    overflow: auto;
  }

  div:focus-visible {
    outline-offset: -2px;
  }

  /* An automatic margin centers it, and unlike centering does not cut off what is too large. */
  div > :global(img) {
    width: auto;
    max-width: 100%;
    height: auto;
    max-height: 100%;
    margin: auto;
    object-fit: contain;
  }

  .full > :global(img) {
    flex: none;
    max-width: none;
    max-height: none;
  }
</style>
