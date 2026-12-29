<script lang="ts">
  import { tick, untrack } from 'svelte'
  import Button from '../../components/ui/Button.svelte'
  import Select from '../../components/ui/Select.svelte'
  import IconButton from '../../components/ui/IconButton.svelte'
  import { isolationName, runtimeLabel } from '../../state/runtimes'
  import SandboxApproval from '../new-session/SandboxApproval.svelte'
  import Copyable from '../sidebar/Copyable.svelte'
  import Lines from './Lines.svelte'
  import type { SandboxForm } from './sandbox-form.svelte'

  /** `skills`: only the user's list of skills, which has its place under General. */
  let { form, only }: { form: SandboxForm; only?: 'skills' } = $props()

  const id = $props.id()
  const config = $derived(form.config)
  const fields = $derived(form.fields)
  const isProject = $derived(form.project !== undefined)
  const runtime = $derived(fields.runtime || config?.defaults.runtime)
  const onHost = $derived(runtime === 'host')
  const inVM = $derived(runtime === 'microvm')
  /** Why this computer cannot run VMs, or nothing. */
  let noVMs = $state('')
  $effect(() => {
    if (config) untrack(() => void form.whyNoVMs().then((reason) => (noVMs = reason)))
  })
  /** Where new sessions can work, by the runtime. The defaults need no word for "default". */
  const places = $derived.by(() => {
    const [host, docker, microvm] = [
      runtimeLabel('host'),
      runtimeLabel('docker'),
      runtimeLabel('microvm')
    ]
    return isProject
      ? { '': `Default: ${runtimeLabel(config?.defaults.runtime)}`, host, docker, microvm }
      : { host, '': docker, microvm }
  })
  const place = $derived(places[fields.runtime as keyof typeof places] ?? places[''])
  let variables = $state<HTMLElement>()
  let pathProblem = $state<HTMLElement>()
  $effect(() => {
    // It can be below what is visible, and Save is at the bottom of the window.
    if (form.pathProblem) pathProblem?.scrollIntoView?.({ block: 'nearest' })
  })
  /** What is in the image file, if it can be used. */
  const found = $derived(config?.imageArchive)
  const size = (bytes: number) => `${Math.round(bytes / 1024 / 1024)} MB`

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

