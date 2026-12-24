<script module lang="ts">
  export const commitMenuId = (sha: string): string => `commit-menu-${sha}`

  /** Lines between groups. A group without items is left out. */
  export type Choices = { label: string; danger?: boolean; run: () => void }[][]
</script>

<script lang="ts">
  import { DropdownMenu } from 'bits-ui'
  import Icon from '../../components/ui/Icon.svelte'

  /** Everything that can be done with one commit. */
  let { sha, subject, choices }: { sha: string; subject: string; choices: Choices } = $props()

  const groups = $derived(choices.filter((group) => group.length))
  /** What was picked decides where the focus goes. */
  let isPicked = false
</script>

<DropdownMenu.Root>
  <DropdownMenu.Trigger id={commitMenuId(sha)} class="more" aria-label="Change {subject}">
    <Icon name="more" size={14} />
  </DropdownMenu.Trigger>
  <DropdownMenu.Portal>
    <DropdownMenu.Content
      class="popover"
      style="width: 210px"
      align="end"
      sideOffset={4}
      onCloseAutoFocus={(event) => {
        if (isPicked) event.preventDefault()
        isPicked = false
      }}
    >
      {#each groups as group, index (index)}
        {#if index}<DropdownMenu.Separator class="separator" />{/if}
        {#each group as { label, danger, run } (label)}
          <DropdownMenu.Item
            class={['item', { danger }]}
            onSelect={() => {
              isPicked = true
              run()
            }}
          >
            {label}
          </DropdownMenu.Item>
        {/each}
      {/each}
    </DropdownMenu.Content>
  </DropdownMenu.Portal>
</DropdownMenu.Root>

<style>
  :global(.more[data-dropdown-menu-trigger]) {
    display: grid;
    flex: none;
    place-items: center;
    width: 24px;
    height: 20px;
    border-radius: 5px;
    color: var(--soft);
  }

  :global(.more[data-dropdown-menu-trigger]:is(:hover, [data-state='open'])) {
    background: var(--veil);
    color: var(--text);
  }
</style>
