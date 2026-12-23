<script lang="ts">
  import { Dialog, Tabs } from 'bits-ui'
  import IconButton from '../../components/ui/IconButton.svelte'
  import Select from '../../components/ui/Select.svelte'
  import { PALETTES, theme } from '../../state/theme.svelte'
  import { PROJECT_SECTIONS, SECTIONS, type Section } from './placeholders'

  interface Props {
    projects: string[]
    /** The version of the local API. */
    version: string
    onclose: () => void
  }

  let { projects, version, onclose }: Props = $props()

  let places = $state<HTMLElement>()
</script>

{#snippet section({ title, rows }: Section, headed: boolean)}
  <section>
    {#if headed}<h3>{title}</h3>{/if}
    <dl>
      {#if title === 'General'}
        <div class="row">
          <dt>Colors</dt>
          <dd class="control">
            <Select
              label="Colors"
              options={PALETTES}
              width={190}
              bind:value={() => theme.palette, (palette) => theme.use(palette)}
            />
          </dd>
        </div>
      {/if}
      {#each rows as { label, hint, value } (label)}
        <div class="row">
          <dt>
            {label}
            {#if hint}<small>{hint}</small>{/if}
          </dt>
          <dd>{value}</dd>
        </div>
      {/each}
    </dl>
  </section>
{/snippet}

<Dialog.Root open onOpenChange={(open) => !open && onclose()}>
  <Dialog.Portal>
    <Dialog.Overlay class="overlay" />
    <Dialog.Content
      class="dialog"
      style="width: 820px; height: 640px; padding: 0"
      onOpenAutoFocus={(event) => {
        event.preventDefault()
        places?.querySelector<HTMLElement>('[data-state="active"]')?.focus()
      }}
    >
      <Tabs.Root value="General" orientation="vertical">
        {#snippet child({ props })}
          <div {...props} class="box">
            <header>
              <Dialog.Title class="settings-title">Settings</Dialog.Title>
              <Dialog.Close>
                {#snippet child({ props })}
                  <IconButton {...props} icon="close" label="Close settings" />
                {/snippet}
              </Dialog.Close>
            </header>
            <Tabs.List aria-label="Settings">
              {#snippet child({ props })}
                <div {...props} class="places" bind:this={places}>
                  {#each SECTIONS as { title } (title)}
                    <Tabs.Trigger class="settings-place" value={title}>{title}</Tabs.Trigger>
                  {/each}
                  <div class="heading" role="presentation">Projects</div>
                  {#each projects as project (project)}
                    <Tabs.Trigger class="settings-place" value="project:{project}" title={project}>
                      {project}
                    </Tabs.Trigger>
                  {/each}
                </div>
              {/snippet}
            </Tabs.List>
            <div class="content">
              <p class="lead">Only Colors can be changed so far. The rest are placeholders.</p>
              {#each SECTIONS as each (each.title)}
                <Tabs.Content value={each.title}>
                  {@render section(each, false)}
                  {#if each.title === 'General'}
                    <p class="version">Connected to the local API, version {version}</p>
                  {/if}
                </Tabs.Content>
              {/each}
              {#each projects as project (project)}
                <Tabs.Content value="project:{project}">
                  {#each PROJECT_SECTIONS as each (each.title)}{@render section(each, true)}{/each}
                </Tabs.Content>
              {/each}
            </div>
          </div>
        {/snippet}
      </Tabs.Root>
    </Dialog.Content>
  </Dialog.Portal>
</Dialog.Root>

<style>
  .box {
    display: grid;
    grid-template: 48px minmax(0, 1fr) / 184px minmax(0, 1fr);
    height: 100%;
  }

  header {
    display: flex;
    grid-column: 1 / -1;
    align-items: center;
    justify-content: space-between;
    padding: 0 10px 0 20px;
    border-bottom: 1px solid var(--line);
  }

  header :global(.settings-title) {
    margin: 0;
    font-size: 14px;
    font-weight: 600;
  }

  .places {
    padding: 10px 8px;
    overflow-y: auto;
    border-right: 1px solid var(--line);
    scrollbar-color: var(--send) transparent;
    scrollbar-width: thin;
  }

  .places :global(.settings-place) {
    display: block;
    width: 100%;
    height: 30px;
    padding: 0 12px;
    overflow: hidden;
    border-radius: 6px;
    color: var(--soft);
    font-size: 13px;
    text-align: left;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .places :global(.settings-place:hover) {
    background: var(--hover);
    color: var(--text);
  }

  .places :global(.settings-place[data-state='active']) {
    background: var(--selected);
    color: var(--text);
  }

  .places :global(.settings-place:focus-visible) {
    outline-offset: -2px;
  }

  .heading {
    margin-top: 16px;
    padding: 0 12px;
    color: var(--muted);
    font-size: 12px;
    font-weight: 500;
    line-height: 28px;
  }

  .content {
    padding: 16px 24px 32px;
    overflow-y: auto;
    scrollbar-color: var(--send) transparent;
    scrollbar-width: thin;
  }

  .lead,
  .version {
    margin: 0 0 12px;
    color: var(--muted);
    font-size: 13px;
  }

  .version {
    margin-top: 24px;
  }

  section + section {
    margin-top: 32px;
  }

  h3 {
    margin: 0 0 4px;
    font-size: 15px;
    font-weight: 600;
  }

  dl,
  dd {
    margin: 0;
  }

  .row {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 28px;
    min-height: 48px;
    padding: 10px 0;
    font-size: 13.5px;
    line-height: 20px;
  }

  .row + .row {
    border-top: 1px solid var(--line);
  }

  .row small {
    display: block;
    max-width: 400px;
    color: var(--muted);
    font-size: 12.5px;
    line-height: 18px;
  }

  dd {
    flex: none;
    color: var(--muted);
    font-size: 13px;
  }

  /* Lines its text up with the values below. */
  .control {
    margin-right: -7px;
  }
</style>
