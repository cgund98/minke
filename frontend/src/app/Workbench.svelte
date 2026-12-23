<script lang="ts">
  import { onMount } from 'svelte'
  import Chat from '../features/chat/Chat.svelte'
  import Navbar from '../features/navbar/Navbar.svelte'
  import SearchPalette from '../features/navbar/SearchPalette.svelte'
  import NewSessionPage from '../features/new-session/NewSession.svelte'
  import Settings from '../features/settings/Settings.svelte'
  import { NewSession } from '../state/draft.svelte'
  import { Route } from '../state/route.svelte'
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
  const project = $derived.by(() => {
    const wanted = route.page.kind === 'new' ? route.page.project : ''
    return workspace.projects.includes(wanted) ? wanted : ''
  })

  // Lives as long as the new-session screen does. Leaving it discards what was entered.
  const isNew = $derived(!session)
  const starting = $derived(isNew ? new NewSession() : undefined)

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

  function archive(gone: Session) {
    workspace.archive(gone)
    leave(gone)
  }

  function remove(gone: Session) {
    workspace.remove(gone)
    leave(gone)
  }

  function onkeydown(event: KeyboardEvent) {
    if (event.key.toLowerCase() !== 'k' || !(event.metaKey || event.ctrlKey)) return
    event.preventDefault()
    if (!route.settings) search()
  }
</script>

<svelte:window {onkeydown} />

<div class="window">
  <Navbar
    {workspace}
    current={session}
    starting={starting && project ? { project, name: starting.name } : undefined}
    onopen={open}
    onnew={(within) => route.openNew(within)}
    onsearch={search}
    onsettings={() => route.openSettings()}
  />
  {#if session}
    <div class="page chat">
      {#key session.id}
        <Chat
          {workspace}
          {session}
          onarchive={() => archive(session)}
          ondelete={() => remove(session)}
        />
      {/key}
    </div>
  {:else if starting}
    <div class="page">
      <NewSessionPage
        {workspace}
        {project}
        {starting}
        onproject={(next) => {
          if (next !== project) starting.base = 'main'
          route.openNew(next)
        }}
        onopen={open}
        onstart={() => open(workspace.start(project, starting))}
      />
    </div>
  {/if}
</div>

<SearchPalette
  {workspace}
  current={session}
  bind:open={searching}
  bind:project={scope}
  onopen={open}
/>
{#if route.settings}
  <Settings projects={workspace.projects} {version} onclose={() => route.closeSettings()} />
{/if}

<style>
  .window {
    display: grid;
    grid-template-columns: 228px minmax(0, 1fr);
    grid-template-rows: minmax(0, 1fr);
    height: 100%;
  }

  .page {
    display: grid;
    grid-template-rows: 48px minmax(0, 1fr);
    min-width: 0;
    min-height: 0;
  }

  .chat {
    grid-template-rows: 48px minmax(0, 1fr) auto;
  }
</style>
