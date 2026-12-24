<script lang="ts">
  import { DropdownMenu } from 'bits-ui'
  import type { Snippet } from 'svelte'
  import IconButton from '../../components/ui/IconButton.svelte'
  import { canOpenApps, showInFinder } from '../../infra/shell'

  /** What can be done with a file, in the bar of its window. */
  interface Props {
    /** What Copy path copies. */
    path: string
    /** Where the file is on this computer, if it is there. */
    inFinder?: string
    /** Finder could not show the file. */
    onproblem?: (problem: string) => void
    /** Items above the others, and below them. */
    actions?: Snippet
    children?: Snippet
  }

  let { path, inFinder, onproblem, actions, children }: Props = $props()
</script>

<DropdownMenu.Root>
  <DropdownMenu.Trigger>
    {#snippet child({ props })}
      <IconButton {...props} icon="more" label="File actions" />
    {/snippet}
  </DropdownMenu.Trigger>
  <DropdownMenu.Portal>
    <DropdownMenu.Content class="popover" style="width: 210px" align="end" sideOffset={4}>
      {@render actions?.()}
      {#if inFinder && canOpenApps()}
        <DropdownMenu.Item
          class="item"
          onSelect={() =>
            void showInFinder(inFinder).catch((problem) => onproblem?.(String(problem)))}
        >
          Show in Finder
        </DropdownMenu.Item>
      {/if}
      <DropdownMenu.Item class="item" onSelect={() => navigator.clipboard.writeText(path)}>
        Copy path
      </DropdownMenu.Item>
      {@render children?.()}
    </DropdownMenu.Content>
  </DropdownMenu.Portal>
</DropdownMenu.Root>
