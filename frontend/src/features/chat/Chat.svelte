<script lang="ts">
  import { capitalized, isolationName } from '../../state/runtimes'
  import { DropdownMenu } from 'bits-ui'
  import { onMount, untrack } from 'svelte'
  import type { Call } from '../../state/calls'
  import type { FilePlace } from '../../state/file-links'
  import { installedApps } from '../../state/installed-apps.svelte'
  import type { LiveSession } from '../../state/live-session.svelte'
  import { attachmentWindow, type WindowId } from '../../state/sidebar.svelte'
  import { lossesOf } from '../../state/deletion'
  import type { LiveWorkspace } from '../../state/live-workspace.svelte'
  import { issueWords, stoppedBy } from '../../state/session-error'
  import IconButton from '../../components/ui/IconButton.svelte'
  import OpenInItems from '../open-in/OpenInItems.svelte'
  import Composer from '../composer/Composer.svelte'
  import DropTarget from '../composer/DropTarget.svelte'
  import Conversation from './Conversation.svelte'
  import ErrorEntry from './ErrorEntry.svelte'
  import MessageView from './MessageView.svelte'
  import SandboxButton from './SandboxButton.svelte'
  import SessionBar from './SessionBar.svelte'
  import Strip from './Strip.svelte'

  interface Props {
    workspace: LiveWorkspace
    session: LiveSession
    /** Archives or deletes the session, and shows another. */
    onarchive: () => void
    ondelete: (signal: AbortSignal) => Promise<void> | void
    /** Opens a window in the sidebar. */
    onwindow: (id: WindowId) => void
    onsidebar: () => void
    /** Opens the settings of sandboxes, where the path of Claude's CLI is. */
    onsettings: () => void
  }

  let { workspace, session, onarchive, ondelete, onwindow, onsidebar, onsettings }: Props = $props()

  let composer = $state<Composer>()

  // A skill that a setting names, and the sandbox lacks, shows a notice once Claude rests. The list is
  // cheap to read, unlike the details of the sandbox. Found again when the window is used.
  $effect(() => {
    if (!session.info.isolated) return
    const look = () => !document.hidden && session.skills.refresh()
    untrack(look)
    const timer = setInterval(look, 30_000)
    document.addEventListener('visibilitychange', look)
    return () => {
      clearInterval(timer)
      document.removeEventListener('visibilitychange', look)
    }
  })
  let covered = $state(0)
  let conversation = $state<Conversation>()

  const running = $derived(workspace.status(session).mark === 'working')

  /** What keeps this session and others from going on. A popup shows it, unless it was closed. */
  const issue = $derived(workspace.isStopped(session) ? workspace.issue : undefined)

  /** Which sandbox it is, and how it is when it is not as usual. */
  const sandbox = $derived.by(() => {
    const kind = session.info.isolated
      ? capitalized(isolationName(session.info.runtime))
      : 'This computer'
    const { state, short } = session.environment
    const isUsual = !state || ['running', 'working', 'stopped'].includes(state.phase)
    return isUsual && short !== 'out of memory' ? kind : `${kind}, ${short}`
  })

  /** What deleting would lose. */
  const lost = $derived.by(() => {
    const losses = lossesOf(session.atRisk)
    return losses && `${losses}, and will be lost.`
  })
  /** Minke deletes neither what is not its own, nor what it cannot reach. */
  const leaves = $derived(['unrecognized', 'project_missing'].includes(session.worktree.condition))

  /** What pressing a file does: shows its changes, if there still are any. */
  function linkTo(path: string) {
    // Claude names files in full, and Git from the top of the worktree.
    const inside = path.replace(`${session.info.folder}/`, '')
    if (!session.branch.all.some((file) => file.path === inside)) return undefined
    return () => {
      session.sidebar.showChange(inside)
      onwindow('changes')
    }
  }

  function oncall({ key }: Call, line: HTMLElement) {
    void conversation?.keepInPlace(line, () => session.activity.show(key))
  }

  const picture = (id: string) => session.picture(id)
  const worktreePicture = (path: string) => session.worktreePicture(path)

  function openFile(place: FilePlace) {
    session.sidebar.showFile(place)
    onwindow(`file:${place.path}`)
  }

  /** With no messages that wait, it stays in one place, and so keeps its details open. */
  const isAfterWaiting = $derived(!!session.error?.afterWaiting && session.waiting.length > 0)

  function solve(action: () => Promise<unknown>) {
    void action()
    conversation?.toEnd()
    composer?.focus()
  }

  onMount(() => {
    composer?.focus()
    void installedApps.refresh()
    return workspace.show(session)
  })
