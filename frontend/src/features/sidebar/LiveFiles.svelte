<script lang="ts">
  import { untrack } from 'svelte'
  import type { LiveSession } from '../../state/live-session.svelte'
  import { folderKey } from '../../state/sidebar.svelte'
  import type { TreeEntry } from '../../state/types'
  import Files from './Files.svelte'
  import { base } from './windows'

  /** The files on the disk. Only folders that are open are read. */
  let { session }: { session: LiveSession } = $props()

  const { branch, sidebar, files } = $derived(session)
  const tree = $derived(entriesOf(''))
  // The API does not say which of them are new.
  const marks = $derived(new Map(branch.all.map(({ path }) => [path, 'Changed' as const])))

  function entriesOf(folder: string): TreeEntry[] | undefined {
    return files.folders.get(folder)?.entries.map(({ name, isFolder }): TreeEntry => {
      const path = folder ? `${folder}/${name}` : name
      if (!isFolder || !sidebar.toggled.has(folderKey(path))) return { path, name, isFolder }
      const truncated = files.folders.get(path)?.truncated
      const problem = files.problems.get(path)
      return { path, name, isFolder, truncated, problem, entries: entriesOf(path) }
    })
  }

  /** Reads a folder again, and those below it that were left open. */
  function load(folder: string) {
    void files.load(folder)
    const below = folder ? `${folder}/` : ''
    for (const path of files.folders.keys())
      if (path && path.startsWith(below) && isShown(path)) void files.load(path)
  }

  /** Whether a folder and all that it is in are open. */
  const isShown = (path: string) =>
    path
      .split('/')
      .every((_, index, parts) =>
        sidebar.toggled.has(folderKey(parts.slice(0, index + 1).join('/')))
      )

  // The files have probably changed whenever the branch was read again, or would have been.
  $effect(() => {
    if (!session.hasWorktree) void session.looks
    void branch.reads
    untrack(() => load(''))
  })
</script>

<Files
  {sidebar}
  title={base(session.info.folder)}
  kind={session.hasWorktree ? 'worktree' : 'project folder'}
  tree={tree ?? []}
  truncated={files.folders.get('')?.truncated}
  {marks}
  instead={tree ? 'There are no files here.' : files.problems.get('') || 'Loading…'}
  onfolder={load}
/>
