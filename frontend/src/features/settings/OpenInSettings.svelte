<script lang="ts">
  import { Switch } from 'bits-ui'
  import { onMount } from 'svelte'
  import { canOpenApps } from '../../infra/shell'
  import { APP_NAMES, installedApps } from '../../state/installed-apps.svelte'

  /** Turns each app that is installed on or off, for the menus. */

  onMount(() => void installedApps.refresh())
</script>

{#if canOpenApps()}
  <ul>
    {#each installedApps.ids as app (app)}
      <li>
        <label for="open-in-{app}">{APP_NAMES[app]}</label>
        <Switch.Root
          id="open-in-{app}"
          class="switch"
          bind:checked={() => installedApps.isShown(app), (on) => installedApps.show(app, on)}
        >
          <Switch.Thumb />
        </Switch.Root>
      </li>
    {/each}
  </ul>
{:else}
  Desktop app only
{/if}

<style>
  ul {
    display: grid;
    gap: 8px;
    min-width: 160px;
    margin: 0;
    padding: 0;
    list-style: none;
  }

  li {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 16px;
    color: var(--text);
  }
</style>
