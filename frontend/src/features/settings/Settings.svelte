<script lang="ts">
  import { AlertDialog, Dialog, Tabs } from 'bits-ui'
  import { onMount } from 'svelte'
  import { SvelteMap } from 'svelte/reactivity'
  import Button from '../../components/ui/Button.svelte'
  import IconButton from '../../components/ui/IconButton.svelte'
  import Select from '../../components/ui/Select.svelte'
  import { PALETTES, theme } from '../../state/theme.svelte'
  import type { Workspace } from '../../state/workspace.svelte'
  import { PROJECT_SECTIONS, SECTIONS, type Section } from './placeholders'
  import OpenInSettings from './OpenInSettings.svelte'
  import { SandboxForm } from './sandbox-form.svelte'
  import SandboxSettings from './SandboxSettings.svelte'

  interface Props {
    workspace: Workspace
    /** The version of the local API. */
    version: string
    /** Where to open. Empty is the first place. */
    at?: string
    onclose: () => void
  }

  let { workspace, version, at = '', onclose }: Props = $props()

  const projects = $derived(workspace.projects)

  let places = $state<HTMLElement>()
  let place = $state('General')
  let leaving = $state(false)

  /** Of the places that were looked at. What is typed stays while another place shows. */
  const forms = new SvelteMap<string, SandboxForm>()

  function go(next: string) {
    place = next
    const project = next.startsWith('project:') ? next.slice('project:'.length) : undefined
    if (workspace.isSample || (project === undefined && next !== 'Sandbox' && next !== 'General'))
      return
    // General and Sandbox are two views of the user's defaults: one form, so that nothing is lost.
    const key = next === 'General' ? 'Sandbox' : next
    const form = forms.get(key) ?? new SandboxForm(workspace, project)
    forms.set(key, form)
    // Again, too: the defaults may be others by now.
    if (!form.isChanged) void form.load()
  }

  onMount(() => {
    if (SECTIONS.some(({ title }) => title === at)) go(at)
  })

  function close() {
    if ([...forms.values()].some((form) => form.isChanged)) leaving = true
    else onclose()
  }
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
        <div class="row">
          <dt>
            Open files in
            <small>The apps that the menus of sessions and files offer.</small>
          </dt>
          <dd><OpenInSettings /></dd>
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

<Dialog.Root bind:open={() => true, (open) => !open && close()}>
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
      <Tabs.Root bind:value={() => place, go} orientation="vertical">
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
              {#each SECTIONS as each (each.title)}
                <Tabs.Content value={each.title}>
                  {const form = $derived(forms.get('Sandbox'))}
                  {#if each.title === 'General'}
                    {@render section(each, false)}
                    {#if form}<SandboxSettings {form} only="skills" />{/if}
                  {:else if form && each.title === 'Sandbox'}
                    <SandboxSettings {form} />
                  {:else}{@render section(each, false)}{/if}
                  {#if each.title === 'General'}
                    <p class="version">Connected to the local API, version {version}</p>
                  {/if}
                </Tabs.Content>
              {/each}
              {#each projects as project (project)}
                <Tabs.Content value="project:{project}">
                  {const form = $derived(forms.get(`project:${project}`))}
                  {#if form}
                    <SandboxSettings {form} />
                  {:else}
                    {#each PROJECT_SECTIONS as each (each.title)}{@render section(
                        each,
                        true
                      )}{/each}
                  {/if}
                </Tabs.Content>
              {/each}
            </div>
          </div>
        {/snippet}
      </Tabs.Root>
    </Dialog.Content>
  </Dialog.Portal>
</Dialog.Root>

<AlertDialog.Root bind:open={leaving}>
  <AlertDialog.Portal>
    <AlertDialog.Overlay class="overlay" />
    <AlertDialog.Content class="dialog">
      <AlertDialog.Title class="dialog-title">Discard your changes?</AlertDialog.Title>
      <AlertDialog.Description class="dialog-text">
        The sandbox settings that you have changed are not saved.
      </AlertDialog.Description>
      <div class="dialog-actions">
        <AlertDialog.Cancel>
          {#snippet child({ props })}<Button {...props} kind="second">
              Keep editing
            </Button>{/snippet}
        </AlertDialog.Cancel>
        <AlertDialog.Action onclick={onclose}>
          {#snippet child({ props })}<Button {...props} kind="danger">Discard</Button>{/snippet}
        </AlertDialog.Action>
      </div>
    </AlertDialog.Content>
  </AlertDialog.Portal>
</AlertDialog.Root>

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

  .version {
    margin: 24px 0 12px;
    color: var(--muted);
    font-size: 13px;
  }

  .content :global(section + section) {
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
