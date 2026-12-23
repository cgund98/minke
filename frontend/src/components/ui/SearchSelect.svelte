<script module lang="ts">
  import type { IconName } from './Icon.svelte'

  export interface Option {
    value: string
    icon?: IconName
    note?: string
  }
</script>

<script lang="ts">
  import { Command, Popover } from 'bits-ui'
  import Icon from './Icon.svelte'

  interface Props {
    label: string
    value: string
    /** Shown while there is no value. */
    placeholder?: string
    /** Names the search field. */
    search: string
    width: number
    /** The options that match what was typed, in lower case. */
    find: (text: string) => { heading?: string; items: Option[] }
    onpick: (value: string) => void
    /** A last row that does something else. */
    extra?: { label: string; icon: IconName; run: () => void }
    open?: boolean
  }

  let {
    label,
    value,
    placeholder = '',
    search,
    width,
    find,
    onpick,
    extra,
    open = $bindable(false)
  }: Props = $props()

  let text = $state('')
  const typed = $derived(text.trim().toLowerCase())
  const found = $derived(find(typed))

  function show(next: boolean) {
    text = '' // The next search starts empty.
    open = next
  }

  function choose(run: () => void) {
    show(false)
    run()
  }
</script>

<Popover.Root bind:open={() => open, show}>
  <Popover.Trigger class="trigger" aria-label="{label}: {value || placeholder}">
    {value || placeholder}
    <Icon name="down" size={12} />
  </Popover.Trigger>
  <Popover.Portal>
    <Popover.Content
      class="popover"
      style="width: {width}px"
      align="start"
      sideOffset={4}
      collisionPadding={8}
      aria-label={label}
    >
      <Command.Root shouldFilter={false} loop {value} label={search}>
        <div class="field">
          <Command.Input class="search-field" placeholder={search} bind:value={text} />
        </div>
        <Command.List>
          <Command.Viewport style="max-height: 290px; overflow-y: auto">
            {#if !found.items.length && typed}<p>No matches</p>{/if}
            {#if found.items.length}
              <Command.Group>
                {#if found.heading}
                  <Command.GroupHeading class="group">{found.heading}</Command.GroupHeading>
                {/if}
                <Command.GroupItems>
                  {#each found.items as item (item.value)}
                    <Command.Item
                      class="item"
                      value={item.value}
                      onSelect={() => choose(() => onpick(item.value))}
                    >
                      {#if item.icon}<Icon name={item.icon} size={15} />{/if}
                      <span>{item.value}</span>
                      {#if item.note}<small>{item.note}</small>{/if}
                      {#if item.value === value}<Icon name="check" size={14} />{/if}
                    </Command.Item>
                  {/each}
                </Command.GroupItems>
              </Command.Group>
            {/if}
            {#if extra}
              {#if found.items.length || typed}<div class="separator"></div>{/if}
              <Command.Item
                class="item"
                value="extra: {extra.label}"
                onSelect={() => choose(extra.run)}
              >
                <Icon name={extra.icon} size={15} />
                <span>{extra.label}</span>
              </Command.Item>
            {/if}
          </Command.Viewport>
        </Command.List>
      </Command.Root>
    </Popover.Content>
  </Popover.Portal>
</Popover.Root>

<style>
  /* Reaches the edges of the popover, past its padding. */
  .field {
    margin: -5px -5px 5px;
    border-bottom: 1px solid var(--line);
  }

  p {
    margin: 0;
    padding: 6px 9px 8px;
    color: var(--muted);
  }
</style>
