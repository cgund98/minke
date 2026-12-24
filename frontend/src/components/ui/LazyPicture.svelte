<script lang="ts">
  import { untrack } from 'svelte'
  import BlobImage from './BlobImage.svelte'
  import { keepTrying, NOT_LOADED, sameOr, scrollerOf, type PictureAnswer } from './picture-loading'

  /** A picture in a chat. It is fetched once it is nearly in sight. */
  interface Props {
    id: string
    name: string
    /** What it shows, for people who cannot see it. */
    label?: string
    load: (id: string) => Promise<PictureAnswer>
    /** The picture, when nothing has to be fetched. */
    content?: Blob
    /** In pixels. Keeps the room free for it. */
    size?: { width: number; height: number }
    /** Shows it whole, up to this height, instead of cropped to a tile. */
    height?: number
    /** Its name stands beside it already. */
    named?: boolean
    /** It may still be made. When that is over, one that was missing is fetched again. */
    waits?: boolean
    /** It may be changed. When that is over, it is fetched again. */
    changing?: boolean
    onopen?: () => void
  }

  let {
    id,
    name,
    label = name,
    load,
    content,
    size: stored,
    height,
    named = false,
    waits = false,
    changing = false,
    onopen
  }: Props = $props()

  let box = $state<HTMLElement>()
  let found = $state.raw<Blob | string>()
  /** Which picture `found` is. */
  let foundId: string | undefined
  /** As the browser shows it: a photo may be stored sideways. */
  let drawn = $state.raw<{ width: number; height: number }>()

  const gone = $derived(!waits && typeof found === 'string' ? found : '')
  const size = $derived(drawn ?? stored ?? { width: 1600, height: 1000 })
  /** Room for the picture before it is there, so that nothing moves when it comes. */
  const width = $derived(
    height ? Math.min(size.width, (size.width / size.height) * Math.min(height, size.height)) : 0
  )

  // A chat makes new messages for every piece that Claude writes. These stay the same, and so the
  // picture is not fetched each time.
  const sameId = $derived(id)
  const sameContent = $derived(content)
  const mayChange = $derived(waits || changing)
  $effect(() => {
    const isLater = mayChange
    const wanted = sameId
    if (sameContent) {
      found = sameContent
      return
    }
    const known = foundId === wanted ? untrack(() => found) : undefined
    if (isLater && known instanceof Blob) return
    let stop = () => {}
    const observer = new IntersectionObserver(
      ([entry]) => {
        if (!entry?.isIntersecting) return
        observer.disconnect()
        stop = keepTrying(
          async () => sameOr(known, await load(wanted)),
          (answer) => {
            if (answer || !(known instanceof Blob)) found = answer ?? NOT_LOADED
            foundId = wanted
            return answer !== undefined
          }
        )
      },
      { root: scrollerOf(box!), rootMargin: '600px' }
    )
    observer.observe(box!)
    return () => {
      stop()
      observer.disconnect()
    }
  })
</script>

<svelte:element
  this={onopen ? 'button' : 'div'}
  type={onopen ? 'button' : undefined}
  role={onopen ? 'button' : undefined}
  aria-label={onopen ? label : undefined}
  class={['box', { whole: height, gone }]}
  style:width={height ? `${width}px` : undefined}
  style:aspect-ratio={height ? `${size.width} / ${size.height}` : undefined}
  title={name}
  onclick={onopen}
  bind:this={box}
>
  {#if gone}
    <span class="why">
      {gone}{#if !named}<span>{name}</span>{/if}
    </span>
  {:else if found instanceof Blob}
    <BlobImage
      content={found}
      alt={label}
      onload={({ currentTarget }) => {
        const { naturalWidth, naturalHeight } = currentTarget as HTMLImageElement
        if (naturalWidth) drawn = { width: naturalWidth, height: naturalHeight }
      }}
      onerror={() => (found = 'Cannot be shown')}
    />
  {/if}
</svelte:element>

<style>
  .box {
    position: relative;
    display: block;
    width: 100%;
    aspect-ratio: 16 / 10;
    overflow: hidden;
    border-radius: 9px;
    background: var(--strip);
  }

  .whole {
    max-width: 100%;
  }

  .box::after {
    position: absolute;
    border: 1px solid var(--line);
    border-radius: inherit;
    content: '';
    inset: 0;
  }

  button.box:hover::after {
    border-color: var(--outline);
  }

  .gone {
    display: grid;
    place-items: center;
    min-width: 160px;
    min-height: 60px;
    background: none;
  }

  .gone::after {
    border: 1px dashed var(--outline);
  }

  .why {
    max-width: 100%;
    padding: 0 10px;
    overflow: hidden;
    color: var(--muted);
    font-size: 12.5px;
    text-align: center;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .why span {
    display: block;
    overflow: hidden;
    text-overflow: ellipsis;
  }
</style>
