<script lang="ts">
  import { tick } from 'svelte'
  import Button from '../../components/ui/Button.svelte'
  import Select from '../../components/ui/Select.svelte'
  import IconButton from '../../components/ui/IconButton.svelte'
  import SandboxApproval from '../new-session/SandboxApproval.svelte'
  import Lines from './Lines.svelte'
  import type { SandboxForm } from './sandbox-form.svelte'

  let { form }: { form: SandboxForm } = $props()

  const id = $props.id()
  const config = $derived(form.config)
  const fields = $derived(form.fields)
  const isProject = $derived(form.project !== undefined)
  const onHost = $derived((fields.runtime || config?.defaults.runtime) === 'host')
  /** Where new sessions can work, by the runtime. The defaults need no word for "default". */
  const places = $derived.by(() => {
    const byDefault = config?.defaults.runtime === 'host' ? 'this computer' : 'a container'
    return isProject
      ? { '': `Default: ${byDefault}`, docker: 'A container', host: 'This computer' }
      : { '': 'A container', host: 'This computer' }
  })
  const place = $derived(places[fields.runtime as keyof typeof places] ?? places[''])
  let variables = $state<HTMLElement>()

  async function addVariable() {
    fields.env.push({ name: '', value: '' })
    await tick()
    variables?.querySelector<HTMLElement>('li:last-of-type input')?.focus()
  }

  async function removeVariable(index: number) {
    fields.env.splice(index, 1)
    await tick()
    variables?.querySelector<HTMLElement>('.add button')?.focus()
  }
</script>

