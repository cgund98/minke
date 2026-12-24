<script lang="ts">
  import { tick } from 'svelte'
  import Icon from '../../components/ui/Icon.svelte'
  import LazyPicture from '../../components/ui/LazyPicture.svelte'
  import type { PictureAnswer } from '../../components/ui/picture-loading'
  import type { Attachment } from '../../state/types'

  /** The files of a message: pictures in place, and the others by name. */
  interface Props {
    files: Attachment[]
    load: (id: string) => Promise<PictureAnswer>
    /** Opens a file. */
    onopen?: (file: Attachment) => void
  }

  let { files, load, onopen }: Props = $props()

  /** More pictures than this end in a tile that shows the rest. */
  const MOST = 6

  let all = $state(false)
  let first = $state<HTMLElement>()

  const pictures = $derived(files.filter(({ isImage }) => isImage))
  const others = $derived(files.filter(({ isImage }) => !isImage))
  const folds = $derived(!all && pictures.length > MOST)
  const shown = $derived(folds ? pictures.slice(0, MOST) : pictures)
  const rest = $derived(pictures.length - MOST + 1)

  async function unfold() {
    all = true
    await tick()
    first?.focus()
  }
</script>

{#snippet show(file: Attachment, height?: number, opens = true)}
  <LazyPicture
    {...file}
    {load}
    {height}
    size={file.width && file.height ? { width: file.width, height: file.height } : undefined}
    onopen={opens && onopen ? () => onopen(file) : undefined}
  />
{/snippet}

{#if pictures.length}
  <ul class={['pictures', { one: pictures.length === 1, two: pictures.length === 2 }]}>
    {#each shown as picture, index (picture.id)}
      {#if folds && index === MOST - 1}
        <li>
          <button
            type="button"
            class="more"
            aria-label="Show {rest} more pictures"
            onclick={unfold}
          >
            {@render show(picture, undefined, false)}<span>+{rest}</span>
          </button>
        </li>
      {:else if index === MOST - 1}
        <!-- Takes the focus of the button that was here. -->
        <li tabindex="-1" bind:this={first}>{@render show(picture)}</li>
      {:else}
        <li>{@render show(picture, pictures.length === 1 ? 200 : undefined)}</li>
      {/if}
    {/each}
  </ul>
{/if}
{#if others.length}
  <ul class="others">
    {#each others as file (file.id)}
      <li>
        <svelte:element
          this={onopen ? 'button' : 'div'}
          type={onopen ? 'button' : undefined}
          role={onopen ? 'button' : undefined}
          class="chip"
          title={file.name}
          onclick={onopen && (() => onopen(file))}
        >
          <Icon name="file" size={14} /><span>{file.name}</span>
        </svelte:element>
      </li>
    {/each}
  </ul>
{/if}

<style>
  ul {
    margin: 0;
    padding: 0;
    list-style: none;
  }

  .pictures {
    display: grid;
    grid-template-columns: repeat(3, minmax(0, 1fr));
    gap: 8px;
    width: 100%;
  }

  .two {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }

  .one {
    grid-template-columns: minmax(0, 1fr);
    justify-items: end;
  }

  .one li {
    display: grid;
    justify-items: end;
    width: 100%;
  }

  .more {
    position: relative;
    display: block;
    width: 100%;
    border-radius: 9px;
  }

  .more > span {
    position: absolute;
    display: grid;
    place-items: center;
    border-radius: inherit;
    background: color-mix(in srgb, var(--bg) 78%, transparent);
    font-size: 16px;
    font-weight: 550;
    inset: 0;
  }

  .more:hover > span {
    background: color-mix(in srgb, var(--bg) 66%, transparent);
  }

  .others {
    display: flex;
    flex-wrap: wrap;
    justify-content: flex-end;
    gap: 6px;
  }

  .chip {
    display: flex;
    align-items: center;
    gap: 7px;
    max-width: 270px;
    height: 30px;
    padding: 0 11px 0 9px;
    border: 1px solid var(--line);
    border-radius: 8px;
    color: var(--soft);
    font-size: 13px;
  }

  button.chip:hover {
    background: var(--hover);
    color: var(--text);
  }

  .chip span {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
</style>
