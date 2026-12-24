<script lang="ts">
  import Button from '../../components/ui/Button.svelte'
  import Dot from '../../components/ui/Dot.svelte'
  import Icon from '../../components/ui/Icon.svelte'
  import type { BranchGit } from '../../state/branch-steps'
  import { feedback } from '../../state/status'
  import type { WindowId } from '../../state/sidebar.svelte'
  import type { SampleSession } from '../../state/types'
  import Approval from './Approval.svelte'
  import BranchStrip from './BranchStrip.svelte'
  import Elapsed from './Elapsed.svelte'
  import StripFrame from './StripFrame.svelte'

  interface Props {
    session: SampleSession
    onstop: () => void
    onanswer: (answer: 'once' | 'session' | 'deny') => void
    /** Opens a window in the sidebar, where the next step is done. */
    onwindow: (id: WindowId) => void
    git: BranchGit
    /** A step on the branch has begun. */
    ondone: () => void
    onmerge: () => void
    onarchive: () => void
    onrestore: () => void
  }

  let { session, git, onstop, onanswer, onwindow, ondone, onmerge, onarchive, onrestore }: Props =
    $props()

  /** What the branch itself says and does. */
  const BRANCH = ['uncommitted', 'hook', 'moved', 'committed', 'pushed']

  const state = $derived(session.state)
  const place = $derived(session.environment.place)
</script>

{#snippet next(label: string, run: () => void, kind: 'primary' | 'second' = 'primary')}
  <Button size="small" {kind} onclick={run}>{label}</Button>
{/snippet}

<!-- What state the session is in, with one next step. Tucked behind the message box. -->
{#if session.archived}
  <StripFrame>
    <p>Archived</p>
    {@render next('Restore', onrestore, 'second')}
  </StripFrame>
{:else if state.kind === 'approval'}
  <Approval title="Claude asks to run a command" command={state.command} {onanswer}>
    In the {place}, with network access to <code>{state.access}</code>
  </Approval>
{:else if session.branch.busy || BRANCH.includes(state.kind)}
  <BranchStrip branch={session.branch} {git} sidebar={session.sidebar} {onwindow} {ondone} />
{:else}
  <StripFrame>
    {#if state.kind === 'setup' || state.kind === 'working'}
      <p>
        <Dot kind="working" />
        <span>
          {state.kind === 'setup' ? 'Setting up a' : 'Working in a'}
          {place}, <Elapsed since={state.since} />
        </span>
      </p>
      <Button size="small" kind="second" onclick={onstop}>
        <Icon name="stop" size={12} />Stop
      </Button>
    {:else if state.kind === 'review'}
      {const news = $derived(feedback(state))}
      <p>
        {news ? `${news} on PR #${state.pr}` : `PR #${state.pr} open, waiting for review`}
      </p>
      {#if news}
        {@render next(
          'View feedback',
          () => onwindow('pr'),
          session.sidebar.shows('pr') ? 'second' : 'primary'
        )}
      {/if}
    {:else if state.kind === 'approved'}
      <p>PR #{state.pr} approved, checks passed</p>
      {@render next('Merge', onmerge)}
    {:else if state.kind === 'merged'}
      <p>PR #{state.pr} merged</p>
      {@render next('Archive', onarchive, 'second')}
    {:else}
      <!-- What broke is in the chat. -->
      <p>{['stopped', 'broken'].includes(state.kind) ? 'Stopped' : 'No changes'}</p>
    {/if}
  </StripFrame>
{/if}