{#snippet skills()}
  <Lines
    title="Skills folders"
    hint={isProject
      ? 'Folders of skills for every session of this project, as paths inside the project or starting with ~/. Each is searched two levels down for SKILL.md files, and the folder of each skill found is mounted read-only, with what is beside the file. They add to your own list. Sessions that run need a rebuild to get a new list.'
      : 'Folders of skills for every project, such as ~/.agents/skills. Each is searched two levels down for SKILL.md files, and the folder of each skill found is mounted read-only, with what is beside the file. They add to the project’s own list. Sessions that run need a rebuild to get a new list.'}
    one="folder"
    placeholder={isProject ? '.agents/skills' : '~/.agents/skills'}
    bind:lines={fields.skills}
    problems={form.skillProblems}
    notes={(entry) => form.notesOn(entry)}
  />
{/snippet}

{#snippet agents()}
  <Lines
    title="Agent folders"
    hint={isProject
      ? 'Folders of agent files for every session of this project, as paths inside the project or starting with ~/. The .md files directly in each folder, with a name and a description in their frontmatter, are mounted read-only, one by one, as subagents that Claude can use. They add to your own list. Sessions that run need a rebuild to get a new list.'
      : 'Folders of agent files for every project, such as ~/code/team/agents. The .md files directly in each folder, with a name and a description in their frontmatter, are mounted read-only, one by one, as subagents that Claude can use. They add to the project’s own list. Sessions that run need a rebuild to get a new list.'}
    one="folder"
    placeholder={isProject ? '.agents/agents' : '~/.agents/agents'}
    bind:lines={fields.agents}
    problems={form.agentProblems}
    notes={(entry) => form.agentNotesOn(entry)}
  />
{/snippet}

{#snippet bar()}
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
{/snippet}

<section aria-labelledby="{id}-title">
  <h3 id="{id}-title" class={{ sr: !isProject }}>
    {only === 'skills' ? 'Skills and agents' : 'Sandbox'}
  </h3>
  {#if !config}
    {#if form.problem}
      <p class="bad" role="alert">{form.problem}</p>
      <Button size="compact" kind="second" onclick={() => form.load()}>Check again</Button>
    {:else}<p>Loading…</p>{/if}
  {:else if !config.approved}
    <p>The settings can be changed here once the file is approved.</p>
    {#if form.problem}<p class="bad" role="alert">{form.problem}</p>{/if}
    <SandboxApproval {config} onapprove={() => form.approve()} onreload={() => form.load()} />
  {:else if only === 'skills'}
    <form
      onsubmit={(event) => {
        event.preventDefault()
        void form.save()
      }}
    >
      <fieldset disabled={form.busy}>
        {@render skills()}
        {@render agents()}
      </fieldset>
      {@render bar()}
    </form>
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
              {:else if inVM}
                Claude sees the worktree, and not your other files. It has a Docker of its own, and
                does not reach servers on this computer or its network. Sessions that exist stay
                where they are.
              {:else}
                Claude sees the worktree, and not your other files. Sessions that exist stay where
                they are.
              {/if}
              {#if noVMs}<span class="none">There can be no VM now: {noVMs}.</span>{/if}
            </small>
          </div>
          <div class="control">
            <Select
              label="New sessions work in"
              options={Object.values(places)}
              width={200}
              disabled={noVMs && !inVM ? [runtimeLabel('microvm')] : []}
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
            {inVM ? 'VMs' : 'Containers'} get a change of what follows the next time Claude starts in
            them. They are made again then, and what was installed by hand is lost.
          </p>
          <div class="row">
            <label for="{id}-image">
              Image
              <small>
                {#if inVM}With git, claude, and Docker in it. It is downloaded when it is missing.
                  VMs do not see the images of the Docker on this computer.
                {:else}With git and claude in it. Docker gets it when it is missing.{/if}
              </small>
            </label>
            <input
              id="{id}-image"
              class="image"
              type="text"
              placeholder={inVM ? config.defaults.vmImage : config.defaults.image}
              autocomplete="off"
              autocapitalize="off"
              spellcheck="false"
              bind:value={fields.image}
            />
          </div>
          {#if isProject && (inVM || fields.imageArchive)}
            <div class="row">
              <label for="{id}-archive">
                Image file for VMs
                <small>
                  An image that you built yourself, as a .tar file. In a VM, it is used in place of
                  the one above.
                  {#if found}
                    The file has <code title={found.id}>{found.id.slice(7, 19)}</code>, {size(
                      found.sizeBytes
                    )}, from {new Date(found.builtAt).toLocaleString()}.
                  {/if}
                </small>
              </label>
              <input
                id="{id}-archive"
                class="image"
                type="text"
                placeholder=".minke/images/agent.tar"
                autocomplete="off"
                autocapitalize="off"
                spellcheck="false"
                bind:value={fields.imageArchive}
              />
            </div>
            {#if config.imageArchiveCommand}
              <div class="command">
                <small>To build it from a Dockerfile in the folder <code>sandbox</code>:</small>
                <Copyable text={config.imageArchiveCommand} what="build command" />
              </div>
            {/if}
          {/if}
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
              hint="Run once in each new {isolationName(runtime)}, in this order."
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
            {@render skills()}
            {@render agents()}
            <Lines
              title="Kept folders"
              hint={inVM
                ? 'Folders in the VM’s home that outlive it, such as a package cache. Each session has its own.'
                : 'Folders in the container’s home that the project’s sessions share, such as a package cache.'}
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
        {#if !isProject}
          <h4 class="apart">Sessions on this computer</h4>
          <div class="row">
            <label for="{id}-claude">
              Path to Claude Code
              <small>
                For sessions that run directly on this computer. Leave it empty to find
                <code>claude</code> on the PATH.
              </small>
            </label>
            <input
              id="{id}-claude"
              class="image"
              type="text"
              placeholder={config.foundClaudePath || 'Not found'}
              autocomplete="off"
              autocapitalize="off"
              spellcheck="false"
              aria-invalid={!!form.pathProblem}
              aria-describedby={form.pathProblem ? `${id}-claude-problem` : undefined}
              bind:value={fields.hostClaudePath}
            />
          </div>
          {#if form.pathProblem}
            <p bind:this={pathProblem} id="{id}-claude-problem" class="bad beside" role="alert">
              {form.pathProblem}
            </p>
          {/if}
        {/if}
      </fieldset>
      {@render bar()}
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

  .command {
    padding: 8px 0 12px;
    border-bottom: 1px solid var(--line);
  }

  .command :global(.copyable) {
    height: auto;
    margin-top: 4px;
  }

  .command :global(.copyable code) {
    overflow-wrap: anywhere;
    white-space: normal;
  }

  .none {
    display: block;
    margin-top: 4px;
  }

  form :global(.apart) {
    margin-top: 24px;
    font-weight: 550;
  }

  section .beside {
    margin: 8px 0 0;
    scroll-margin-bottom: 64px; /* Above the bar with Save, which covers the end. */
    max-width: none;
    text-align: right;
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
