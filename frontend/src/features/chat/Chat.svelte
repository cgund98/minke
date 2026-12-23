<script lang="ts">
  import { DropdownMenu } from 'bits-ui'
  import { onMount } from 'svelte'
  import type { LiveSession } from '../../state/live-session.svelte'
  import type { LiveWorkspace } from '../../state/live-workspace.svelte'
  import { issueWords, stoppedBy } from '../../state/session-error'
  import Composer from '../composer/Composer.svelte'
  import Conversation from './Conversation.svelte'
  import ErrorEntry from './ErrorEntry.svelte'
  import MessageView from './MessageView.svelte'
  import SessionBar from './SessionBar.svelte'
  import Strip from './Strip.svelte'

  interface Props {
    workspace: LiveWorkspace
    session: LiveSession
    /** Archives or deletes the session, and shows another. */
    onarchive: () => void
    ondelete: () => void
  }

  let { workspace, session, onarchive, ondelete }: Props = $props()

  let composer = $state<Composer>()
  let covered = $state(0)
  let conversation = $state<Conversation>()

  const running = $derived(workspace.status(session).mark === 'working')

  /** What keeps this session and others from going on. A popup shows it, unless it was closed. */
  const issue = $derived(workspace.isStopped(session) ? workspace.issue : undefined)

  function solve(action: () => Promise<unknown>) {
    void action()
    conversation?.toEnd()
    composer?.focus()
  }

  onMount(() => {
    composer?.focus()
    return workspace.show(session)
  })
</script>

<SessionBar {workspace} {session} {onarchive} {ondelete}>
  {#snippet places()}
    <DropdownMenu.Item
      class="item"
      onSelect={() => void navigator.clipboard.writeText(session.info.folder)}
    >
      Copy folder path
    </DropdownMenu.Item>
  {/snippet}
  {#snippet consequences()}
    The session disappears from Minke. The repository, everything Claude changed in it, and Claude
    Code's own record of the conversation stay.
    {#if running}<b>Claude is still working and will be stopped.</b>{/if}
  {/snippet}
</SessionBar>

{#snippet error()}
  {#if issue && workspace.popup}
    <p class="stopped">{stoppedBy(issue)}</p>
  {:else if issue}
    <ErrorEntry
      {...issueWords(issue, 0)}
      output={issue.problem.message}
      label="Try again"
      onsolve={() => solve(() => workspace.retryIssue())}
    />
  {:else if session.error}
    {const { button, ...words } = $derived(session.error)}
    <ErrorEntry
      {...words}
      label={button?.label}
      onsolve={() =>
        solve(() => (button?.does === 'continue' ? session.goOn() : session.release()))}
    />
  {/if}
{/snippet}

<Conversation
  {covered}
  onolder={session.hasOlder ? () => session.loadOlder() : undefined}
  bind:this={conversation}
>
  {#each session.messages as message (message.key)}
    <!-- Nothing shows a file's changes yet. -->
    <MessageView {message} linkTo={() => undefined} />
  {/each}
  {#if !session.error?.afterWaiting}{@render error()}{/if}
  {#each session.waiting as message (message.key)}
    <MessageView {message} linkTo={() => undefined} />
  {/each}
  {#if session.error?.afterWaiting}{@render error()}{/if}
  {#if session.problem}<ErrorEntry title={session.problem} />{/if}
  {#snippet footer()}
    <Composer
      bind:covered
      draft={session.draft}
      models={session.models}
      choice={session.choice}
      onchoice={(choice) => void session.choose(choice)}
      attachments={false}
      onsend={() => {
        conversation?.toEnd()
        void workspace.send(session)
      }}
      bind:this={composer}
    >
      {#snippet strip()}
        <Strip {workspace} {session} ondone={() => composer?.focus()} />
      {/snippet}
    </Composer>
  {/snippet}
</Conversation>

<style>
  b {
    display: block;
    margin-top: 8px;
  }

  .stopped {
    margin: 16px 0 0;
    color: var(--muted);
    font-size: 13px;
  }
</style>
