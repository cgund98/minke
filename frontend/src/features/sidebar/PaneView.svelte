<script lang="ts">
  import { DropdownMenu, Tabs } from 'bits-ui'
  import type { Snippet } from 'svelte'
  import Icon from '../../components/ui/Icon.svelte'
  import IconButton from '../../components/ui/IconButton.svelte'
  import {
    isFile,
    isTerminal,
    pathOf,
    type Pane,
    type Sidebar,
    type WindowId
  } from '../../state/sidebar.svelte'
  import { focusTab, tabId } from './focus'
  import Launcher from './Launcher.svelte'
  import { iconOf, titleOf, type Offer } from './windows'

  interface Props {
    sidebar: Sidebar
    offers: Offer[]
    /** Shows what is in a window. */
    view: Snippet<[WindowId]>
    pane: Pane
    label: string
    /** The upper pane, whose tabs are part of the window's top bar. */
    main?: boolean
    dragged: WindowId | undefined
    /** Puts a tab in a pane, before another tab or last. */
    onmove: (id: WindowId, to: Pane, before?: WindowId) => void
    /** Set when a tab can be dropped on the lower half to split the sidebar. */
    onsplit?: (id: WindowId) => void
    /** The last tab of the sidebar was closed. */
    onempty: () => void
    controls: Snippet
  }

  let {
    sidebar,
    offers,
    view,
    pane,
    label,
    main = false,
    dragged = $bindable(),
    onmove,
    onsplit,
    onempty,
    controls
  }: Props = $props()

  const closed = $derived(
    // Of terminals there can be several.
    offers.filter(({ id }) => id === 'terminal' || !pane.tabs.includes(id))
  )

  let strip = $state<HTMLElement>()
  let width = $state(0)
  /** Where a dragged tab would go: before a tab, at the end, or in a new lower pane. */
  let drop = $state<WindowId | 'end' | 'below'>()

  // When the names do not fit, tabs behind the front one shrink to their icon.
  $effect(() => {
    void [width, pane.tabs, pane.active]
    if (!strip) return
    strip.removeAttribute('data-tight')
    if (strip.scrollWidth > strip.clientWidth) strip.setAttribute('data-tight', '')
    if (pane.active)
      document
        .getElementById(tabId(pane.active))
        ?.scrollIntoView?.({ inline: 'nearest', block: 'nearest' })
  })

  /** Chosen in the menu, which keeps the focus until it has closed. */
  let chosen: WindowId | undefined

  function enter(id: WindowId) {
    void focusTab(id)
    if (isTerminal(id)) sidebar.entering = id
  }

  function close(id: WindowId) {
    sidebar.close(id)
    const next = pane.active ?? sidebar.top.active
    if (next) void focusTab(next)
    else onempty()
  }

  // Runs before the arrow keys of Bits UI, which skip a handled key.
  function onkeydown(event: KeyboardEvent, id: WindowId) {
    if (event.key === 'Delete' || event.key === 'Backspace') close(id)
    else if (event.altKey && (event.key === 'ArrowLeft' || event.key === 'ArrowRight')) {
      pane.shift(id, event.key === 'ArrowLeft' ? -1 : 1)
      void focusTab(id)
    } else return
    event.preventDefault()
  }

  function isLow({ currentTarget, clientY }: DragEvent & { currentTarget: HTMLElement }) {
    const box = currentTarget.getBoundingClientRect()
    return clientY > box.top + box.height / 2
  }

  function over(event: DragEvent, place: typeof drop) {
    if (!dragged) return
    event.preventDefault()
    drop = place
  }

  function put(event: DragEvent) {
    if (!dragged || !drop) return
    event.preventDefault()
    const id = dragged
    if (drop === 'below') onsplit?.(id)
    else if (drop !== id) onmove(id, pane, drop === 'end' ? undefined : drop)
    drop = dragged = undefined
  }
</script>

<Tabs.Root
  value={pane.active ?? ''}
  onValueChange={(id) => (pane.active = id as WindowId)}
  class="sidebar-pane"
