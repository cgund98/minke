<script lang="ts">
  import type { HTMLImgAttributes } from 'svelte/elements'

  /** A picture that is in memory. Its address is given back when it leaves the page. */
  interface Props extends HTMLImgAttributes {
    content: Blob
  }

  let { content, alt, ...rest }: Props = $props()

  let src = $state<string>()
  $effect(() => {
    const url = URL.createObjectURL(content)
    src = url
    return () => URL.revokeObjectURL(url)
  })
</script>

{#if src}<img {src} {alt} {...rest} />{/if}

<style>
  img {
    display: block;
    width: 100%;
    height: 100%;
    object-fit: cover;
    object-position: top;
  }
</style>
