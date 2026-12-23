<script lang="ts">
  import { onMount, tick } from 'svelte'
  import SearchSelect from '../../components/ui/SearchSelect.svelte'
  import Select from '../../components/ui/Select.svelte'
  import { branches, nameProblem, sameName } from '../../mock/rules'
  import type { NewSession } from '../../state/draft.svelte'
  import type { Session } from '../../state/types'
  import type { Workspace } from '../../state/workspace.svelte'
  import Composer from '../composer/Composer.svelte'
  import OpenFolder from './OpenFolder.svelte'

  interface Props {
    workspace: Workspace
    /** Empty until one is chosen. */
    project: string
    /** Changed in place. */
    starting: NewSession
    onproject: (project: string) => void
    /** Goes to a session that already has the name. */
    onopen: (session: Session) => void
    onstart: () => void
  }

  let { workspace, project, starting, onproject, onopen, onstart }: Props = $props()

  const RECENT = 5
  const SANDBOXES = ['Container', 'VM'] as const

  let field = $state<HTMLInputElement>()
  let composer = $state<Composer>()
  let choosing = $state(false)
  let folder = $state(false)
  /** Problems wait until the person has left the field, except for a name already in use. */
  let checked = $state(false)

  const same = $derived(
    starting.name ? sameName(workspace.sessions, project, starting.name) : undefined
  )
  const problem = $derived(nameProblem(starting.name))
  const bad = $derived(!!same || (checked && !!problem))

  onMount(() => field?.focus())

  async function choose(next: string) {
    onproject(next)
    await tick()
    field?.focus()
  }

  function ready(): boolean {
    checked = true
    if (same || problem) {
      field?.focus()
      return false
    }
    if (!project) choosing = true
    return !!project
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
    const found = branches(workspace.sessions, project).filter((name) =>
      name.toLowerCase().includes(text)
    )
    return { items: found.map((value) => ({ value, note: value === 'main' ? 'Default' : '' })) }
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
      placeholder="Worktree name"
      aria-label="Worktree name"
      aria-describedby="name-hint"
      aria-invalid={bad}
      maxlength="80"
      autocomplete="off"
      autocapitalize="off"
      spellcheck="false"
      bind:this={field}
      bind:value={() => starting.name, (name) => (starting.name = name.replace(/\s/g, '-'))}
      oninput={() => (checked = false)}
      onblur={() => (checked = !!starting.name)}
      onkeydown={(event) => {
        if (event.key !== 'Enter' || event.isComposing) return
        event.preventDefault()
        if (ready()) composer?.focus()
      }}
    />
    <p class={{ bad }} id="name-hint" aria-live="polite">
      {#if same}
        {same.name} already exists in {project}.
        <button type="button" onclick={() => onopen(same)}>Open it</button>
      {:else if bad}{problem}
      {:else if project}Also names the session and its branch.
      {:else}Minke opens Git repositories, because each session gets its own worktree.{/if}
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
      {#if project}
        <span>from</span>
        <SearchSelect
          label="Source branch"
          value={starting.base}
          search="Search branches"
          width={240}
          find={findBranches}
          onpick={(branch) => (starting.base = branch)}
        />
        <span>in a</span>
        <Select label="Sandbox" options={SANDBOXES} width={160} bind:value={starting.sandbox} />
      {/if}
    </div>
  </div>
  <div class="composer">
    <Composer
      draft={starting.draft}
      action="Start session"
      tall
      onsend={() => {
        if (ready()) onstart()
      }}
      bind:this={composer}
    />
  </div>
</main>

{#if folder}
  <OpenFolder
    onclose={() => (folder = false)}
    onopen={(name) => {
      folder = false
      workspace.addProject(name)
      void choose(name)
    }}
  />
{/if}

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
