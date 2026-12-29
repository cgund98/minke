<script lang="ts">
  import BlobImage from '../../components/ui/BlobImage.svelte'
  import CopyButton from '../../components/ui/CopyButton.svelte'
  import IconButton from '../../components/ui/IconButton.svelte'
  import { scrollerOf } from '../../components/ui/picture-loading'
  import { theme } from '../../state/theme.svelte'
  import CodeLines from './CodeLines.svelte'
  import { colorsOf, draw, type Drawn } from './diagram'

  interface Props {
    lines: string[]
    /** Claude is still writing, so that what cannot be read yet may be read soon. */
    waits?: boolean
  }

  let { lines, waits = false }: Props = $props()

  /** The least time between a change of the text and its drawing. */
  const PAUSE_MS = 200

  const source = $derived(lines.join('\n'))
  let box = $state<HTMLElement>()
  let near = $state(false)
  let isSource = $state(false)
  /** The last diagram that could be drawn stays, while a newer text is not ready or is wrong. */
  let shown = $state.raw<Extract<Drawn, { svg: Blob }>>()
  let error = $state<string>()
  let started = false

  $effect(() => {
    const observer = new IntersectionObserver(
      ([entry]) => {
        if (!entry?.isIntersecting) return
        near = true
        observer.disconnect()
      },
      { root: scrollerOf(box!), rootMargin: '600px' }
    )
    observer.observe(box!)
    return () => observer.disconnect()
  })

  $effect(() => {
    const text = source
    // The colors depend on the palette.
    void theme.palette
    if (!near) return
    // The first drawing is not delayed. A text that grows is, also while it is under way.
    const first = !started
    started = true
    let stale = false
    const timer = setTimeout(
      async () => {
        const colors = colorsOf(getComputedStyle(document.documentElement))
        const answer = await draw(text, colors)
        if (stale) return
        if ('error' in answer) error = answer.error
        else {
          shown = answer
          error = undefined
        }
      },
      first ? 0 : PAUSE_MS
    )
    return () => {
      stale = true
      clearTimeout(timer)
    }
  })

  // While the text may still grow, a half-written diagram is not an error.
  const problem = $derived(error && !waits ? error : undefined)
  // An old picture is kept for a text that Claude is still writing. Otherwise it would not match.
  const asCode = $derived(isSource || (error !== undefined && (!shown || !waits)))
</script>

<div class="diagram" bind:this={box}>
  <div class="tools">
    <IconButton
      icon="file"
      size={14}
      label={isSource ? 'Show diagram' : 'Show source'}
      aria-pressed={isSource}
      onclick={() => (isSource = !isSource)}
    />
    <CopyButton text={source} what="diagram source" />
  </div>
  {#if asCode}
    <!-- svelte-ignore a11y_no_noninteractive_tabindex -->
    <pre tabindex="0" role="region" aria-label="Diagram source"><CodeLines
        {lines}
        language={undefined}
      /></pre>
  {:else if shown}
    <div
      class="image"
      style:width="{shown.width}px"
      style:aspect-ratio="{shown.width} / {shown.height}"
    >
      <BlobImage content={shown.svg} alt="Diagram" />
    </div>
  {:else}
    <div class="waiting" aria-hidden="true"></div>
  {/if}
  {#if problem}<p class="problem" role="status">{problem}</p>{/if}
</div>

<style>
  .diagram {
    position: relative;
    min-width: 0;
    padding: 12px 14px;
    overflow-x: auto;
    border-radius: 8px;
    background: var(--field);
  }

  .tools {
    position: absolute;
    top: 4px;
    right: 4px;
    z-index: 1;
    display: flex;
    gap: 2px;
    opacity: 0;
  }

  .diagram:hover .tools,
  .tools:focus-within {
    opacity: 1;
  }

  .image {
    max-width: 100%;
    margin: 0 auto;
  }

  .image :global(img) {
    object-fit: contain;
  }

  .waiting {
    height: 80px;
  }

  pre {
    margin: 0;
    overflow-x: auto;
    font: 12px/20px var(--mono);
  }

  .problem {
    margin: 8px 0 0;
    color: var(--error);
    font-size: 12px;
    line-height: 1.4;
  }
</style>
