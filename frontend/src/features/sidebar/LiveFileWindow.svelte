<script lang="ts">
  import { untrack } from 'svelte'
  import { installedApps } from '../../state/installed-apps.svelte'
  import type { LiveSession } from '../../state/live-session.svelte'
  import OpenInItems from '../open-in/OpenInItems.svelte'
  import FileWindow from './FileWindow.svelte'
  import PictureWindow from './PictureWindow.svelte'
  import { insteadOf, textOf } from './windows'

  /** A file as it is on the disk. It is read again and again while this window is in front. */
  let { session, path }: { session: LiveSession; path: string } = $props()

  const live = $derived(session.file(path))
  // A window behind another one is not on the page, so this ends when it is covered.
  // Before the effects of FileWindow, which may ask to read again. Untracked, or every new version
  // would start this over, without the wait.
  $effect.pre(() => {
    const file = live
    return untrack(() => file.follow())
  })

  const view = $derived(live.view)
  const inFinder = $derived(
    view && view.kind !== 'missing' && view.kind !== 'unreadable'
      ? `${session.info.folder}/${path}`
      : undefined
  )
  /** The menu has Finder already. */
  const editors = $derived(installedApps.shown.filter((app) => app !== 'finder'))
</script>

{#snippet actions()}
  {#if inFinder}
    <OpenInItems apps={editors} onopen={(app) => void session.openIn(app, path)} />
  {/if}
{/snippet}

{#if view?.kind === 'image' && inFinder}
  <PictureWindow
    {session}
    id="file:{path}"
    {path}
    {inFinder}
    {actions}
    version={view.version}
    load={() => session.worktreePicture(path)}
  />
{:else}
  <FileWindow
    sidebar={session.sidebar}
    branch={session.branch}
    {path}
    {inFinder}
    {actions}
    onproblem={(problem) => (session.problem = problem)}
    file={textOf(view)}
    instead={insteadOf(view, session.hasWorktree ? 'worktree' : 'project folder') ||
      live.problem ||
      'Loading…'}
    refresh={() => live.refresh()}
  />
{/if}
