<script lang="ts">
  import Button from '../../components/ui/Button.svelte'
  import Counts from '../../components/ui/Counts.svelte'
  import Dot from '../../components/ui/Dot.svelte'
  import Inline from '../../components/ui/Inline.svelte'
  import type { Branch, Row } from '../../state/branch.svelte'
  import {
    opens,
    pausedLabels,
    pausedName,
    theirsOf,
    type BranchGit
  } from '../../state/branch-steps'
  import type { Sidebar, WindowId } from '../../state/sidebar.svelte'
  import { feedback, many, waitsFor } from '../../state/status'
  import StripFrame from './StripFrame.svelte'

  interface Props {
    branch: Branch
    /** Does the steps. */
    git: BranchGit
    sidebar: Sidebar
    /** Opens a window in the sidebar, ready for the keyboard. */
    onwindow: (id: WindowId) => void
    /** A step has begun here, and its button may be gone. */
    ondone: () => void
    /** Shows the code review in the browser. */
    onhost: () => void
    onarchive: () => void
  }

  let { branch, git, sidebar, onwindow, ondone, onhost, onarchive }: Props = $props()

  const rest = $derived(branch.rest)
  const problem = $derived(branch.problem)
  // One bright button at a time: Branch has its own.
  const kind = $derived(sidebar.shows('branch') ? 'second' : 'primary')

  function open(row?: Row) {
    if (row !== undefined) branch.open(row)
    onwindow('branch')
  }

  /** Steps that need a message open Branch, ready to go on. The others happen at once. */
  function go(step: 'commit' | 'push' | 'review') {
    const row = opens(branch, step)
    if (row !== undefined) return open(row)
    act(() => git.ship({ push: true }))
  }

  function act(step: () => unknown) {
    void step()
    ondone()
  }

  function showChanges() {
    sidebar.scope = 'uncommitted'
    onwindow('changes')
  }
</script>

{#snippet next(label: string, run: () => void)}
  <Button size="small" {kind} disabled={git.locked} onclick={run}>{label}</Button>
{/snippet}

<!-- What there is to do on the branch, while Claude rests. Nothing to do is no strip. -->
{#if branch.busy}
  <StripFrame>
    <p role="status"><Dot kind="working" />{branch.busy}</p>
  </StripFrame>
{:else if branch.paused}
  {const { paused } = $derived(branch)}
  {const name = $derived(pausedName(paused!))}
  <StripFrame>
    {#if paused!.files.length}
      <p>{name} paused by a conflict in {many(paused!.files.length, 'file')}</p>
      {@render next('Ask Claude to resolve', () => act(() => git.askToResolve?.()))}
    {:else}
      <p>Conflict resolved, {name.toLowerCase()} paused</p>
      {@render next(pausedLabels(paused!).goOn, () => act(() => git.continueRebase?.()))}
    {/if}
  </StripFrame>
{:else if branch.blocked}
  <StripFrame>
    <p><Inline text={branch.blocked} /></p>
    {#if branch.pauseLost}
      <Button size="small" {kind} onclick={() => open()}>View branch</Button>
    {/if}
  </StripFrame>
{:else if problem?.kind === 'hook'}
  <StripFrame>
    <p>{problem.push ? 'Push' : 'Commit'} stopped by a hook</p>
    {@render next('Ask Claude to fix', () => act(() => git.askToFix()))}
  </StripFrame>
{:else if problem?.kind === 'moved'}
  {const theirs = $derived(theirsOf(problem.commits))}
  <StripFrame>
    <p>Push stopped: {theirs.by} pushed {theirs.count} to this branch</p>
    {#if problem.conflict || branch.files.length}
      <!-- Branch says what has to be done first. -->
      {@render next('View branch', () => open())}
    {:else}
      {@render next(`Bring ${theirs.them} in`, () => act(() => git.bringIn()))}
    {/if}
  </StripFrame>
{:else if problem}
  <StripFrame>
    <p><Inline text={problem.message} /></p>
    {#if problem.files?.length}
      {@render next('Ask Claude to resolve', () => act(() => git.askToResolve?.()))}
    {:else}{@render next('View branch', () => open())}{/if}
  </StripFrame>
{:else if rest.kind === 'uncommitted'}
  <StripFrame>
    <button type="button" class="link" title="Show changes" onclick={showChanges}>
      {many(rest.files, 'file')} changed
      <span><Counts {...rest} /></span> uncommitted
    </button>
    {@render next('Commit', () => go('commit'))}
  </StripFrame>
{:else if rest.kind === 'committed' && branch.hasOrigin}
  {const commits = $derived(rest.commits ?? 1)}
  <StripFrame>
    <p>
      {rest.replaces
        ? `${many(commits, 'commit')}, replacing ${rest.replaces} on origin`
        : commits > 1
          ? `${commits} commits, not pushed`
          : 'Committed, not pushed'}
    </p>
    {@render next(rest.replaces ? 'Force push' : 'Push', () => go('push'))}
  </StripFrame>
{:else if rest.kind === 'pushed' && (branch.hasCodeReviews || branch.review)}
  <StripFrame>
    <p>
      {branch.review ? `Review ${branch.review.reference} closed` : 'Pushed, no code review yet'}
    </p>
    {#if branch.hasCodeReviews}{@render next('Create review', () => go('review'))}{/if}
  </StripFrame>
{:else if rest.kind === 'review'}
  {const news = $derived(feedback(rest))}
  {const waits = $derived(branch.review && waitsFor(branch.review))}
  <StripFrame>
    <p>
      {news
        ? `${news} on review ${rest.reference}`
        : [`Review ${rest.reference} open`, waits].filter(Boolean).join(', ')}
    </p>
    {#if news}
      <Button
        size="small"
        kind={sidebar.shows('review') ? 'second' : 'primary'}
        onclick={() => onwindow('review')}
      >
        View feedback
      </Button>
    {/if}
  </StripFrame>
{:else if rest.kind === 'ready'}
  <StripFrame>
    <p>
      Review {rest.reference}
      {rest.approved ? 'approved' : 'open'}{branch.review?.checks.passed ? ', checks passed' : ''}
    </p>
    <Button size="small" onclick={() => act(onhost)}>Open on {rest.host}</Button>
  </StripFrame>
{:else if rest.kind === 'merged'}
  <StripFrame>
    <p>Review {rest.reference} merged</p>
    <Button size="small" kind="second" onclick={onarchive}>Archive</Button>
  </StripFrame>
{/if}
