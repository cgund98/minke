<script lang="ts">
  import Button from '../../components/ui/Button.svelte'
  import Counts from '../../components/ui/Counts.svelte'
  import Dot from '../../components/ui/Dot.svelte'
  import Inline from '../../components/ui/Inline.svelte'
  import type { Branch, Row } from '../../state/branch.svelte'
  import { opens, theirsOf, type BranchGit } from '../../state/branch-steps'
  import type { Sidebar, WindowId } from '../../state/sidebar.svelte'
  import { many } from '../../state/status'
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
  }

  let { branch, git, sidebar, onwindow, ondone }: Props = $props()

  const rest = $derived(branch.rest)
  const problem = $derived(branch.problem)
  // One bright button at a time: Branch has its own.
  const kind = $derived(sidebar.shows('branch') ? 'second' : 'primary')

  function open(row?: Row) {
    if (row !== undefined) branch.open(row)
    onwindow('branch')
  }

  /** Steps that need a message open Branch, ready to go on. The others happen at once. */
  function go(step: 'commit' | 'push' | 'pr') {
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
{:else if branch.blocked}
  <StripFrame><p>{branch.blocked}</p></StripFrame>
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
    {@render next('View branch', () => open())}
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
{:else if rest.kind === 'pushed' && branch.hasPullRequests}
  <StripFrame>
    <p>Pushed, no pull request yet</p>
    {@render next('Create PR', () => go('pr'))}
  </StripFrame>
{/if}
