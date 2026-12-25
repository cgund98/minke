<script lang="ts">
  import { AlertDialog, DropdownMenu } from 'bits-ui'
  import { tick, type Snippet } from 'svelte'
  import Button from '../../components/ui/Button.svelte'
  import IconButton from '../../components/ui/IconButton.svelte'
  import type { Session } from '../../state/types'
  import type { Workspace } from '../../state/workspace.svelte'

  interface Props {
    workspace: Workspace
    session: Session
    onarchive: () => void
    ondelete: (signal: AbortSignal) => Promise<void> | void
    /** More would be lost than the dialog has said, so it stays open and says it. */
    asks?: boolean
    /** The dialog is about to open. */
    onasking?: () => void
    /** The first items of the menu: where else to look at the session. */
    places: Snippet
    /** What deleting the session does. */
    consequences: Snippet
    /** What stands at the right. */
    children?: Snippet
  }

  let {
    workspace,
    session,
    onarchive,
    ondelete,
    asks = false,
    onasking,
    places,
    consequences,
    children
  }: Props = $props()

  let more = $state<HTMLButtonElement>()
  let field = $state<HTMLInputElement>()
  let renaming = $state(false)
  let deleting = $state(false)
  /** Ends the look for what would be lost, which has to come before the deletion. */
  let checking = $state.raw<AbortController>()
  let name = $state('')

  /** Why the last name was refused. */
  let refused = $state('')

  const problem = $derived(refused || workspace.renameProblem(session, name.trim()))

  async function rename() {
    name = session.name
    refused = ''
    renaming = true
    await tick()
    field?.select()
  }

  async function remove() {
    const check = new AbortController()
    checking = check
    await ondelete(check.signal)
    if (check.signal.aborted) return // The person has closed the dialog.
    checking = undefined
    // What else went wrong is in the chat.
    deleting = asks
  }

  function toggleDialog(open: boolean) {
    deleting = open
    if (open) return
    checking?.abort()
    checking = undefined
  }

  async function end(save: boolean, refocus: boolean) {
    if (!renaming || (save && problem)) return
    if (save && name.trim() !== session.name) {
      refused = await workspace.rename(session, name.trim())
      if (refused) return
    }
    renaming = false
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
      oninput={() => (refused = '')}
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
          {@render places()}
          <DropdownMenu.Separator class="separator" />
          <DropdownMenu.Item class="item" onSelect={rename}>Rename session</DropdownMenu.Item>
          {#if session.archived}
            <DropdownMenu.Item class="item" onSelect={() => workspace.restore(session)}>
              Restore session
            </DropdownMenu.Item>
          {:else}
            <DropdownMenu.Item class="item" onSelect={onarchive}>Archive session</DropdownMenu.Item>
          {/if}
          <DropdownMenu.Item
            class="item danger"
            onSelect={() => {
              onasking?.()
              deleting = true
            }}
          >
            Delete session…
          </DropdownMenu.Item>
        </DropdownMenu.Content>
      </DropdownMenu.Portal>
    </DropdownMenu.Root>
  {/if}
  <div class="end">{@render children?.()}</div>
</header>

<AlertDialog.Root bind:open={() => deleting, toggleDialog}>
  <AlertDialog.Portal>
    <AlertDialog.Overlay class="overlay" />
    <AlertDialog.Content class="dialog">
      <AlertDialog.Title class="dialog-title">Delete {session.name}?</AlertDialog.Title>
      <AlertDialog.Description class="dialog-text">
        {@render consequences()}
      </AlertDialog.Description>
      <div class="dialog-actions">
        <AlertDialog.Cancel>
          {#snippet child({ props })}<Button {...props} kind="second">Cancel</Button>{/snippet}
        </AlertDialog.Cancel>
        <AlertDialog.Action onclick={remove}>
          {#snippet child({ props })}
            <Button {...props} kind="danger" disabled={!!checking}>
              {checking ? 'Checking…' : 'Delete session'}
            </Button>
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

  .end {
    display: flex;
    flex: none;
    align-items: center;
    gap: 10px;
    margin-left: auto;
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
</style>
