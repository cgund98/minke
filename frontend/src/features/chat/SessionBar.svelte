<script lang="ts">
  import { AlertDialog, DropdownMenu } from 'bits-ui'
  import { tick } from 'svelte'
  import Button from '../../components/ui/Button.svelte'
  import Icon from '../../components/ui/Icon.svelte'
  import IconButton from '../../components/ui/IconButton.svelte'
  import type { WindowId } from '../../state/sidebar.svelte'
  import type { Session } from '../../state/types'
  import type { Workspace } from '../../state/workspace.svelte'

  interface Props {
    workspace: Workspace
    session: Session
    onwindow: (id: WindowId) => void
    onsidebar: () => void
    onarchive: () => void
    ondelete: () => void
  }

  let { workspace, session, onwindow, onsidebar, onarchive, ondelete }: Props = $props()

  let more = $state<HTMLButtonElement>()
  let field = $state<HTMLInputElement>()
  let renaming = $state(false)
  let deleting = $state(false)
  let name = $state('')

  const problem = $derived(workspace.renameProblem(session, name.trim()))
  const running = $derived(session.state.kind === 'working' || session.state.kind === 'setup')
  const losesChanges = $derived(
    session.state.kind === 'uncommitted' ||
      ('next' in session.state && session.state.next.kind === 'uncommitted')
  )

  async function rename() {
    name = session.name
    renaming = true
    await tick()
    field?.select()
  }

  async function end(save: boolean, refocus: boolean) {
    if (!renaming || (save && problem)) return
    renaming = false
    if (save) workspace.rename(session, name.trim())
    await tick()
    if (refocus) more?.focus()
  }
</script>

<header data-tauri-drag-region>
  {#if renaming}
    <input
      type="text"
      aria-label="Session name"
      aria-describedby="rename-problem"
      aria-invalid={!!problem}
      maxlength="80"
      autocomplete="off"
      spellcheck="false"
      bind:this={field}
      bind:value={name}
      onblur={() => end(!problem, false)}
      onkeydown={(event) => {
        if (event.isComposing) return
        if (event.key !== 'Enter' && event.key !== 'Escape') return
        // Otherwise the same press also reaches the menu's button, which gets the focus.
        event.preventDefault()
        void end(event.key === 'Enter', true)
      }}
    />
    <span class="problem" id="rename-problem" role="status">{problem}</span>
  {:else}
    <h1 title={session.name}>{session.name}</h1>
  {/if}
  <span class="project">{session.project}</span>
  {#if !renaming}
    <DropdownMenu.Root>
      <DropdownMenu.Trigger>
        {#snippet child({ props })}
          <IconButton {...props} icon="more" label="Session actions" bind:element={more} />
        {/snippet}
      </DropdownMenu.Trigger>
      <DropdownMenu.Portal>
        <DropdownMenu.Content
          class="popover"
          style="width: 216px"
          align="start"
          sideOffset={4}
          onCloseAutoFocus={(event) => {
            // The focus belongs in the name's field.
            if (renaming) event.preventDefault()
          }}
        >
          <DropdownMenu.Group>
            <DropdownMenu.GroupHeading class="group">Open in</DropdownMenu.GroupHeading>
            <!-- These, and copying the path, need a real worktree. -->
            {#each ['VS Code', 'Zed', 'Finder'] as app (app)}
              <DropdownMenu.Item class="item">{app}</DropdownMenu.Item>
            {/each}
          </DropdownMenu.Group>
          <DropdownMenu.Separator class="separator" />
          <DropdownMenu.Item class="item">Copy worktree path</DropdownMenu.Item>
          <DropdownMenu.Separator class="separator" />
          <DropdownMenu.Item class="item" onSelect={rename}>Rename session</DropdownMenu.Item>
          {#if session.archived}
            <DropdownMenu.Item class="item" onSelect={() => workspace.restore(session)}>
              Restore session
            </DropdownMenu.Item>
          {:else}
            <DropdownMenu.Item class="item" onSelect={onarchive}>Archive session</DropdownMenu.Item>
          {/if}
          <DropdownMenu.Item class="item danger" onSelect={() => (deleting = true)}>
            Delete session…
          </DropdownMenu.Item>
        </DropdownMenu.Content>
      </DropdownMenu.Portal>
    </DropdownMenu.Root>
  {/if}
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
</header>

<AlertDialog.Root bind:open={deleting}>
  <AlertDialog.Portal>
    <AlertDialog.Overlay class="overlay" />
    <AlertDialog.Content class="dialog">
      <AlertDialog.Title class="dialog-title">Delete {session.name}?</AlertDialog.Title>
      <AlertDialog.Description class="dialog-text">
        This deletes the conversation, the worktree and the {session.sandbox === 'VM'
          ? 'VM'
          : 'container'}. The branch and its commits are kept.
        {#if running}<b>The session is still running and will be stopped.</b>{/if}
        {#if losesChanges}<b>Changes you have not committed will be lost.</b>{/if}
      </AlertDialog.Description>
      <div class="dialog-actions">
        <AlertDialog.Cancel>
          {#snippet child({ props })}<Button {...props} kind="second">Cancel</Button>{/snippet}
        </AlertDialog.Cancel>
        <AlertDialog.Action onclick={ondelete}>
          {#snippet child({ props })}
            <Button {...props} kind="danger">Delete session</Button>
          {/snippet}
        </AlertDialog.Action>
      </div>
    </AlertDialog.Content>
  </AlertDialog.Portal>
</AlertDialog.Root>

<style>
  header {
    display: flex;
    align-items: center;
    gap: 10px;
    min-width: 0;
    padding: 0 12px 0 20px;
    border-bottom: 1px solid var(--line);
    background: var(--bar);
    font-size: 13px;
  }

  h1 {
    min-width: 0;
    margin: 0;
    overflow: hidden;
    font-size: 13px;
    font-weight: 550;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .project {
    flex: none;
    color: var(--muted);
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

  input {
    width: 220px;
    height: 28px;
    margin-left: -9px;
    padding: 0 8px;
    border: 1px solid var(--input-line);
    border-radius: 6px;
    background: var(--input);
    font-weight: 550;
  }

  input:focus-visible {
    outline-offset: -1px;
  }

  input[aria-invalid='true'] {
    border-color: var(--error);
    outline-color: var(--error);
  }

  .problem {
    color: var(--error);
    font-size: 12.5px;
  }

  .problem:empty {
    display: none;
  }

  b {
    display: block;
    margin-top: 8px;
  }
</style>