</script>

<!-- Something else, such as a terminal or the review host, may have changed the branch, and the
     person may have installed an editor. -->
<svelte:window
  onfocus={() => {
    session.readBranch(true)
    void installedApps.refresh()
  }}
/>

<SessionBar
  {workspace}
  {session}
  {onarchive}
  {ondelete}
  asks={!!session.losses}
  onasking={() => (session.losses = undefined)}
>
  {#snippet places()}
    {#if session.worktree.condition === 'ready'}
      <OpenInItems apps={installedApps.shown} onopen={(app) => void session.openIn(app)} />
    {/if}
    <DropdownMenu.Item
      class="item"
      onSelect={() => void navigator.clipboard.writeText(session.info.folder)}
    >
      Copy {session.hasWorktree ? 'worktree' : 'folder'} path
    </DropdownMenu.Item>
  {/snippet}
  {#snippet consequences()}
    {#if !session.hasWorktree}
      The session disappears from Minke. The project folder and all files in it stay.
    {:else if leaves}
      The session disappears from Minke. The folder of its worktree and its branch stay.
    {:else}
      This deletes the session and its worktree. The branch and its commits are kept.
    {/if}
    Claude Code's own record of the conversation stays.
    {#if running}<b>Claude is still working and will be stopped.</b>{/if}
    {#if lost && !leaves && session.hasWorktree}<b>{lost}</b>{/if}
  {/snippet}
  <SandboxButton onclick={() => onwindow('environment')}>{sandbox}</SandboxButton>
  {#if !session.sidebar.open}
    <!-- While it is open, the button to hide it is at the end of its tabs. -->
    <IconButton icon="panel" label="Show sidebar" aria-expanded="false" onclick={onsidebar} />
  {/if}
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
    {const { button, inSettings, ...words } = $derived(session.error)}
    <ErrorEntry
      {...words}
      label={button?.label}
      onsettings={inSettings ? onsettings : undefined}
      onsolve={() =>
        solve(() => {
          if (button?.does === 'restore') return session.restoreWorktree()
          return button?.does === 'continue' ? session.goOn() : session.release()
        })}
    />
  {/if}
{/snippet}

<Conversation
  {covered}
  onolder={session.hasOlder ? () => session.loadOlder() : undefined}
  bind:this={conversation}
>
  {#each session.messages as message (message.key)}
    {const isLast = $derived(message === session.messages.at(-1))}
    <MessageView
      {message}
      activity={session.activity}
      {oncall}
      {picture}
      onattachment={(file) => onwindow(attachmentWindow(file))}
      onskill={(name) => onwindow(`skill:${name}`)}
      {worktreePicture}
      {isLast}
      working={session.working && isLast}
      changing={session.working}
      {linkTo}
      folder={session.info.folder}
      onfile={openFile}
    />
  {/each}
  {#if !isAfterWaiting}{@render error()}{/if}
  {#each session.waiting as message (message.key)}
    <MessageView
      {message}
      activity={session.activity}
      {oncall}
      {picture}
      onattachment={(file) => onwindow(attachmentWindow(file))}
      onskill={(name) => onwindow(`skill:${name}`)}
      {linkTo}
      folder={session.info.folder}
      onfile={openFile}
    />
  {/each}
  {#if isAfterWaiting}{@render error()}{/if}
  {#if session.problem}<ErrorEntry title={session.problem} />{/if}
  {#snippet footer()}
    <Composer
      bind:covered
      draft={session.draft}
      models={workspace.models}
      choice={session.choice}
      usage={session.usage}
      skills={session.skills}
      onchoice={(choice) => void session.choose(choice)}
      onsend={() => {
        conversation?.toEnd()
        void workspace.send(session)
      }}
      bind:this={composer}
    >
      {#snippet strip()}
        <Strip {workspace} {session} {onwindow} {onarchive} ondone={() => composer?.focus()} />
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
