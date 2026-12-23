<script lang="ts">
  import IconButton from './IconButton.svelte'

  /** `what` is said in the label, such as "branch name". */
  let { text, what }: { text: string; what: string } = $props()

  let copied = $state(false)
  let timer: ReturnType<typeof setTimeout>

  async function copy() {
    await navigator.clipboard.writeText(text)
    copied = true
    clearTimeout(timer)
    timer = setTimeout(() => (copied = false), 1_400)
  }
</script>

<IconButton
  icon={copied ? 'check' : 'copy'}
  size={14}
  label={copied ? 'Copied' : `Copy ${what}`}
  onclick={copy}
/>
