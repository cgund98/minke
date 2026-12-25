<script lang="ts">
  import { onMount, tick } from 'svelte'
  import Chat from '../features/chat/Chat.svelte'
  import DeletionPage from '../features/chat/DeletionPage.svelte'
  import SampleChat from '../features/chat/SampleChat.svelte'
  import IssuePopup from '../features/issues/IssuePopup.svelte'
  import Navbar from '../features/navbar/Navbar.svelte'
  import SearchPalette from '../features/navbar/SearchPalette.svelte'
  import NewSessionPage from '../features/new-session/NewSession.svelte'
  import { focusBranch, focusTab } from '../features/sidebar/focus'
  import LiveSidebar from '../features/sidebar/LiveSidebar.svelte'
  import SampleSidebar from '../features/sidebar/SampleSidebar.svelte'
  import Settings from '../features/settings/Settings.svelte'
  import { SampleWorkspace } from '../mock/workspace.svelte'
  import { NewSession } from '../state/draft.svelte'
  import { LiveSession } from '../state/live-session.svelte'
  import { LiveWorkspace } from '../state/live-workspace.svelte'
  import { Route } from '../state/route.svelte'
  import { NAVBAR_WIDTH, SidebarSize, type WindowId } from '../state/sidebar.svelte'
  import type { Session } from '../state/types'
  import type { Workspace } from '../state/workspace.svelte'

  interface Props {
    workspace: Workspace
    /** The version of the local API. */
    version: string
  }

  let { workspace, version }: Props = $props()

  const route = new Route()
  onMount(() => route.listen())

  // Without a session in the address, or with one that is gone, the most recent one shows.
  const session = $derived.by(() => {
    if (route.page.kind === 'new') return undefined
    const wanted = route.page.kind === 'session' ? workspace.find(route.page.id) : undefined
    return wanted ?? workspace.recent()[0]
  })
  const sample = $derived.by(() => {
    if (!(workspace instanceof SampleWorkspace) || !session) return undefined
    const found = workspace.find(session.id)
    return found && { workspace, session: found }
  })
  const live = $derived(session instanceof LiveSession ? session : undefined)
  const sidebar = $derived(live?.deletion ? undefined : (sample?.session ?? live)?.sidebar)
  const project = $derived.by(() => {
    const wanted = route.page.kind === 'new' ? route.page.project : ''
    return workspace.projects.includes(wanted) ? wanted : ''
  })

  // Lives as long as the new-session screen does. Leaving it discards what was entered.
  const isNew = $derived(!session)
  const starting = $derived(isNew ? new NewSession(workspace.choice) : undefined)

  const size = new SidebarSize()
  const sidebarOpen = $derived(!!sidebar?.open)
  /** The sidebar covers the chat. */
  const covered = $derived(sidebarOpen && size.fills)

  /** Opens a window beside the chat, ready for the keyboard. */
  function show(id: WindowId) {
    sidebar?.show(id)
    void (id === 'branch' ? focusBranch() : focusTab(id))
  }

  async function toggleSidebar(on: boolean) {
    if (!sidebar) return
    sidebar.open = on
    if (!on) size.filled = false
    await tick()
    document.querySelector<HTMLElement>(`[aria-label="${on ? 'Hide' : 'Show'} sidebar"]`)?.focus()
  }

  let searching = $state(false)
  let scope = $state('')

  function search(within = '') {
    scope = within
    searching = true
  }

  const open = ({ id }: Session) => route.openSession(id)

  function leave(from: Session) {
    const next = workspace.after(from)
    if (next) open(next)
    else route.openNew(from.project)
  }

  async function archive(gone: Session) {
    if (await workspace.archive(gone)) leave(gone)
  }

  async function remove(gone: Session, signal: AbortSignal) {
    if (await workspace.remove(gone, signal)) leave(gone)
  }

  /** Starts the session that is being set up, or returns why it cannot start. */
  async function start(from: NewSession): Promise<string> {
    const started = await workspace.start(project, from)
    if (typeof started === 'string') return started
    // The person may have gone elsewhere meanwhile.
    if (starting === from) open(started)
    return ''
  }

  function onkeydown(event: KeyboardEvent) {
    if (event.key.toLowerCase() !== 'k' || !(event.metaKey || event.ctrlKey)) return
    // In a shell, Ctrl+K deletes to the end of the line.
    if (!event.metaKey && (event.target as Element).closest?.('.xterm')) return
    event.preventDefault()
    if (!route.settings) search()
  }
</script>

<svelte:window
  {onkeydown}
  bind:innerWidth={() => size.outer.width, (width) => (size.outer.width = width ?? 0)}
  bind:innerHeight={() => size.outer.height, (height) => (size.outer.height = height ?? 0)}
/>

<div
  class="window"
  style:grid-template-columns="{NAVBAR_WIDTH}px minmax(0, 1fr){sidebarOpen && !covered
    ? ` ${size.width}px`
    : ''}"
>
  <Navbar
    {workspace}
    current={session}
    starting={starting && project ? { project, name: starting.name } : undefined}
    onopen={open}
    onnew={(within) => route.openNew(within)}
    onsearch={search}
    onsettings={() => route.openSettings()}
  />
  {#if live?.deletion}
    <div class="page">
      {#key live.id}<DeletionPage session={live} />{/key}
    </div>
  {:else if session}
    <!-- Hidden, not gone, so that it keeps its place. -->
    <div class="page chat" hidden={covered}>
      {#key session.id}
        {#if sample}
          <SampleChat
            {...sample}
            onwindow={show}
            onsidebar={() => toggleSidebar(true)}
            onarchive={() => archive(session)}
            ondelete={(signal) => remove(session, signal)}
          />
        {:else if workspace instanceof LiveWorkspace && live}
          <Chat
            {workspace}
            session={live}
            onwindow={show}
            onsettings={() => route.openSettings('Sandbox')}
            onsidebar={() => toggleSidebar(true)}
            onarchive={() => archive(session)}
            ondelete={(signal) => remove(session, signal)}
          />
        {/if}
      {/key}
    </div>
    {#if sidebarOpen}
      {#key session.id}
        {#if sample}
          <SampleSidebar {...sample} {size} onclose={() => toggleSidebar(false)} />
        {:else if workspace instanceof LiveWorkspace && live}
          <LiveSidebar {workspace} session={live} {size} onclose={() => toggleSidebar(false)} />
        {/if}
      {/key}
    {/if}
  {:else if starting}
    <div class="page">
      <NewSessionPage
        {workspace}
        {project}
        {starting}
        onproject={(next) => {
          if (next !== project) starting.base = starting.runtime = ''
          route.openNew(next)
        }}
        onopen={open}
        onstart={() => start(starting)}
      />
    </div>
  {/if}
</div>

{#if workspace instanceof LiveWorkspace}<IssuePopup {workspace} />{/if}

<SearchPalette
  {workspace}
  current={session}
  bind:open={searching}
  bind:project={scope}
  onopen={open}
/>
{#if route.settings}
  <Settings {workspace} {version} at={route.settingsPlace} onclose={() => route.closeSettings()} />
{/if}

<style>
  .window {
    display: grid;
    grid-template-rows: minmax(0, 1fr);
    height: 100%;
  }

  .page {
    position: relative;
    display: grid;
    grid-template-rows: 48px minmax(0, 1fr);
    min-width: 0;
    min-height: 0;
  }

  .chat {
    grid-template-rows: 48px minmax(0, 1fr) auto;
    container: chat / inline-size;
  }

  .page[hidden] {
    display: none;
  }
</style>
