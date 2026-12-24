<script lang="ts">
  import type { Snippet } from 'svelte'
  import Divider from '../../components/ui/Divider.svelte'
  import IconButton from '../../components/ui/IconButton.svelte'
  import {
    PANE_MIN,
    SIDE_MIN,
    type Pane,
    type Sidebar,
    type SidebarSize,
    type WindowId
  } from '../../state/sidebar.svelte'
  import { focusTab } from './focus'
  import PaneView from './PaneView.svelte'
  import { titleOf, type Offer } from './windows'

  interface Props {
    sidebar: Sidebar
    /** The windows that the session has. */
    offers: Offer[]
    /** Shows what is in a window. */
    view: Snippet<[WindowId]>
    size: SidebarSize
    onclose: () => void
  }

  let { sidebar, offers, view, size, onclose }: Props = $props()

  const split = $derived(sidebar.bottom.tabs.length > 0)
  /** The tab being dragged. */
  let dragged = $state<WindowId>()

  function move(id: WindowId, to: Pane, before?: WindowId) {
    sidebar.move(id, to, before)
    void focusTab(id)
  }
</script>

<aside aria-label="Sidebar">
  {#if !size.fills}
    <Divider
      label="Sidebar width"
      orientation="vertical"
      bind:size={size.width}
      min={SIDE_MIN}
      max={size.widthMax}
      onreset={() => size.resetWidth()}
    />
  {/if}
  <div class="stack">
    <PaneView
      {sidebar}
      {offers}
      {view}
      pane={sidebar.top}
      label="Windows"
      main
      bind:dragged
      onmove={move}
      onempty={onclose}
      onsplit={split || sidebar.top.tabs.length < 2 ? undefined : (id) => move(id, sidebar.bottom)}
    >
      {#snippet controls()}
        {const active = $derived(sidebar.top.active)}
        {#if active && sidebar.top.tabs.length > 1}
          <IconButton
            icon="split"
            label="Move {titleOf(active)} below"
            onclick={() => move(active, sidebar.bottom)}
          />
        {/if}
        {#if !size.cramped}
          <IconButton
            icon={size.filled ? 'shrink' : 'expand'}
            label={size.filled ? 'Shrink' : 'Fill the window'}
            onclick={() => (size.filled = !size.filled)}
          />
        {/if}
        <IconButton icon="panel" label="Hide sidebar" aria-expanded="true" onclick={onclose} />
      {/snippet}
    </PaneView>
    {#if split}
      <Divider
        label="Height of the lower pane"
        orientation="horizontal"
        bind:size={size.height}
        min={PANE_MIN}
        max={size.heightMax}
        onreset={() => size.resetHeight()}
      />
      <div class="bottom" style:height="{size.height}px">
        <PaneView
          {sidebar}
          {offers}
          {view}
          pane={sidebar.bottom}
          label="Windows below"
          bind:dragged
          onmove={move}
          onempty={onclose}
        >
          {#snippet controls()}
            {const active = $derived(sidebar.bottom.active)}
            {#if active}
              <IconButton
                icon="up"
                label="Move {titleOf(active)} above"
                onclick={() => move(active, sidebar.top)}
              />
            {/if}
          {/snippet}
        </PaneView>
      </div>
    {/if}
  </div>
</aside>

<style>
  aside {
    display: flex;
    min-width: 0;
    min-height: 0;
    background: var(--bg);
    font-size: 13px;
    line-height: 20px;
  }

  .stack {
    display: flex;
    flex: 1;
    flex-direction: column;
    min-width: 0;
  }

  .bottom {
    display: flex;
    flex: none;
    flex-direction: column;
    min-height: 0;
  }
</style>
