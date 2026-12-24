<script lang="ts">
  import { AlertDialog } from 'bits-ui'
  import Button from '../../components/ui/Button.svelte'
  import { describeRunning, type Quitting } from '../../state/quitting.svelte'

  interface Props {
    quitting: Quitting
    /** The name of a session, if it is known. */
    nameOf: (sessionId: string) => string | undefined
  }

  let { quitting, nameOf }: Props = $props()

  const said = $derived(quitting.running ? describeRunning(quitting.running, nameOf) : [])
</script>

<AlertDialog.Root bind:open={() => !!quitting.running, (open) => void (open || quitting.stay())}>
  <AlertDialog.Portal>
    <AlertDialog.Overlay class="overlay" />
    <AlertDialog.Content class="dialog">
      <AlertDialog.Title class="dialog-title">Quit Minke?</AlertDialog.Title>
      <AlertDialog.Description class="dialog-text">
        {#each said as sentence (sentence)}<p>{sentence}</p>{/each}
      </AlertDialog.Description>
      <div class="dialog-actions">
        <AlertDialog.Cancel>
          {#snippet child({ props })}<Button {...props} kind="second">Cancel</Button>{/snippet}
        </AlertDialog.Cancel>
        <AlertDialog.Action onclick={() => void quitting.quit()}>
          {#snippet child({ props })}<Button {...props} kind="danger">Quit</Button>{/snippet}
        </AlertDialog.Action>
      </div>
    </AlertDialog.Content>
  </AlertDialog.Portal>
</AlertDialog.Root>
