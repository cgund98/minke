<script lang="ts">
  import type { Schemas } from '../../api/events'
  import type { LiveSession } from '../../state/live-session.svelte'
  import Changes from './Changes.svelte'

  /** What has really changed. The API reads it again whenever the branch was read again. */
  let { session }: { session: LiveSession } = $props()

  const { branch, sidebar } = $derived(session)
  const scope = $derived.by(() => {
    if (sidebar.scope === 'uncommitted' || branch.commitOf(sidebar.scope)) return sidebar.scope
    if (sidebar.scope === 'conflict' && branch.paused) return 'conflict'
    return sidebar.scope === 'push' && branch.remote ? 'push' : 'all'
  })
  let diff = $state.raw<{ scope: string; files: Schemas['DiffFile'][] }>()
  let problem = $state('')

  $effect(() => {
    void branch.reads
    const wanted = scope
    let isOld = false
    void branch.diff(wanted).then((answer) => {
      if (isOld) return
      problem = answer.problem ?? ''
      if (answer.data) diff = { scope: wanted, files: answer.data.files }
    })
    return () => (isOld = true)
  })

  const files = $derived(
    (diff?.scope === scope ? diff.files : []).map(({ path, added, removed, hunks, ...file }) => ({
      path,
      added,
      removed,
      hunks,
      note: file.binary
        ? 'A binary file'
        : file.tooLarge
          ? 'Too much has changed to show it here.'
          : hunks.length
            ? undefined
            : 'No lines have changed.'
    }))
  )
  const instead = $derived(problem || (diff?.scope === scope ? undefined : 'Loading…'))
</script>

<Changes {sidebar} {branch} {files} {instead} />
