<script lang="ts">
  import { untrack } from 'svelte'
  import { sum } from '../../state/branch.svelte'
  import type { LiveSession } from '../../state/live-session.svelte'
  import type { LiveWorkspace } from '../../state/live-workspace.svelte'
  import {
    attachmentOf,
    isAttachment,
    isSkill,
    skillOf,
    isFile,
    isTerminal,
    pathOf,
    type SidebarSize
  } from '../../state/sidebar.svelte'
  import { isolationName } from '../../state/runtimes'
  import { many } from '../../state/status'
  import ActivityWindow from './ActivityWindow.svelte'
  import Blank from './Blank.svelte'
  import Branch from './Branch.svelte'
  import CodeReview from './CodeReview.svelte'
  import { openInBrowser } from '../../infra/shell'
  import LiveAttachmentWindow from './LiveAttachmentWindow.svelte'
  import LiveSkillWindow from './LiveSkillWindow.svelte'
  import LiveChanges from './LiveChanges.svelte'
  import LiveEnvironment from './LiveEnvironment.svelte'
  import LiveFiles from './LiveFiles.svelte'
  import LiveFileWindow from './LiveFileWindow.svelte'
  import LiveTerminal from './LiveTerminal.svelte'
  import Sidebar from './Sidebar.svelte'
  import type { Offer } from './windows'

  interface Props {
    workspace: LiveWorkspace
    session: LiveSession
    size: SidebarSize
    onclose: () => void
  }

  let { workspace, session, size, onclose }: Props = $props()

  const branch = $derived(session.branch)

  // What a window shows on opening is never from before.
  $effect(() => {
    void session.sidebar.top.active
    void session.sidebar.bottom.active
    untrack(() => session.readBranch(session.sidebar.shows('review')))
  })

  /** Without a worktree there is nothing to read. The chat says why. */
  const isGone = $derived(session.worktree.condition !== 'ready')
  const calls = $derived(session.activity.all.length)
  /** What only a session with a worktree has: its own branch. */
  const OF_BRANCH: Offer['id'][] = ['changes', 'branch', 'review']
  const all = $derived.by((): Offer[] => [
    { id: 'changes', about: branch.all.length ? sum(branch.all) : 'none yet' },
    { id: 'files', about: '' },
    { id: 'branch', about: branch.commits.length ? many(branch.commits.length, 'commit') : '' },
    { id: 'review', about: branch.review?.reference ?? '' },
    {
      id: 'activity',
      about: calls
        ? `${calls}${session.hasOlder ? '+' : ''} ${calls === 1 ? 'call' : 'calls'}`
        : 'none yet'
    },
    {
      id: 'terminal',
      about: session.info.isolated
        ? `in the ${isolationName(session.info.runtime)}`
        : 'on this computer'
    },
    { id: 'environment', about: session.environment.short }
  ])
  const offers = $derived(
    session.hasWorktree ? all : all.filter(({ id }) => !OF_BRANCH.includes(id))
  )
</script>

<Sidebar sidebar={session.sidebar} {offers} {size} {onclose}>
  {#snippet view(id)}
    {#if id === 'environment'}<LiveEnvironment {workspace} {session} />
    {:else if id === 'activity'}
      <!-- The conversation outlives the worktree. -->
      <ActivityWindow
        activity={session.activity}
        {size}
        folder={session.info.folder}
        onfile={(place) => session.sidebar.showFile(place)}
      />
    {:else if isSkill(id)}<LiveSkillWindow {session} name={skillOf(id)} />
    {:else if isAttachment(id)}<LiveAttachmentWindow {session} {...attachmentOf(id)} />
    {:else if session.worktree.condition === 'creating'}<Blank>Creating the worktree…</Blank>
    {:else if isGone}<Blank>
        The {session.hasWorktree ? 'worktree' : 'project folder'} cannot be used. The chat says why.
      </Blank>
    {:else if isTerminal(id)}<LiveTerminal {session} {id} />
    {:else if isFile(id)}<LiveFileWindow {session} path={pathOf(id)} />
    {:else if id === 'files'}<LiveFiles {session} />
    {:else if !session.hasWorktree}<Blank>This session has no branch of its own.</Blank>
    {:else if !branch.known}<Blank>{branch.unreadable || 'Loading…'}</Blank>
    {:else if id === 'branch'}<Branch {branch} sidebar={session.sidebar} git={branch} />
    {:else if id === 'review'}
      <CodeReview
        {branch}
        sidebar={session.sidebar}
        locked={branch.locked || branch.codeReview.sending}
        hint={branch.reviewHint}
        problem={branch.codeReview.problem}
        onretry={branch.codeReview.canRetarget
          ? () => void branch.codeReview.retarget()
          : undefined}
        onsend={(ids) => void branch.codeReview.send(ids)}
        onhost={() => void openInBrowser(branch.codeReview.url)}
      />
    {:else}<LiveChanges {session} />{/if}
  {/snippet}
</Sidebar>