>
  <div class={['row', { main }]} data-tauri-drag-region={main || undefined}>
    <div class="strip" bind:this={strip} bind:clientWidth={width}>
      {#if pane.tabs.length}
        <Tabs.List aria-label={label}>
          {#snippet child({ props })}
            <div {...props} class="tabs">
              {#each pane.tabs as id (id)}
                <!-- The tab inside is the control. This only takes the mouse. -->
                <!-- svelte-ignore a11y_no_static_element_interactions -->
                <div
                  class={['tab', { active: id === pane.active, drop: drop === id }]}
                  draggable="true"
                  ondragstart={(event) => {
                    dragged = id
                    event.dataTransfer?.setData('text/plain', titleOf(id))
                  }}
                  ondragend={() => (drop = dragged = undefined)}
                  ondragover={(event) => over(event, id)}
                  ondragleave={() => (drop = undefined)}
                  ondrop={put}
                  onauxclick={(event) => {
                    if (event.button === 1) close(id)
                  }}
                >
                  <Tabs.Trigger
                    value={id}
                    id={tabId(id)}
                    title={isFile(id) ? pathOf(id) : titleOf(id)}
                    onkeydown={(event) => onkeydown(event, id)}
                    onclick={(event) => {
                      // Not from the keyboard, which goes on along the tabs.
                      if (event.detail && isTerminal(id)) sidebar.entering = id
                    }}
                  >
                    {#snippet child({ props })}
                      <button {...props} class="name" aria-label={titleOf(id)}>
                        <Icon name={iconOf(id)} /><span>{titleOf(id)}</span>
                      </button>
                    {/snippet}
                  </Tabs.Trigger>
                  <!-- From the keyboard, Delete on the tab does the same. -->
                  <button
                    type="button"
                    class="close"
                    tabindex="-1"
                    aria-label="Close {titleOf(id)}"
                    onclick={() => close(id)}
                  >
                    <Icon name="close" size={12} />
                  </button>
                </div>
              {/each}
            </div>
          {/snippet}
        </Tabs.List>
      {/if}
      <div
        class={['add', { drop: drop === 'end' }]}
        role="presentation"
        ondragover={(event) => over(event, 'end')}
        ondragleave={() => (drop = undefined)}
        ondrop={put}
      >
        <DropdownMenu.Root>
          <DropdownMenu.Trigger>
            {#snippet child({ props })}
              <IconButton {...props} icon="plus" label="Open a window" />
            {/snippet}
          </DropdownMenu.Trigger>
          <DropdownMenu.Portal>
            <DropdownMenu.Content
              class="popover"
              style="width: 200px"
              align="start"
              sideOffset={4}
              collisionPadding={8}
              onCloseAutoFocus={(event) => {
                if (!chosen) return
                event.preventDefault()
                enter(chosen)
                chosen = undefined
              }}
            >
              {#each closed as { id } (id)}
                <DropdownMenu.Item
                  class="item"
                  onSelect={() => (chosen = sidebar.showTool(id, pane))}
                >
                  <Icon name={iconOf(id)} /><span>{titleOf(id)}</span>
                </DropdownMenu.Item>
              {/each}
            </DropdownMenu.Content>
          </DropdownMenu.Portal>
        </DropdownMenu.Root>
      </div>
    </div>
    {@render controls()}
  </div>

  <div
    class={['body', { below: drop === 'below' }]}
    role="presentation"
    ondragover={(event) => {
      if (onsplit && isLow(event)) over(event, 'below')
      else drop = undefined
    }}
    ondragleave={() => (drop = undefined)}
    ondrop={put}
  >
    {#if pane.active}
      {#key pane.active}
        <Tabs.Content value={pane.active} class="sidebar-window" tabindex={-1}>
          {@render view(pane.active)}
        </Tabs.Content>
      {/key}
    {:else}
      <Launcher {offers} onopen={(id) => enter(sidebar.showTool(id, pane))} />
    {/if}
  </div>
</Tabs.Root>

<style>
  :global(.sidebar-pane) {
    display: flex;
    flex: 1;
    flex-direction: column;
    min-width: 0;
    min-height: 0;
  }

  :global(.sidebar-window) {
    display: flex;
    flex-direction: column;
    height: 100%;
    min-height: 0;
    container: window / inline-size;
  }

  .row {
    display: flex;
    flex: none;
    align-items: center;
    gap: 4px;
    height: 40px;
    padding: 0 8px;
    border-bottom: 1px solid var(--line);
    background: var(--bar);
  }

  .main {
    height: 48px;
    padding-right: 12px;
  }

  .strip,
  .tabs {
    display: flex;
    align-items: center;
    gap: 2px;
  }

  .strip {
    flex: 1;
    min-width: 0;
    overflow-x: auto;
    scrollbar-width: none;
  }

  .tab {
    position: relative;
    display: flex;
    flex: none;
    align-items: center;
    border-radius: 6px;
    color: var(--muted);
  }

  .tab:hover {
    background: var(--hover);
    color: var(--text);
  }

  .active,
  .active:hover {
    background: var(--selected);
    color: var(--text);
  }

  .name {
    display: flex;
    align-items: center;
    gap: 7px;
    height: 28px;
    padding: 0 9px;
    border-radius: 6px;
  }

  .name:focus-visible {
    outline-offset: -2px;
  }

  .active .name {
    padding-right: 28px;
  }

  .name span {
    max-width: 160px;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .close {
    position: absolute;
    right: 5px;
    display: grid;
    place-items: center;
    width: 20px;
    height: 20px;
    border-radius: 5px;
    background: var(--hover);
    opacity: 0;
  }

  .active .close {
    background: none;
  }

  .tab:hover .close,
  .active .close {
    opacity: 1;
  }

  .tab .close:hover {
    background: var(--active);
  }

  .strip:global([data-tight]) .tab:not(.active) :is(span, .close) {
    display: none;
  }

  .drop {
    box-shadow: inset 2px 0 0 var(--accent);
  }

  .body {
    position: relative;
    flex: 1;
    min-height: 0;
  }

  .below::after {
    position: absolute;
    z-index: 3;
    inset: 50% 0 0;
    border-top: 2px solid var(--accent);
    background: var(--veil);
    content: '';
    pointer-events: none;
  }
</style>
