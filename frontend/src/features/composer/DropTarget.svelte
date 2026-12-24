<script lang="ts">
  import { handedFiles } from './handed-files'

  /**
   * Takes files that are dropped anywhere on the element that this is in. Tabs and commits are
   * dragged too, but are no files.
   */
  interface Props {
    ondrop: (files: File[], folders: string[]) => void
  }

  let { ondrop }: Props = $props()

  /** The browser says at least this often that something is held over the page. */
  const HELD_MS = 700

  let place = $state<HTMLElement>()
  let over = $state(false)
  /**
   * A picture of the page itself is dragged. Some browsers call that a file too. The mouse moves
   * again when that is over, also if what was dragged is gone by then.
   */
  let isOwn = false
  let timer: ReturnType<typeof setTimeout> | undefined

  /** Whether files are over the element. Elsewhere, the browser would open them in place of Minke. */
  function takes(event: DragEvent): boolean {
    if (!event.dataTransfer?.types.includes('Files')) return false
    event.preventDefault()
    return !isOwn && !!place?.parentElement?.contains(event.target as Node)
  }

  function hold(event: DragEvent) {
    if (!event.dataTransfer?.types.includes('Files')) return
    over = takes(event)
    event.dataTransfer.dropEffect = over ? 'copy' : 'none'
    // Leaving the window is not told apart from moving on in it, so this waits for silence.
    clearTimeout(timer)
    timer = setTimeout(() => (over = false), HELD_MS)
  }

  function drop(event: DragEvent) {
    clearTimeout(timer)
    over = false
    if (!takes(event)) return
    const { files, folders } = handedFiles(event.dataTransfer!)
    if (files.length || folders.length) ondrop(files, folders)
  }

  $effect(() => () => clearTimeout(timer))
</script>

<svelte:window
  ondragstart={() => (isOwn = true)}
  ondragend={() => (isOwn = false)}
  onpointermove={() => (isOwn = false)}
  ondragenter={hold}
  ondragover={hold}
  ondrop={drop}
/>

<div bind:this={place} hidden={!over}>
  <p><b>Drop to attach</b>Claude gets a copy</p>
</div>

<style>
  div {
    position: absolute;
    inset: 48px 0 0;
    z-index: 4;
    display: grid;
    place-items: center;
    background: color-mix(in srgb, var(--bg) 94%, transparent);
    pointer-events: none;
  }

  div[hidden] {
    display: none;
  }

  div::before {
    position: absolute;
    inset: 12px;
    border: 1px dashed var(--accent);
    border-radius: 12px;
    content: '';
  }

  p {
    margin: 0;
    color: var(--soft);
    font-size: 13px;
    text-align: center;
  }

  b {
    display: block;
    color: var(--text);
    font-size: 15px;
    font-weight: 550;
  }
</style>
