<script lang="ts">
  interface Props {
    label: string
    /** A vertical line sizes what is right of it, a horizontal one what is below. */
    orientation: 'vertical' | 'horizontal'
    size: number
    min: number
    max: number
    onreset: () => void
  }

  let { label, orientation, size = $bindable(), min, max, onreset }: Props = $props()

  const STEP = 24
  let from: { at: number; size: number } | undefined

  const at = (event: PointerEvent) => (orientation === 'vertical' ? event.clientX : event.clientY)

  function onkeydown(event: KeyboardEvent) {
    const [grow, shrink] =
      orientation === 'vertical' ? ['ArrowLeft', 'ArrowRight'] : ['ArrowUp', 'ArrowDown']
    if (event.key !== grow && event.key !== shrink) return
    event.preventDefault()
    size += event.key === grow ? STEP : -STEP
  }
</script>

<!-- A separator that can be moved is a control, which Svelte does not know. -->
<!-- svelte-ignore a11y_no_noninteractive_tabindex, a11y_no_noninteractive_element_interactions -->
<div
  class={orientation}
  role="separator"
  tabindex="0"
  aria-label={label}
  aria-orientation={orientation}
  aria-valuenow={Math.round(size)}
  aria-valuemin={min}
  aria-valuemax={Math.max(min, Math.round(max))}
  {onkeydown}
  ondblclick={onreset}
  onpointerdown={(event) => {
    event.preventDefault()
    event.currentTarget.setPointerCapture(event.pointerId)
    from = { at: at(event), size }
  }}
  onpointermove={(event) => {
    if (from) size = from.size + from.at - at(event)
  }}
  onpointerup={() => (from = undefined)}
  onpointercancel={() => (from = undefined)}
></div>

<style>
  div {
    position: relative;
    z-index: 2;
    flex: none;
    background: var(--line);
    touch-action: none;
  }

  /* Easier to hit than a line. */
  div::after {
    position: absolute;
    inset: 0;
    content: '';
  }

  .vertical {
    width: 1px;
    cursor: col-resize;
  }

  .vertical::after {
    inset: 0 -4px;
  }

  .horizontal {
    height: 1px;
    cursor: row-resize;
  }

  .horizontal::after {
    inset: -4px 0;
  }

  div:hover,
  div:active,
  div:focus-visible {
    outline: none;
    background: var(--accent);
  }
</style>
