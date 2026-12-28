<script lang="ts">
  import { onMount, tick, untrack } from 'svelte'
  import SearchSelect from '../../components/ui/SearchSelect.svelte'
  import Select from '../../components/ui/Select.svelte'
  import { hasFolderPicker } from '../../infra/shell'
  import type { NewSession } from '../../state/draft.svelte'
  import { runtimeLabel, RUNTIMES, type RuntimeChoice } from '../../state/runtimes'
  import type { Session } from '../../state/types'
  import type { BranchChoice, SandboxConfig, Workspace } from '../../state/workspace.svelte'
  import Composer from '../composer/Composer.svelte'
  import DropTarget from '../composer/DropTarget.svelte'
  import OpenFolder from './OpenFolder.svelte'
  import SandboxApproval from './SandboxApproval.svelte'

  interface Props {
    workspace: Workspace
    /** Empty until one is chosen. */
    project: string
    /** Changed in place. */
    starting: NewSession
    onproject: (project: string) => void
    /** Goes to a session that already has the name. */
    onopen: (session: Session) => void
    /** Returns why the session could not start. */
    onstart: () => Promise<string>
  }

  let { workspace, project, starting, onproject, onopen, onstart }: Props = $props()

  /** What the name is for. */
  const label = $derived(starting.inProject ? 'Session name' : 'Worktree name')

  const PLACES = ['New worktree', 'Project folder'] as const
  const RECENT = 5
  /** On sample data, sandboxes always isolate. */
  const runtimes = $derived(
    workspace.isSample ? RUNTIMES.filter((one) => one !== 'host') : RUNTIMES
  )

  let field = $state<HTMLInputElement>()
  let composer = $state<Composer>()
  let choosing = $state(false)
  let folder = $state(false)
  /** Problems wait until the person has left the field, except for a name already in use. */
  let checked = $state(false)

  /** What was wrong with the last try. */
  let failure = $state('')
  let busy = false

  const same = $derived(
    starting.name.trim() ? workspace.named(project, starting.name.trim()) : undefined
  )
  const problem = $derived(
    failure || workspace.nameProblem(starting.name.trim(), starting.inProject)
  )
  const bad = $derived(!!same || (checked && !!problem))

  let branches = $state.raw<BranchChoice>({ names: [], byDefault: '' })
  let sandbox = $state.raw<SandboxConfig>()
  /** What the project's settings say. */
  let byDefault = $state('')
  const runtime = $derived(starting.runtime || byDefault || (workspace.isSample ? 'docker' : ''))
  /** Why this computer cannot run VMs, or nothing. */
  let noVMs = $state('')
  /** Without isolation, nothing of the settings is used. Who chose that here needs no other question. */
  const asks = $derived(
    !starting.inProject &&
      starting.runtime !== 'host' &&
      !!sandbox &&
      (!!sandbox.problem || !sandbox.approved)
  )

  onMount(() => field?.focus())

  /** Ends when the branches of the project are known. */
  let asked: Promise<void> = Promise.resolve()

  // Asks outside of what Svelte tracks: git may have made or deleted branches since.
  $effect(() => {
    const wanted = project
    if (!wanted) return
    let isOld = false
    asked = Promise.resolve(untrack(() => workspace.branches(wanted))).then((found) => {
      if (isOld) return
      branches = found
      if (!found.names.includes(starting.base)) starting.base = found.byDefault
    })
    return () => (isOld = true)
  })

  $effect(() => {
    sandbox = undefined
    byDefault = ''
    if (project) untrack(() => void readSandbox())
  })

  // Settings open over this screen, and can change them.
  $effect(() => {
    if (workspace.sandboxChanges && project) untrack(() => void readSandbox())
  })

  async function readSandbox() {
    const wanted = project
    const chosen = starting.runtime
    const [found, forChosen, reason] = await Promise.all([
      workspace.sandboxConfig(wanted),
      chosen ? workspace.sandboxConfig(wanted, chosen) : undefined,
      workspace.whyUnavailable('microvm')
    ])
    if (project !== wanted || starting.runtime !== chosen) return
    byDefault = found?.effective?.runtime ?? ''
    sandbox = forChosen ?? found
    noVMs = reason
  }

  function chooseRuntime(next: RuntimeChoice) {
    failure = ''
    starting.runtime = next === byDefault ? '' : next
    void readSandbox()
  }

  /** A worktree's name is that of a branch too, which can have no spaces. */
  const usable = (name: string) => (starting.inProject ? name : name.trim().replace(/\s/g, '-'))

  function choosePlace(place: string) {
    failure = ''
    starting.inProject = place === 'Project folder'
    starting.name = usable(starting.name)
  }

  async function approve() {
    const wanted = project
    const answer = sandbox && (await workspace.approveSandboxConfig(wanted, sandbox))
    if (project !== wanted) return
    if (typeof answer === 'string') {
      failure = answer
    } // Somebody may have edited it since. The answer is about the project's own choice only.
    await readSandbox()
  }

  async function choose(next: string) {
    failure = ''
    onproject(next)
    await tick()
    field?.focus()
  }

  function ready(): boolean {
    failure = ''
    checked = true
    if (same || problem) {
      field?.focus()
      return false
    }
    if (!project) choosing = true
    return !!project
  }

  async function start() {
    if (busy || !ready()) return
    busy = true
    await asked // Whoever types fast is done before the branches are there.
    const isReady = starting.inProject || starting.base
    failure = isReady ? await onstart() : 'Choose a source branch.'
    busy = false
    if (failure) {
      field?.focus()
      void readSandbox() // It may be what was wrong.
    }
  }

  function findProjects(text: string) {
    const { projects } = workspace
    const items = text
      ? projects.filter((name) => name.toLowerCase().includes(text))
      : projects.slice(0, RECENT)
    return {
      heading: text ? 'Projects' : 'Recent',
      items: items.map((value) => ({ value, icon: 'folder' as const }))
    }
  }

  function findBranches(text: string) {
    const found = branches.names.filter((name) => name.toLowerCase().includes(text))
    const note = (name: string) => (name === branches.byDefault ? 'Default' : '')
    return { items: found.map((value) => ({ value, note: note(value) })) }
  }
