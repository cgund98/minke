<script lang="ts">
  import { Collapsible } from 'bits-ui'
  import type { Snippet } from 'svelte'
  import Dot from '../../components/ui/Dot.svelte'
  import Icon from '../../components/ui/Icon.svelte'
  import IconButton from '../../components/ui/IconButton.svelte'

  interface Props {
    project: string
    open: boolean
    /** Its most urgent mark, shown while the section is closed. */
    urgent?: 'needs' | 'working'
    onnew: () => void
    /** The rows, each in a li. */
    children: Snippet
  }

  let { project, open = $bindable(), urgent, onnew, children }: Props = $props()
</script>

<Collapsible.Root bind:open>
  {#snippet child({ props })}
    <section {...props} aria-label={project}>
      <div class="head">
        <h2>
          <Collapsible.Trigger>
            {#snippet child({ props })}
              <button {...props} class="toggle">
                <span class="label">{project}</span>
                <Icon name="down" size={12} />
                {#if !open && urgent}
                  <span class="mark"><Dot kind={urgent} /></span>
                  <span class="sr">{urgent === 'needs' ? 'Needs you' : 'Working'}</span>
                {/if}
              </button>
            {/snippet}
          </Collapsible.Trigger>
        </h2>
        <div class="new">
          <IconButton icon="plus" size={14} label="New session in {project}" onclick={onnew} />
        </div>
      </div>
      <Collapsible.Content>
        <ul>{@render children()}</ul>
      </Collapsible.Content>
    </section>
  {/snippet}
</Collapsible.Root>

<style>
  section + :global(section) {
    margin-top: 20px;
  }

  .head {
    position: relative;
    height: 28px;
  }

  h2 {
    margin: 0;
    color: var(--muted);
    font-size: 12px;
    font-weight: 500;
  }

  .toggle {
    display: flex;
    align-items: center;
    gap: 5px;
    width: 100%;
    height: 28px;
    padding: 0 34px 0 10px;
    border-radius: 6px;
    text-align: left;
  }

  .head:hover .toggle {
    background: var(--hover);
    color: var(--text);
  }

  .toggle:focus-visible {
    outline-offset: -2px;
  }

  .label {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .toggle :global(svg) {
    opacity: 0;
    transition: transform 0.12s;
  }

  .toggle[aria-expanded='false'] :global(svg) {
    transform: rotate(-90deg);
  }

  .toggle[aria-expanded='false'] :global(svg),
  .toggle:hover :global(svg),
  .toggle:focus-visible :global(svg) {
    opacity: 1;
  }

  /* The mark gives way to the button on hover. */
  .mark {
    position: absolute;
    top: 0;
    right: 10px;
    display: grid;
    place-items: center;
    width: 14px;
    height: 28px;
  }

  .new {
    position: absolute;
    top: 0;
    right: 3px;
    opacity: 0;
  }

  section:hover .new,
  .new:focus-within {
    opacity: 1;
  }

  section:hover .mark,
  .head:has(.new:focus-within) .mark {
    opacity: 0;
  }

  ul {
    margin: 0;
    padding: 0;
    list-style: none;
  }
</style>
