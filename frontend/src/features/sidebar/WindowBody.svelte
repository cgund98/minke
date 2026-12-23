<script lang="ts">
  import type { Snippet } from 'svelte'
  import type { Sidebar, WindowId } from '../../state/sidebar.svelte'

  interface Props {
    sidebar: Sidebar
    id: WindowId
    /** Names the part, so that the keyboard can scroll it. Leave it out when it holds controls. */
    label?: string
    element?: HTMLElement
    children: Snippet
  }

  let { sidebar, id, label, element = $bindable(), children }: Props = $props()

  // A window is gone while another covers it. Its place is not.
  function keepPlace(body: HTMLElement) {
    body.scrollTop = sidebar.scrolled.get(id) ?? 0
  }
</script>

<!-- svelte-ignore a11y_no_noninteractive_tabindex -->
<div
  role={label ? 'region' : undefined}
  aria-label={label}
  tabindex={label ? 0 : undefined}
  bind:this={element}
  {@attach keepPlace}
  onscroll={(event) => sidebar.scrolled.set(id, event.currentTarget.scrollTop)}
>
  {@render children()}
</div>

<style>
  div {
    flex: 1;
    min-width: 0;
    min-height: 0;
    overflow: hidden auto;
    scrollbar-color: var(--send) transparent;
    scrollbar-width: thin;
  }

  div:focus-visible {
    outline-offset: -2px;
  }
</style>
