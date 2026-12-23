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
  import type { Session } from '../../state/types'
  import Elapsed from './Elapsed.svelte'

  interface Props {
    session: Session
    onstop: () => void
    onanswer: (answer: 'once' | 'session' | 'deny') => void
    /** Opens a window in the sidebar, where the next step is done. */
    onwindow: (id: WindowId) => void
    ongit: (step: GitStep) => void
    onmerge: () => void
    /** Brings the sandbox back. */
    onstart: () => void
    onarchive: () => void
    onrestore: () => void
  }

  let {
    session,
    onstop,
    onanswer,
    onwindow,
    ongit,
    onmerge,
    onstart,
    onarchive,
    onrestore
  }: Props = $props()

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
  <div class="strip row">
    <p>Archived</p>
    {@render next('Restore', onrestore, 'second')}
  </div>
{:else if state.kind === 'approval'}
  <div class="strip ask" role="group" aria-labelledby="ask">
    <h2 id="ask">Claude asks to run a command</h2>
    <code class="command">{state.command}</code>
    <div class="row">
      <p>In the {place}, with network access to <code>{state.access}</code></p>
      <div class="actions">
        <Button size="large" kind="plain" onclick={() => onanswer('deny')}>Deny</Button>
        <Button size="large" kind="second" onclick={() => onanswer('session')}>
          Allow for this session
        </Button>
        <Button size="large" onclick={() => onanswer('once')}>Allow once</Button>
      </div>
    </div>
  </div>
{:else}
  <div class="strip row">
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
    {:else if state.kind === 'broken'}
      <p>
        {state.problem === 'setup'
          ? 'Setup failed while installing dependencies'
          : `The ${place} ran out of memory and stopped`}
      </p>
      {@render next(
        state.problem === 'setup' ? 'Try again' : 'Start again',
        onstart,
        session.sidebar.shows('environment') ? 'second' : 'primary'
      )}
    {:else if state.kind === 'merged'}
      <p>PR #{state.pr} merged</p>
      {@render next('Archive', onarchive, 'second')}
    {:else}
      <p>{state.kind === 'stopped' ? 'Stopped' : 'No changes'}</p>
    {/if}
  </div>
{/if}

<style>
  .strip {
    margin: 0 8px -14px;
    padding: 6px 8px 20px 12px;
    border: 1px solid var(--line);
    border-radius: 13px 13px 0 0;
    background: var(--strip);
    font-size: 13px;
    line-height: 20px;
  }

  .row {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: space-between;
    gap: 10px 20px;
  }

  p,
  .link {
    display: flex;
    align-items: center;
    gap: 9px;
    margin: 0;
    color: var(--soft);
    font-variant-numeric: tabular-nums;
  }

  .link:hover {
    color: var(--text);
    text-decoration: underline;
    text-underline-offset: 3px;
  }

  .ask {
    padding: 12px 10px 24px 12px;
    border-color: var(--needs-line);
    background: var(--needs-bg);
  }

  .ask p {
    display: block;
    color: var(--needs-soft);
  }

  h2 {
    margin: 0;
    color: var(--needs-text);
    font-size: 14.5px;
    font-weight: 550;
    line-height: 22px;
  }

  .command {
    display: block;
    margin: 8px 0 6px;
    font: 13.5px/22px var(--mono);
    overflow-wrap: anywhere;
  }

  .actions {
    display: flex;
    gap: 6px;
    margin-left: auto;
  }
</style>
