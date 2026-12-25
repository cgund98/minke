<script lang="ts">
  import CopyButton from '../../components/ui/CopyButton.svelte'

  interface Props {
    text: string
    /** What it is, for the button's name. */
    what: string
    /** Where the text leads. */
    href?: string
    onopen?: (event: MouseEvent) => void
  }

  let { text, what, href, onopen }: Props = $props()
</script>

<span class="copyable">
  {#if href}<a {href} target="_blank" rel="noreferrer" onclick={onopen}>
      <code title={text}>{text}</code>
    </a>
  {:else}<code title={text}>{text}</code>{/if}
  <CopyButton {text} {what} />
</span>

<style>
  /* The button is taller than the line it is in. */
  .copyable {
    display: flex;
    height: 20px;
    align-items: center;
    gap: 4px;
    min-width: 0;
    color: var(--text);
  }

  code {
    min-width: 0;
    overflow: hidden;
    font-size: 12px;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  a {
    display: flex;
    min-width: 0;
    color: inherit;
    text-decoration: underline;
    text-underline-offset: 2px;
  }
</style>
