<script lang="ts">
  import { isFile, pathOf, type WindowId } from '../../state/sidebar.svelte'
  import type { Session } from '../../state/types'
  import type { Workspace } from '../../state/workspace.svelte'
  import Branch from './Branch.svelte'
  import Changes from './Changes.svelte'
  import Environment from './Environment.svelte'
  import Files from './Files.svelte'
  import FileWindow from './FileWindow.svelte'
  import PullRequest from './PullRequest.svelte'
  import Terminal from './Terminal.svelte'

  let { workspace, session, id }: { workspace: Workspace; session: Session; id: WindowId } =
    $props()
</script>

{#if isFile(id)}<FileWindow {session} path={pathOf(id)} />
{:else if id === 'changes'}<Changes {session} />
{:else if id === 'files'}<Files {session} />
{:else if id === 'branch'}<Branch {workspace} {session} />
{:else if id === 'terminal'}<Terminal {session} />
{:else if id === 'pr'}<PullRequest {workspace} {session} />
{:else}<Environment {workspace} {session} />{/if}
