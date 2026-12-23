<script lang="ts">
  import { Collapsible } from 'bits-ui'
  import type { Snippet } from 'svelte'
  import Icon from '../../components/ui/Icon.svelte'
  import type { Sidebar } from '../../state/sidebar.svelte'

  interface Props {
    sidebar: Sidebar
    /** Under this name the session remembers that it is open. */
    id: string
    title: string
    /** What is inside, in one line. */
    note: string
    children: Snippet
  }

  let { sidebar, id, title, note, children }: Props = $props()

  const key = $derived(`fold:${id}`)
</script>

<Collapsible.Root bind:open={() => sidebar.toggled.has(key), () => sidebar.toggle(key)}>
  <Collapsible.Trigger>
    {#snippet child({ props })}
      <button {...props}>
        <Icon name="right" size={12} />{title}<span>{note}</span>
      </button>
    {/snippet}
  </Collapsible.Trigger>
  <Collapsible.Content>
    <div>{@render children()}</div>
  </Collapsible.Content>
</Collapsible.Root>

<style>
  button {
    display: flex;
    align-items: center;
    gap: 8px;
    width: calc(100% + 16px);
    height: 34px;
    margin: 0 -8px;
    padding: 0 8px;
    border-radius: 6px;
    white-space: nowrap;
  }

  button:hover {
    background: var(--hover);
  }

  button :global(svg) {
    color: var(--muted);
    transition: transform 0.12s;
  }

  button[aria-expanded='true'] :global(svg) {
    transform: rotate(90deg);
  }

  span {
    min-width: 0;
    margin-left: auto;
    overflow: hidden;
    color: var(--muted);
    font-size: 12px;
    text-overflow: ellipsis;
  }

  button[aria-expanded='true'] span {
    visibility: hidden;
  }

  div {
    padding: 2px 0 12px 20px;
  }
</style>
