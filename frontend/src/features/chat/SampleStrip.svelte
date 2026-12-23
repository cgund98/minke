<script lang="ts" module>
  /** The next step on the branch, from the strip. */
  export type GitStep = 'commit' | 'push' | 'pr' | 'bring' | 'fix'
</script>

<script lang="ts">
  import Button from '../../components/ui/Button.svelte'
  import Counts from '../../components/ui/Counts.svelte'
  import Dot from '../../components/ui/Dot.svelte'
  import Icon from '../../components/ui/Icon.svelte'
  import { feedback, many } from '../../state/status'
  import type { WindowId } from '../../state/sidebar.svelte'
  import type { SampleSession } from '../../state/types'
  import Approval from './Approval.svelte'
  import Elapsed from './Elapsed.svelte'
  import StripFrame from './StripFrame.svelte'

  interface Props {
    session: SampleSession
    onstop: () => void
    onanswer: (answer: 'once' | 'session' | 'deny') => void
    /** Opens a window in the sidebar, where the next step is done. */
    onwindow: (id: WindowId) => void
    ongit: (step: GitStep) => void
    onmerge: () => void
    onarchive: () => void
    onrestore: () => void
  }

  let { session, onstop, onanswer, onwindow, ongit, onmerge, onarchive, onrestore }: Props =
    $props()

  const state = $derived(session.state)
  const place = $derived(session.environment.place)
  // One bright button at a time: each window has its own.
  const gitKind = $derived(session.sidebar.shows('branch') ? 'second' : 'primary')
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
    {:else if session.branch.busy}
      <p role="status"><Dot kind="working" />{session.branch.busy}</p>
    {:else if state.kind === 'uncommitted'}
      <button type="button" class="link" title="Show changes" onclick={() => onwindow('changes')}>
        {many(state.files, 'file')} changed
        <span><Counts {...state} /></span> uncommitted
      </button>
      {@render next('Commit', () => ongit('commit'), gitKind)}
    {:else if state.kind === 'hook'}
      <p>Commit stopped by the lint hook</p>
      {@render next('Ask Claude to fix', () => ongit('fix'), gitKind)}
    {:else if state.kind === 'moved'}
      <p>Push stopped: {state.by} pushed 1 commit to this branch</p>
      {@render next('Bring it in', () => ongit('bring'), gitKind)}
    {:else if state.kind === 'committed'}
      <p>
        {state.replaces
          ? `${many(state.commits ?? 1, 'commit')}, replacing ${state.replaces} on origin`
          : (state.commits ?? 1) > 1
            ? `${state.commits} commits, not pushed`
            : 'Committed, not pushed'}
      </p>
      {@render next(state.replaces ? 'Force push' : 'Push', () => ongit('push'), gitKind)}
    {:else if state.kind === 'pushed'}
      <p>Pushed, no pull request yet</p>
      {@render next('Create PR', () => ongit('pr'), gitKind)}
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
