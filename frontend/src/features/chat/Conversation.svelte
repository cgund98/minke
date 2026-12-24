<script lang="ts">
  import { onMount, tick, type Snippet } from 'svelte'
  import Button from '../../components/ui/Button.svelte'

  interface Props {
    /** Loads what came before. Without it, everything is there. */
    onolder?: () => Promise<unknown>
    /** How much the strip covers at the bottom, in pixels. */
    covered?: number
    children: Snippet
    footer: Snippet
  }

  let { onolder, covered = 0, children, footer }: Props = $props()

  /** What a strip of one line covers. The conversation always ends above that. */
  const LINE = 34

  let scroller = $state<HTMLElement>()!
  let page = $state<HTMLElement>()!
  let column = $state<HTMLElement>()!
  /** Whether the end is in sight. If so, it stays in sight. */
  let atEnd = true

  /** Where the last message is in sight. The room for a tall strip comes after it. */
  const end = () => page.offsetHeight - scroller.clientHeight
  const isNearEnd = () => end() - scroller.scrollTop < 40

  export function toEnd() {
    atEnd = true
    // Someone who has scrolled into that room stays there.
    scroller.scrollTop = Math.max(scroller.scrollTop, end())
  }

  /** Makes a change that moves things, such as opening the sidebar. What was pressed stays in place. */
  export async function keepInPlace(element: HTMLElement, change: () => void) {
    const { top } = element.getBoundingClientRect()
    let follows = atEnd
    atEnd = false
    change()
    await tick()
    // The sidebar may cover all of it.
    if (element.offsetParent) {
      scroller.scrollTop += element.getBoundingClientRect().top - top
      follows = isNearEnd()
    }
    // The observer still has to hear of this change, and must not scroll for it.
    requestAnimationFrame(() => requestAnimationFrame(() => (atEnd = follows)))
  }

  onMount(() => {
    const observer = new ResizeObserver(() => {
      if (atEnd) toEnd()
    })
    observer.observe(column)
    observer.observe(scroller)
    return () => observer.disconnect()
  })

  async function older() {
    const fromEnd = scroller.scrollHeight - scroller.scrollTop
    atEnd = false
    await onolder?.()
    await tick()
    scroller.scrollTop = scroller.scrollHeight - fromEnd
  }
</script>

<!-- It takes focus so that the keyboard can scroll it. -->
<!-- svelte-ignore a11y_no_noninteractive_tabindex -->
<main
  aria-label="Conversation"
  tabindex="0"
  bind:this={scroller}
  onscroll={() => (atEnd = isNearEnd())}
>
  <div class="page" bind:this={page} style:--line-of-strip="{LINE}px">
    <div class="column" bind:this={column}>
      {#if onolder}
        <div class="older">
          <Button size="small" kind="plain" onclick={older}>Show earlier messages</Button>
        </div>
      {/if}
      {@render children()}
    </div>
  </div>
  <!-- Room to scroll to what a taller strip covers. Nothing moves until someone scrolls. -->
  <div style:height="{Math.max(0, covered - LINE)}px"></div>
</main>

<footer>{@render footer()}</footer>

<style>
  main {
    min-height: 0;
    overflow-y: auto;
    scrollbar-color: var(--send) transparent;
    scrollbar-gutter: stable both-edges;
    scrollbar-width: thin;
  }

  main:focus-visible {
    outline-offset: -2px;
  }

  .page {
    display: flex;
    flex-direction: column;
    min-height: 100%;
  }

  /* The message box has the same room beside it, so --pad keeps the text inside its round corners. */
  .page,
  footer {
    --beside: 24px;
  }

  /* A short conversation sits at the bottom, by the message box. */
  .column {
    width: calc(100% - 2 * var(--beside));
    max-width: calc(var(--column) + 2 * var(--pad));
    margin: auto auto 0;
    padding: 12px var(--pad) calc(var(--line-of-strip) + 18px);
  }

  .older {
    display: grid;
    justify-items: center;
    margin-bottom: 12px;
  }

  footer {
    padding: 0 var(--beside) 10px;
  }

  /* Beside an open sidebar. */
  @container chat (max-width: 640px) {
    .page,
    footer {
      --beside: 12px;
    }

    footer {
      padding-bottom: 8px;
    }
  }
</style>