<section aria-labelledby="{id}-title">
  <h3 id="{id}-title" class={{ sr: !isProject }}>Sandbox</h3>
  {#if !config}
    {#if form.problem}
      <p class="bad" role="alert">{form.problem}</p>
      <Button size="compact" kind="second" onclick={() => form.load()}>Check again</Button>
    {:else}<p>Loading…</p>{/if}
  {:else if !config.approved}
    <p>The settings can be changed here once the file is approved.</p>
    {#if form.problem}<p class="bad" role="alert">{form.problem}</p>{/if}
    <SandboxApproval {config} onapprove={() => form.approve()} onreload={() => form.load()} />
  {:else}
    {#if isProject}
      <p>
        Kept in the project’s <code>.minke/sandbox.toml</code>, which you can commit. What is empty
        has your default from the Sandbox page.
      </p>
    {:else}
      <p>
        For all projects, unless their own settings say otherwise. Kept in <code>
          {config.path}
        </code>.
      </p>
    {/if}
    {#if config.problem && !form.isChanged}<p class="bad">{config.problem}</p>{/if}
    <form
      onsubmit={(event) => {
        event.preventDefault()
        void form.save()
      }}
    >
      <fieldset disabled={form.busy}>
        <div class="row">
          <div>
            New sessions work in
            <small>
              {#if onHost}
                Nothing restricts Claude: it can reach all of your files. Sessions that exist stay
                where they are.
              {:else}
                Claude sees the worktree, and not your other files. Sessions that exist stay where
                they are.
              {/if}
            </small>
          </div>
          <div class="control">
            <Select
              label="New sessions work in"
              options={Object.values(places)}
              width={200}
              bind:value={
                () => place,
                (next) =>
                  (fields.runtime =
                    Object.entries(places).find(([, name]) => name === next)?.[0] ?? '')
              }
            />
          </div>
        </div>
        {#if !onHost || !isProject}
          <p class="when">
            Containers get a change of what follows the next time Claude starts in them. They are
            made again then, and what was installed by hand is lost.
          </p>
          <div class="row">
            <label for="{id}-image">
              Image
              <small>With git and claude in it. Docker gets it when it is missing.</small>
            </label>
            <input
              id="{id}-image"
              class="image"
              type="text"
              placeholder={config.defaults.image}
              autocomplete="off"
              autocapitalize="off"
              spellcheck="false"
              bind:value={fields.image}
            />
          </div>
          <div class="row">
            <label for="{id}-memory">
              Memory in MB<small>The most each session can use.</small>
            </label>
            <input
              id="{id}-memory"
              type="number"
              step="1"
              placeholder={String(config.defaults.memoryMb)}
              bind:value={fields.memoryMb}
            />
          </div>
          <div class="row">
            <label for="{id}-cpus">CPUs</label>
            <input
              id="{id}-cpus"
              type="number"
              step="1"
              placeholder={String(config.defaults.cpus)}
              bind:value={fields.cpus}
            />
          </div>
          {#if isProject}
            <Lines
              title="Setup commands"
              hint="Run once in each new container, in this order."
              one="command"
              placeholder="pnpm install"
              bind:lines={fields.setup}
            />
            <Lines
              title="Files to copy"
              hint="Ignored files, such as .env.local, that a new worktree would lack."
              one="file"
              placeholder=".env.local"
              bind:lines={fields.copy}
            />
            <Lines
              title="Kept folders"
              hint="Folders in the container’s home that the project’s sessions share, such as a package cache."
              one="folder"
              placeholder="~/.cache/app"
              bind:lines={fields.caches}
            />
            <div class="field" role="group" aria-labelledby="{id}-env" bind:this={variables}>
              <h4 id="{id}-env">Variables</h4>
              <p>Not for passwords or tokens: the file is often committed.</p>
              {#if fields.env.length}
                <ul>
                  {#each fields.env as variable, index (index)}
                    <li>
                      <input
                        type="text"
                        aria-label="Name of variable {index + 1}"
                        placeholder="NAME"
                        autocomplete="off"
                        autocapitalize="off"
                        spellcheck="false"
                        bind:value={variable.name}
                      />
                      <textarea
                        aria-label="Value of variable {index + 1}"
                        rows={variable.value.split('\n').length}
                        placeholder="value"
                        autocomplete="off"
                        autocapitalize="off"
                        spellcheck="false"
                        bind:value={variable.value}></textarea>
                      <IconButton
                        icon="close"
                        label="Remove variable {index + 1}"
                        onclick={() => removeVariable(index)}
                      />
                    </li>
                  {/each}
                </ul>
              {/if}
              <div class="add">
                <Button size="compact" kind="second" onclick={addVariable}>Add variable</Button>
              </div>
            </div>
          {/if}
        {/if}
      </fieldset>
      {#if form.newer}
        <div class="bar" role="alert">
          <span class="bad">The file has changed since you opened it.</span>
          <Button size="compact" kind="second" onclick={() => form.discard()}>
            Discard mine and show it
          </Button>
        </div>
      {:else if form.isChanged || form.problem}
        <div class="bar">
          <span class="bad" role="alert">{form.problem}</span>
          <Button size="compact" kind="plain" onclick={() => form.discard()}>Discard</Button>
          <Button size="compact" type="submit" disabled={form.busy}>Save</Button>
        </div>
      {/if}
    </form>
  {/if}
  <p class="saved" role="status">{form.isSaved && !form.isChanged ? 'Saved.' : ''}</p>
</section>

<style>
  h3 {
    margin: 0 0 4px;
    font-size: 15px;
    font-weight: 600;
  }

  section :global(p) {
    max-width: 560px;
    margin: 0 0 10px;
    color: var(--muted);
    font-size: 12.5px;
    line-height: 18px;
    text-wrap: pretty;
  }

  section .bad {
    color: var(--error);
    overflow-wrap: anywhere;
  }

  fieldset {
    min-width: 0;
    margin: 0;
    padding: 0;
    border: 0;
  }

  .row {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 28px;
    min-height: 48px;
    padding: 10px 0;
    border-bottom: 1px solid var(--line);
    font-size: 13.5px;
    line-height: 20px;
  }

  /* Lines its text up with the fields below. */
  .control {
    flex: none;
    margin-right: -7px;
  }

  section .when {
    margin: 12px 0 2px;
  }

  small {
    display: block;
    color: var(--muted);
    font-size: 12.5px;
    line-height: 18px;
  }

  form :global(:is(input, textarea)) {
    min-width: 0;
    padding: 4px 8px;
    border: 1px solid var(--input-line);
    border-radius: 6px;
    background: var(--input);
    font: 12px/18px var(--mono);
    resize: none;
  }

  form :global(:is(input, textarea):focus-visible) {
    outline-offset: -1px;
  }

  form :global(:is(input, textarea)::placeholder) {
    color: var(--faint);
    opacity: 1;
  }

  .row input {
    flex: none;
    width: 96px;
  }

  .row .image {
    width: 300px;
  }

  form :global(.field) {
    padding: 14px 0;
    border-bottom: 1px solid var(--line);
  }

  form :global(h4) {
    margin: 0;
    font-size: 13.5px;
    font-weight: 400;
    line-height: 20px;
  }

  ul {
    margin: 0;
    padding: 0;
    list-style: none;
  }

  li {
    display: flex;
    align-items: flex-start;
    gap: 6px;
    margin-bottom: 6px;
  }

  li input {
    flex: 0 0 180px;
  }

  li textarea {
    flex: 1;
    white-space: pre;
  }

  /* In reach however long the lists are. */
  .bar {
    position: sticky;
    bottom: -32px;
    display: flex;
    align-items: center;
    gap: 6px;
    margin-top: -1px;
    padding: 10px 0;
    border-top: 1px solid var(--line);
    background: var(--dialog);
  }

  .bar span {
    flex: 1;
    min-width: 0;
    font-size: 12.5px;
    line-height: 18px;
  }

  section .saved {
    position: sticky;
    bottom: -32px;
    max-width: none;
    margin: 0;
    padding: 14px 0;
    background: var(--dialog);
  }

  section .saved:empty {
    display: none;
  }
</style>
