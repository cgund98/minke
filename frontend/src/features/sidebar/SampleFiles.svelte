<script lang="ts">
  import { treeOf } from '../../mock/files'
  import type { SampleSession } from '../../state/types'
  import Files from './Files.svelte'

  /** The files of the sample data, all of them at once. */
  let { session }: { session: SampleSession } = $props()

  const marks = $derived(
    new Map(
      session.branch.all.map(({ path, removed }) => [
        path,
        removed > 0 ? ('Changed' as const) : ('Added' as const)
      ])
    )
  )
</script>

<Files
  sidebar={session.sidebar}
  title={session.worktree}
  tree={treeOf(session)}
  {marks}
  instead="This session's files are not in the sample data. HAR-142 has some."
/>