</script>

<header data-tauri-drag-region>
  <h1>New session</h1>
  {#if project}<span>{project}</span>{/if}
</header>

<main>
  <div class="column">
    <input
      type="text"
      placeholder={label}
      aria-label={label}
      aria-describedby="name-hint"
      aria-invalid={bad}
      maxlength="80"
      autocomplete="off"
      autocapitalize="off"
      spellcheck="false"
      bind:this={field}
      bind:value={
        () => starting.name,
        (name) => (starting.name = starting.inProject ? name : name.replace(/\s/g, '-'))
      }
      oninput={() => {
        checked = false
        failure = ''
      }}
      onblur={() => (checked = !!starting.name)}
      onkeydown={(event) => {
        if (event.key !== 'Enter' || event.isComposing) return
        event.preventDefault()
        if (ready()) composer?.focus()
      }}
    />
    <p class={{ bad }} id="name-hint" aria-live="polite">
      {#if same}
        {same.name}
        {same.deletion ? 'is still being deleted' : `already exists in ${project}`}.
        <button type="button" onclick={() => onopen(same)}>Open it</button>
      {:else if bad}{problem}
      {:else if project && starting.inProject}
        Claude works directly in your project folder, on this computer. It asks before it runs a
        command.
      {:else if project}
        Also names the session and its branch.
        {#if runtime === 'host'}Claude works on this computer, without a sandbox. It can reach all
          of your files.
        {:else if runtime === 'microvm'}Claude works in a VM, which does not reach servers on this
          computer.{#if noVMs}
            <span class="bad">That cannot start now: {noVMs}.</span>{/if}
        {:else if runtime}Claude works in a container.{/if}
      {:else}Minke opens Git repositories, so that a session can get a worktree of its own.{/if}
    </p>
    <div class="places">
      <SearchSelect
        label="Project"
        value={project}
        placeholder="Choose a project"
        search="Search projects"
        width={288}
        find={findProjects}
        onpick={choose}
        extra={{ label: 'Open Folder…', icon: 'open', run: () => (folder = true) }}
        bind:open={choosing}
      />
      {#if project && !workspace.isSample}
        <span>in</span>
        <Select
          label="Folder"
          options={PLACES}
          width={180}
          bind:value={() => PLACES[starting.inProject ? 1 : 0], choosePlace}
        />
      {/if}
      {#if project && !starting.inProject}
        <span>from</span>
        <SearchSelect
          label="Source branch"
          value={starting.base}
          placeholder="Choose a branch"
          search="Search branches"
          width={240}
          find={findBranches}
          onpick={(branch) => (starting.base = branch)}
        />
        {#if runtime}
          <span>{runtime === 'host' ? 'on' : 'in'}</span>
          <Select
            label="Sandbox"
            options={runtimes.map(runtimeLabel)}
            width={180}
            disabled={noVMs ? [runtimeLabel('microvm')] : []}
            bind:value={
              () => runtimeLabel(runtime),
              (next) => chooseRuntime(runtimes.find((one) => runtimeLabel(one) === next)!)
            }
          />
        {/if}
      {/if}
    </div>
    {#if sandbox && asks}
      <SandboxApproval config={sandbox} {runtime} onapprove={approve} onreload={readSandbox} />
    {/if}
  </div>
  <div class="composer">
    <Composer
      draft={starting.draft}
      models={workspace.models}
      action="Start session"
      skills={workspace.skillsOf(project)}
      tall
      onsend={start}
      bind:this={composer}
    />
  </div>
</main>

{#if folder}
  <OpenFolder
    picker={!workspace.isSample && hasFolderPicker()}
    open={(path) => workspace.openFolder(path)}
    onclose={() => (folder = false)}
    onopen={(name) => {
      folder = false
      void choose(name)
    }}
  />
{/if}

<DropTarget
  ondrop={(files, folders) => {
    starting.draft.attach(files, folders)
    composer?.focus()
  }}
/>

<style>
  header {
    display: flex;
    align-items: center;
    gap: 10px;
    padding: 0 12px 0 20px;
    border-bottom: 1px solid var(--line);
    background: var(--bar);
    font-size: 13px;
  }

  h1 {
    margin: 0;
    font-size: 13px;
    font-weight: 550;
  }

  header span {
    color: var(--muted);
  }

  /* A little above the middle, where it looks centered. */
  main {
    display: grid;
    grid-template-rows: minmax(0, 1fr) auto auto minmax(0, 1.25fr);
    min-height: 0;
    padding: 0 24px;
    overflow-y: auto;
  }

  .column {
    grid-row: 2;
    width: 100%;
    max-width: calc(var(--column) + 2 * var(--pad));
    margin: 0 auto;
    padding: 12px var(--pad) 16px;
  }

  .composer {
    grid-row: 3;
  }

  input {
    width: 100%;
    padding: 0;
    border: 0;
    outline: none;
    background: none;
    font: 600 28px/38px var(--sans);
    letter-spacing: -0.02em;
  }

  input::placeholder {
    color: var(--faint);
    opacity: 1;
  }

  p {
    min-height: 20px;
    margin: 0 0 14px;
    color: var(--muted);
    font-size: 12.5px;
    line-height: 20px;
  }

  .bad {
    color: var(--error);
  }

  p button {
    color: var(--text);
    text-decoration: underline;
    text-underline-offset: 2px;
  }

  .places {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 2px;
    margin-left: -7px;
    color: var(--muted);
    font-size: 13px;
  }

  .places span {
    margin-left: 6px;
  }
</style>
