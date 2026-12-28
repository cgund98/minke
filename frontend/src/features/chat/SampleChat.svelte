<script lang="ts">
  import { DropdownMenu } from 'bits-ui'
  import { onMount } from 'svelte'
  import IconButton from '../../components/ui/IconButton.svelte'
  import type { Call } from '../../state/calls'
  import type { WindowId } from '../../state/sidebar.svelte'
  import type { SampleSession } from '../../state/types'
  import type { SampleWorkspace } from '../../mock/workspace.svelte'
  import { contextUsage } from '../../mock/rules'
  import { SAMPLE_APPS } from '../../mock/sandbox'
  import OpenInItems from '../open-in/OpenInItems.svelte'
  import Composer from '../composer/Composer.svelte'
  import DropTarget from '../composer/DropTarget.svelte'
  import Conversation from './Conversation.svelte'
  import ErrorEntry from './ErrorEntry.svelte'
  import MessageView from './MessageView.svelte'
  import SandboxButton from './SandboxButton.svelte'
  import SessionBar from './SessionBar.svelte'
  import SampleStrip from './SampleStrip.svelte'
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
    ondelete: (signal: AbortSignal) => Promise<void> | void
  }

  let { workspace, session, onwindow, onsidebar, onarchive, ondelete }: Props = $props()

  let composer = $state<Composer>()
  let covered = $state(0)
  let conversation = $state<Conversation>()
  const activity = $derived(workspace.activityOf(session))

  onMount(() => composer?.focus())

  const running = $derived(session.state.kind === 'working' || session.state.kind === 'setup')
  const losesChanges = $derived(
    session.state.kind === 'uncommitted' ||
      ('next' in session.state && session.state.next.kind === 'uncommitted')
  )

  /** What Claude does shows as a call that runs. */
  const showsWork = $derived.by(() => {
    const last = session.messages.at(-1)
    const part = last?.kind === 'agent' ? last.parts.at(-1) : undefined
    return part?.kind === 'calls' && part.calls.some(({ state }) => state === 'running')
  })

  function oncall({ key }: Call, line: HTMLElement) {
    void conversation?.keepInPlace(line, () => activity.show(key))
  }

  /** What pressing a file does: shows its changes, if the session still has any. */
  function linkTo(path: string) {
    if (!session.branch.all.some((file) => file.path === path)) return undefined
    return () => {
      session.sidebar.showChange(path)
      onwindow('changes')
    }
  }
</script>

<SessionBar {workspace} {session} {onarchive} {ondelete}>
  {#snippet places()}
    <!-- These, and copying the path, need a real worktree. -->
    <OpenInItems apps={SAMPLE_APPS} onopen={() => {}} />
    <DropdownMenu.Item class="item">Copy worktree path</DropdownMenu.Item>
  {/snippet}
  {#snippet consequences()}
    This deletes the conversation, the worktree and the {session.sandbox === 'VM'
      ? 'VM'
      : 'container'}. The branch and its commits are kept.
    {#if running}<b>The session is still running and will be stopped.</b>{/if}
    {#if losesChanges}<b>Changes you have not committed will be lost.</b>{/if}
  {/snippet}
  <SandboxButton onclick={() => onwindow('environment')}>{session.environment.title}</SandboxButton>
  {#if !session.sidebar.open}
    <!-- While it is open, the button to hide it is at the end of its tabs. -->
    <IconButton icon="panel" label="Show sidebar" aria-expanded="false" onclick={onsidebar} />
  {/if}
</SessionBar>

<Conversation {covered} bind:this={conversation}>
  {#each session.messages as message, index (index)}
    <MessageView
      {message}
      {activity}
      {oncall}
      {linkTo}
      isLast={index === session.messages.length - 1}
    />
  {/each}
  {#if session.state.kind === 'working' && !showsWork}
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
      usage={contextUsage(session.tokens)}
      skills={workspace.skillsOf()}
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
          git={workspace.gitOf(session)}
          ondone={() => composer?.focus()}
          onhost={() => void workspace.git.mergeOnHost(session)}
          {onarchive}
          onrestore={() => workspace.restore(session)}
        />
      {/snippet}
    </Composer>
  {/snippet}
</Conversation>

<DropTarget
  ondrop={(files, folders) => {
    session.draft.attach(files, folders)
    composer?.focus()
  }}
/>

<style>
  .activity {
    margin: 0;
    color: var(--muted);
    font-size: 13px;
  }

  b {
    display: block;
    margin-top: 8px;
  }
</style>
