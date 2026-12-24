<script lang="ts">
  import { untrack } from 'svelte'
  import { sum } from '../../state/branch.svelte'
  import type { LiveSession } from '../../state/live-session.svelte'
  import type { SidebarSize } from '../../state/sidebar.svelte'
  import { many } from '../../state/status'
  import Blank from './Blank.svelte'
  import Branch from './Branch.svelte'
  import LiveChanges from './LiveChanges.svelte'
  import Sidebar from './Sidebar.svelte'
  import type { Offer } from './windows'

  interface Props {
    session: LiveSession
    size: SidebarSize
    onclose: () => void
  }

  let { session, size, onclose }: Props = $props()

  const branch = $derived(session.branch)

  // What a window shows on opening is never from before.
  $effect(() => {
    void session.sidebar.top.active
    void session.sidebar.bottom.active
    untrack(() => session.readBranch())
  })

  /** Without a worktree there is nothing to read. The chat says why. */
  const isGone = $derived(session.worktree.condition !== 'ready')
  const offers = $derived.by((): Offer[] => [
    { id: 'changes', about: branch.all.length ? sum(branch.all) : 'none yet' },
    { id: 'branch', about: branch.commits.length ? many(branch.commits.length, 'commit') : '' }
  ])
</script>

<Sidebar sidebar={session.sidebar} {offers} {size} {onclose}>
  {#snippet view(id)}
    {#if session.worktree.condition === 'creating'}<Blank>Creating the worktree…</Blank>
    {:else if isGone}<Blank>The worktree cannot be used. The chat says why.</Blank>
    {:else if !branch.known}<Blank>{branch.unreadable || 'Loading…'}</Blank>
    {:else if id === 'branch'}<Branch {branch} sidebar={session.sidebar} git={branch} />
    {:else}<LiveChanges {session} />{/if}
  {/snippet}
</Sidebar>
