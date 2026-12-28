<script lang="ts">
  import { untrack } from 'svelte'
  import type { LiveSession } from '../../state/live-session.svelte'
  import FileWindow from './FileWindow.svelte'
  import { insteadOf, textOf } from './windows'

  /** The SKILL.md of a skill, as it is on the disk. It is read again and again while this window is in front. */
  let { session, name }: { session: LiveSession; name: string } = $props()

  const live = $derived(session.skillFile(name))
  $effect.pre(() => {
    const file = live
    return untrack(() => file.follow())
  })
  const view = $derived(live.view)
</script>

<FileWindow
  sidebar={session.sidebar}
  branch={session.branch}
  path="{name}/SKILL.md"
  onproblem={(problem) => (session.problem = problem)}
  file={textOf(view)}
  instead={insteadOf(view, 'list of skills') || live.problem || 'Loading…'}
  refresh={() => live.refresh()}
/>
