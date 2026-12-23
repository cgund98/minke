<script lang="ts">
  import { DropdownMenu } from 'bits-ui'
  import { onMount } from 'svelte'
  import Icon from '../../components/ui/Icon.svelte'
  import IconButton from '../../components/ui/IconButton.svelte'
  import { opens } from '../../mock/git'
  import type { WindowId } from '../../state/sidebar.svelte'
  import type { SampleSession } from '../../state/types'
  import type { SampleWorkspace } from '../../mock/workspace.svelte'
  import Composer from '../composer/Composer.svelte'
  import Conversation from './Conversation.svelte'
  import ErrorEntry from './ErrorEntry.svelte'
  import MessageView from './MessageView.svelte'
  import SessionBar from './SessionBar.svelte'
  import SampleStrip, { type GitStep } from './SampleStrip.svelte'
  import Turn from './Turn.svelte'
  import Inline from '../../components/ui/Inline.svelte'

  interface Props {
    workspace: SampleWorkspace
    session: SampleSession
    /** Opens a window in the sidebar. */
    onwindow: (id: WindowId) => void
    onsidebar: () => void
    /** Archives or deletes the session, and shows another. */
    onarchive: () => void
    ondelete: () => void
  }

  let { workspace, session, onwindow, onsidebar, onarchive, ondelete }: Props = $props()

  let composer = $state<Composer>()
  let covered = $state(0)

  onMount(() => composer?.focus())

  const running = $derived(session.state.kind === 'working' || session.state.kind === 'setup')
  const losesChanges = $derived(
    session.state.kind === 'uncommitted' ||
      ('next' in session.state && session.state.next.kind === 'uncommitted')
  )

  /** What pressing a file does: shows its changes, if the session still has any. */
  function linkTo(path: string) {
    if (!session.branch.all.some((file) => file.path === path)) return undefined
    return () => {
      session.sidebar.showChange(path)
      onwindow('changes')
    }
  }

  /** Steps that need a message open Branch, ready to go on. The others happen at once. */
  function step(id: GitStep) {
    const { git } = workspace
    const row = id === 'bring' || id === 'fix' ? undefined : opens(session.branch, id)
    if (row !== undefined) {
      session.branch.open(row)
      return onwindow('branch')
    }
    if (id === 'fix') workspace.askToFix(session)
    else if (id === 'bring') void git.bringIn(session)
    else void git.ship(session, { push: true })
    composer?.focus()
  }
</script>

<SessionBar {workspace} {session} {onarchive} {ondelete}>
  {#snippet places()}
    <DropdownMenu.Group>
      <DropdownMenu.GroupHeading class="group">Open in</DropdownMenu.GroupHeading>
      <!-- These, and copying the path, need a real worktree. -->
      {#each ['VS Code', 'Zed', 'Finder'] as app (app)}
        <DropdownMenu.Item class="item">{app}</DropdownMenu.Item>
      {/each}
    </DropdownMenu.Group>
    <DropdownMenu.Separator class="separator" />
    <DropdownMenu.Item class="item">Copy worktree path</DropdownMenu.Item>
  {/snippet}
  {#snippet consequences()}
    This deletes the conversation, the worktree and the {session.sandbox === 'VM'
      ? 'VM'
      : 'container'}. The branch and its commits are kept.
    {#if running}<b>The session is still running and will be stopped.</b>{/if}
    {#if losesChanges}<b>Changes you have not committed will be lost.</b>{/if}
  {/snippet}
  <button
    type="button"
    class="sandbox"
    title="Show environment"
    onclick={() => onwindow('environment')}
  >
    <Icon name="sandbox" size={14} />{session.environment.title}
  </button>
  {#if !session.sidebar.open}
    <!-- While it is open, the button to hide it is at the end of its tabs. -->
    <IconButton icon="panel" label="Show sidebar" aria-expanded="false" onclick={onsidebar} />
  {/if}
</SessionBar>

<Conversation {covered}>
  {#each session.messages as message, index (index)}<MessageView {message} {linkTo} />{/each}
  {#if session.state.kind === 'working'}
    <Turn>
      <p class="activity"><Inline text={session.state.activity} /></p>
    </Turn>
  {/if}
  {#if session.state.kind === 'broken'}
    {const setup = $derived(session.state.problem === 'setup')}
    <ErrorEntry
      title={setup ? 'Setup failed' : `The ${session.environment.place} stopped`}
      text={setup
        ? 'Installing the dependencies did not work.'
        : 'It ran out of memory. Your files are safe.'}
      label={setup ? 'Try again' : `Restart ${session.environment.place}`}
      onsolve={() => {
        workspace.startSandbox(session)
        composer?.focus()
      }}
    />
  {/if}
  {#snippet footer()}
    <Composer
      bind:covered
      draft={session.draft}
      models={workspace.models}
      tokens={session.tokens}
      onsend={() => workspace.send(session)}
      bind:this={composer}
    >
      {#snippet strip()}
        <SampleStrip
          {session}
          onstop={() => {
            workspace.stop(session)
            composer?.focus()
          }}
          onanswer={(answer) => {
            workspace.answer(session, answer)
            composer?.focus()
          }}
          {onwindow}
          ongit={step}
          onmerge={() => void workspace.git.merge(session)}
          {onarchive}
          onrestore={() => workspace.restore(session)}
        />
      {/snippet}
    </Composer>
  {/snippet}
</Conversation>

<style>
  .activity {
    margin: 0;
    color: var(--muted);
    font-size: 13px;
  }

  .sandbox {
    display: flex;
    flex: none;
    align-items: center;
    gap: 6px;
    margin-left: auto;
    color: var(--muted);
    font-size: 12.5px;
  }

  .sandbox:hover {
    color: var(--text);
  }

  b {
    display: block;
    margin-top: 8px;
  }
</style>
