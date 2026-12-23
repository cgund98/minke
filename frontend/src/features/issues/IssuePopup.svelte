<script lang="ts">
  import Button from '../../components/ui/Button.svelte'
  import Icon from '../../components/ui/Icon.svelte'
  import IconButton from '../../components/ui/IconButton.svelte'
  import type { LiveWorkspace } from '../../state/live-workspace.svelte'
  import { issueWords } from '../../state/session-error'

  let { workspace }: { workspace: LiveWorkspace } = $props()

  const issue = $derived(workspace.popup)
  const words = $derived(issue && issueWords(issue, workspace.stoppedByIssue))
</script>

<!-- What concerns every session. It stays until it is solved or closed. -->
<section role="status" aria-label="Notices">
  {#if words}
    <div class="popup">
      <span class="alert"><Icon name="alert" /></span>
      <div>
        <b>{words.title}</b>
        <p>{words.text}</p>
        <div class="actions">
          <Button size="compact" onclick={() => void workspace.retryIssue()}>Try again</Button>
        </div>
      </div>
      <IconButton
        icon="close"
        size={12}
        label="Close: {words.title}"
        onclick={() => workspace.closePopup()}
      />
    </div>
  {/if}
</section>

<style>
  section {
    position: fixed;
    top: 60px;
    right: 16px;
    z-index: 4;
    width: 340px;
  }

  .popup {
    display: grid;
    grid-template-columns: 16px minmax(0, 1fr) 28px;
    gap: 0 10px;
    padding: 12px 10px 12px 14px;
    border: 1px solid var(--line);
    border-radius: 10px;
    background: var(--popover);
    box-shadow: 0 8px 24px var(--shadow);
    font-size: 13px;
    line-height: 20px;
  }

  .popup > :global(button) {
    margin-top: -4px;
  }

  .alert {
    margin-top: 2px;
    color: var(--error);
  }

  b {
    font-weight: 550;
  }

  p {
    margin: 0;
    color: var(--soft);
  }

  .actions {
    margin-top: 10px;
  }
</style>
