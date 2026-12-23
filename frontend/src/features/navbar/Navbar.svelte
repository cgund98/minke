<script lang="ts">
  import { SvelteSet } from 'svelte/reactivity'
  import Icon from '../../components/ui/Icon.svelte'
  import IconButton from '../../components/ui/IconButton.svelte'
  import Wordmark from '../../components/ui/Wordmark.svelte'
  import { hasWindowButtons } from '../../infra/shell'
  import { statusOf } from '../../state/status'
  import type { Session } from '../../state/types'
  import type { Workspace } from '../../state/workspace.svelte'
  import ProjectSection from './ProjectSection.svelte'
  import SessionRow from './SessionRow.svelte'

  interface Props {
    workspace: Workspace
    /** The open session. */
    current?: Session
    /** The session being set up on the new-session screen, which is not in the workspace yet. */
    starting?: { project: string; name: string }
    onopen: (session: Session) => void
    onnew: (project: string) => void
    /** Opens search, for one project or for all. */
    onsearch: (project?: string) => void
    onsettings: () => void
  }

  let { workspace, current, starting, onopen, onnew, onsearch, onsettings }: Props = $props()

  const here = $derived(current?.project ?? starting?.project ?? '')
  const closed = new SvelteSet<string>()
  let scrolled = $state(false)

  // Going to a session opens the section it is in.
  $effect(() => {
    if (current?.id || starting) closed.delete(here)
  })

  // Only projects that have something to list.
  const sections = $derived(
    workspace.projects
      .map((project) => {
        const { shown, older } = workspace.listed(project, current)
        const marks = shown.map((session) => statusOf(session.state, session.sandbox).mark)
        const urgent = (['needs', 'working'] as const).find((mark) => marks.includes(mark))
        return { project, shown, older, urgent }
      })
      .filter(({ project, shown }) => shown.length || starting?.project === project)
  )
</script>

<!-- A palette may give .rail colors of its own. -->
<nav class="rail" aria-label="Sessions">
  <div class={['top', { scrolled, buttons: hasWindowButtons() }]} data-tauri-drag-region>
    <div class="wordmark"><Wordmark /></div>
    <IconButton icon="plus" label="New session" onclick={() => onnew(here)} />
  </div>

  <div class="scroll" onscroll={(event) => (scrolled = event.currentTarget.scrollTop > 0)}>
    <button
      type="button"
      class="line search"
      aria-label="Search sessions"
      aria-haspopup="dialog"
      aria-keyshortcuts="Meta+K"
      onclick={() => onsearch()}
    >
      <Icon name="search" size={14} />Search<kbd>⌘K</kbd>
    </button>

    <div class="projects">
      {#each sections as { project, shown, older, urgent } (project)}
        <ProjectSection
          {project}
          {urgent}
          bind:open={
            () => !closed.has(project),
            (open) => void (open ? closed.delete(project) : closed.add(project))
          }
          onnew={() => onnew(project)}
        >
          {#if starting?.project === project}
            <li class="starting" aria-current="page">
              <span>{starting.name || 'New session'}</span>
              <small>Not started</small>
            </li>
          {/if}
          {#each shown as session (session.id)}
            <li>
              <SessionRow
                {session}
                current={session.id === current?.id}
                onopen={() => onopen(session)}
              />
            </li>
          {/each}
          {#if older.length}
            <li>
              <button type="button" class="older" onclick={() => onsearch(project)}>
                <span>Older sessions</span><span>{older.length}</span>
              </button>
            </li>
          {/if}
        </ProjectSection>
      {/each}
    </div>
  </div>

  <div class="foot">
    <button type="button" class="line" onclick={onsettings}>
      <Icon name="settings" size={14} />Settings
    </button>
  </div>
</nav>

<style>
  nav {
    display: flex;
    flex-direction: column;
    min-height: 0;
    border-right: 1px solid var(--line);
    background: var(--rail);
    color: var(--text);
  }

  .top {
    display: flex;
    flex: none;
    align-items: center;
    justify-content: space-between;
    height: 48px;
    padding: 0 12px 0 18px;
    border-bottom: 1px solid transparent;
  }

  /* Room for the system's window buttons. */
  .buttons {
    padding-left: 84px;
  }

  /* Shown only while something is scrolled out above. */
  .scrolled {
    border-color: var(--line);
  }

  .wordmark {
    width: 68px;
    pointer-events: none;
  }

  .scroll {
    flex: 1;
    min-height: 0;
    overflow-y: auto;
    scrollbar-color: var(--send) transparent;
    scrollbar-width: thin;
  }

  .line {
    display: flex;
    align-items: center;
    gap: 9px;
    width: 100%;
    height: 32px;
    padding: 0 10px;
    border-radius: 6px;
    color: var(--soft);
    font-size: 13px;
    text-align: left;
  }

  .line:hover {
    background: var(--hover);
    color: var(--text);
  }

  .line :global(svg) {
    color: var(--muted);
  }

  .line:focus-visible,
  .older:focus-visible {
    outline-offset: -2px;
  }

  .search {
    width: calc(100% - 16px);
    height: 30px;
    margin: 2px 8px 6px;
    color: var(--muted);
  }

  kbd {
    margin-left: auto;
    font: inherit;
    font-size: 12px;
    opacity: 0;
  }

  .search:hover kbd,
  .search:focus-visible kbd {
    opacity: 1;
  }

  .projects {
    padding: 8px 8px 16px;
  }

  .starting {
    display: grid;
    padding: 6px 10px 7px;
    border-radius: 6px;
    background: var(--selected);
    font-size: 13px;
    line-height: 19px;
  }

  .starting span {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .starting small {
    color: var(--muted);
    font-size: 12px;
    line-height: 18px;
  }

  .older {
    display: flex;
    justify-content: space-between;
    width: 100%;
    height: 28px;
    padding: 0 10px;
    border-radius: 6px;
    color: var(--muted);
    font-size: 12px;
    font-variant-numeric: tabular-nums;
    line-height: 28px;
  }

  .older:hover {
    background: var(--hover);
    color: var(--text);
  }

  .foot {
    flex: none;
    padding: 8px;
    border-top: 1px solid var(--line);
  }
</style>
