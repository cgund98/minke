<script lang="ts">
  import { sum } from '../../state/branch.svelte'
  import { isFile, isTerminal, pathOf, type SidebarSize } from '../../state/sidebar.svelte'
  import { feedback, many } from '../../state/status'
  import type { SampleSession } from '../../state/types'
  import type { SampleWorkspace } from '../../mock/workspace.svelte'
  import ActivityWindow from './ActivityWindow.svelte'
  import Branch from './Branch.svelte'
  import SampleEnvironment from './SampleEnvironment.svelte'
  import CodeReview from './CodeReview.svelte'
  import SampleChanges from './SampleChanges.svelte'
  import SampleFiles from './SampleFiles.svelte'
  import SampleFileWindow from './SampleFileWindow.svelte'
  import SampleTerminal from './SampleTerminal.svelte'
  import Sidebar from './Sidebar.svelte'
  import type { Offer } from './windows'

  interface Props {
    workspace: SampleWorkspace
    session: SampleSession
    size: SidebarSize
    onclose: () => void
  }

  let { workspace, session, size, onclose }: Props = $props()

  const activity = $derived(workspace.activityOf(session))
  const offers = $derived.by((): Offer[] => {
    const { branch, environment } = session
    const { review, rest, all, commits } = branch
    const running = {
      setup: 'setting up',
      running: 'running',
      starting: environment.doing.toLowerCase(),
      stopped: 'stopped',
      failed: 'setup failed',
      crashed: 'out of memory',
      offline: 'unavailable'
    }[environment.condition]
    const news = (rest.kind === 'review' && feedback(rest)) || review?.state
    return [
      { id: 'changes', about: all.length ? sum(all) : 'none yet' },
      { id: 'files', about: '' },
      { id: 'branch', about: commits.length ? many(commits.length, 'commit') : '' },
      {
        id: 'activity',
        about: activity.all.length ? many(activity.all.length, 'call') : 'none yet'
      },
      { id: 'terminal', about: `in the ${environment.place}` },
      { id: 'review', about: news ?? 'none yet' },
      { id: 'environment', about: running }
    ]
  })
</script>

<Sidebar sidebar={session.sidebar} {offers} {size} {onclose}>
  {#snippet view(id)}
    {#if isFile(id)}<SampleFileWindow {session} path={pathOf(id)} />
    {:else if id === 'changes'}<SampleChanges {session} />
    {:else if id === 'files'}<SampleFiles {session} />
    {:else if id === 'branch'}
      <Branch branch={session.branch} sidebar={session.sidebar} git={workspace.gitOf(session)} />
    {:else if id === 'activity'}
      <ActivityWindow {activity} {size} onfile={(place) => session.sidebar.showFile(place)} />
    {:else if isTerminal(id)}<SampleTerminal {session} {id} />
    {:else if id === 'review'}
      <CodeReview
        branch={session.branch}
        sidebar={session.sidebar}
        locked={workspace.git.locked(session)}
        onsend={(ids) => workspace.sendFeedback(session, ids)}
        onhost={() => void workspace.git.mergeOnHost(session)}
      />
    {:else}<SampleEnvironment {workspace} {session} />{/if}
  {/snippet}
</Sidebar>
