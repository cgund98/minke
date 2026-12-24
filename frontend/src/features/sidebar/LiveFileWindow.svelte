<script lang="ts">
  import { untrack } from 'svelte'
  import type { LiveSession } from '../../state/live-session.svelte'
  import FileWindow from './FileWindow.svelte'
  import { MISSING } from './windows'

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
  const file = $derived.by(() => {
    if (view?.kind !== 'text') return undefined
    const lines = (view.text ?? '').split(/\r?\n/)
    if (lines.length > 1 && !lines.at(-1)) lines.pop() // It ends in a line break.
    return { lines, first: 1, edits: [], excerpt: false }
  })
  const instead = $derived.by(() => {
    switch (view?.kind) {
      case 'missing':
        return MISSING
      case 'binary':
        return 'This is a binary file.'
      case 'too_large':
        return 'This file is too large to show here.'
      case 'unreadable':
        return view.reason
      default:
        return live.problem || 'Loading…'
    }
  })
</script>

<FileWindow
  sidebar={session.sidebar}
  branch={session.branch}
  {path}
  {file}
  {instead}
  refresh={() => live.refresh()}
/>
