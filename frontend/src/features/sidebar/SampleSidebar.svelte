<script lang="ts">
  import { sum } from '../../state/branch.svelte'
  import { isFile, pathOf, type SidebarSize } from '../../state/sidebar.svelte'
  import { feedback, many } from '../../state/status'
  import type { SampleSession } from '../../state/types'
  import type { SampleWorkspace } from '../../mock/workspace.svelte'
  import Branch from './Branch.svelte'
  import SampleEnvironment from './SampleEnvironment.svelte'
  import PullRequest from './PullRequest.svelte'
  import SampleChanges from './SampleChanges.svelte'
  import SampleFiles from './SampleFiles.svelte'
  import SampleFileWindow from './SampleFileWindow.svelte'
  import Sidebar from './Sidebar.svelte'
  import Terminal from './Terminal.svelte'
  import type { Offer } from './windows'

  interface Props {
    workspace: SampleWorkspace
    session: SampleSession
    size: SidebarSize
    onclose: () => void
  }

  let { workspace, session, size, onclose }: Props = $props()

  const offers = $derived.by((): Offer[] => {
    const { branch, environment } = session
    const { pr, rest, all, commits } = branch
    const running = {
      setup: 'setting up',
      running: 'running',
      starting: environment.doing.toLowerCase(),
      stopped: 'stopped',
      failed: 'setup failed',
      crashed: 'out of memory',
      offline: 'unavailable'
    }[environment.condition]
    const review = (rest.kind === 'review' && feedback(rest)) || pr?.state
    return [
      { id: 'changes', about: all.length ? sum(all) : 'none yet' },
      { id: 'files', about: '' },
      { id: 'branch', about: commits.length ? many(commits.length, 'commit') : '' },
      { id: 'terminal', about: `in the ${environment.place}` },
      { id: 'pr', about: review ?? 'none yet' },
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
    {:else if id === 'terminal'}<Terminal {session} />
    {:else if id === 'pr'}<PullRequest {workspace} {session} />
    {:else}<SampleEnvironment {workspace} {session} />{/if}
  {/snippet}
</Sidebar>
