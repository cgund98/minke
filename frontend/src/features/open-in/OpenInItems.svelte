<script lang="ts">
  import { DropdownMenu } from 'bits-ui'
  import { APP_NAMES, type AppId } from '../../state/installed-apps.svelte'

  /** The part of a menu that opens something in another app. */
  let { apps, onopen }: { apps: readonly AppId[]; onopen: (app: AppId) => void } = $props()
</script>

{#if apps.length}
  <DropdownMenu.Group>
    <DropdownMenu.GroupHeading class="group">Open in</DropdownMenu.GroupHeading>
    {#each apps as app (app)}
      <DropdownMenu.Item class="item" onSelect={() => onopen(app)}>
        {APP_NAMES[app]}
      </DropdownMenu.Item>
    {/each}
  </DropdownMenu.Group>
  <DropdownMenu.Separator class="separator" />
{/if}
