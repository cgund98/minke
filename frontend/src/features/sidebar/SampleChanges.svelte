<script lang="ts">
  import { fold } from '../../state/branch.svelte'
  import type { SampleSession } from '../../state/types'
  import Changes from './Changes.svelte'

  /** Changes of the sample data, which has only an excerpt of each. */
  let { session }: { session: SampleSession } = $props()

  const branch = $derived(session.branch)
  const files = $derived.by(() => {
    const { scope } = session.sidebar
    const commit = branch.commitOf(scope)
    if (commit) return fold(commit.files)
    if (scope === 'uncommitted') return fold(branch.files)
    return scope === 'push' && branch.remote ? branch.sinceLastPush : branch.all
  })
  const shown = $derived(
    files.map((file) => {
      const rest = file.added + file.removed - file.lines.filter((line) => line[0] !== ' ').length
      const more = file.lines.length ? 'more changed' : 'changed'
      return {
        ...file,
        hunks: file.lines.length
          ? [{ before: file.from, after: file.from, lines: file.lines }]
          : [],
        note: rest > 0 ? `${rest} ${more} lines, not in the sample data` : undefined
      }
    })
  )
</script>

<Changes sidebar={session.sidebar} {branch} files={shown} />
