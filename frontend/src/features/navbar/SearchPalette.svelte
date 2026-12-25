<script lang="ts">
  import { Command, Dialog } from 'bits-ui'
  import Dot from '../../components/ui/Dot.svelte'
  import Icon from '../../components/ui/Icon.svelte'
  import { age, terms } from '../../state/status'
  import type { Session } from '../../state/types'
  import { isLeaving, NAVBAR_LIMIT, type Found, type Workspace } from '../../state/workspace.svelte'
  import { excerpt, highlight } from './highlight'

  interface Props {
    workspace: Workspace
    current?: Session
    open: boolean
    /** Searches only this project. Empty for all. */
    project: string
    onopen: (session: Session) => void
  }

  let { workspace, current, open = $bindable(), project = $bindable(), onopen }: Props = $props()

  let text = $state('')
  let input = $state<HTMLElement | null>(null)
  const words = $derived(terms(text))

  /** What was found last. It stays until the next answer is there. */
  let found = $state.raw<{ text: string; project: string; items: Found[] }>()
  const answered = $derived(found?.text === text && found.project === project)

  $effect(() => {
    if (!words.length) return
    const asked = { text, project }
    const canceled = new AbortController()
    void Promise.resolve(workspace.search(text, project, canceled.signal)).then((items) => {
      if (!canceled.signal.aborted) found = { ...asked, items }
    })
    return () => canceled.abort()
  })

  const groups = $derived.by(() => {
    if (words.length) return [{ heading: '', items: found?.items ?? [] }]
    const listed = (sessions: Session[]): Found[] =>
      sessions.map((session) => ({ session, lines: workspace.lines(session) }))
    if (!project) {
      const recent = workspace.recent().filter((session) => session.id !== current?.id)
      return [{ heading: 'Recent', items: listed(recent.slice(0, NAVBAR_LIMIT)) }]
    }
    const archived = workspace.sessions.filter(
      (s) => s.archived && s.project === project && !isLeaving(s)
    )
    return [
      { heading: 'Older', items: listed(workspace.listed(project, current).older) },
      { heading: 'Archived', items: listed(archived) }
    ]
  })
  const total = $derived(groups.reduce((sum, { items }) => sum + items.length, 0))

  function show(next: boolean) {
    text = '' // The next search starts empty.
    found = undefined
    open = next
  }

  function everywhere() {
    project = ''
    input?.focus()
  }

  function facts(session: Session): string {
    return [
      !project && session.project,
      session.archived && 'Archived',
      age(session.updatedAt) || 'now'
    ]
      .filter(Boolean)
      .join(' · ')
  }
</script>

{#snippet marked(line: string)}
  {#each highlight(line, words) as { text, hit }, index (index)}{#if hit}<mark>
        {text}
      </mark>{:else}{text}{/if}{/each}
{/snippet}

<Dialog.Root bind:open={() => open, show}>
  <Dialog.Portal>
    <Dialog.Overlay class="overlay" />
    <Dialog.Content
      class="dialog"
      style="top: 12vh; width: 600px; padding: 0; background: var(--popover); transform: translateX(-50%)"
      onOpenAutoFocus={(event) => {
        // Not the button before it.
        event.preventDefault()
        input?.focus()
      }}
    >
      <Dialog.Title class="sr">Search sessions</Dialog.Title>
      <Command.Root
        shouldFilter={false}
        loop
        label={project ? `Search sessions in ${project}` : 'Search sessions'}
      >
        <div class="line">
          <Icon name="search" />
          {#if project}
            <button
              type="button"
              aria-label="Only {project}. Search all projects instead"
              onclick={everywhere}
            >
              {project}<Icon name="close" size={12} />
            </button>
          {/if}
          <Command.Input
            class="search-field"
            style="height: 46px; padding: 0"
            placeholder={project ? 'Search this project' : 'Search sessions'}
            bind:value={text}
            bind:ref={input}
            onkeydown={(event) => {
              if (event.key === 'Backspace' && !text) everywhere()
            }}
          />
        </div>
        <span class="sr" role="status">
          {words.length && answered ? `${total} ${total === 1 ? 'session' : 'sessions'}` : ''}
        </span>
        <Command.List>
          <Command.Viewport style="max-height: min(440px, 62vh); padding: 6px; overflow-y: auto">
            {#if !total && (!words.length || answered)}
              <p>{words.length ? `No sessions match “${text.trim()}”` : 'No sessions yet'}</p>
            {/if}
            {#each groups as { heading, items } (heading)}
              {#if items.length}
                <Command.Group>
                  {#if heading}
                    <Command.GroupHeading class="group">{heading}</Command.GroupHeading>
                  {/if}
                  <Command.GroupItems>
                    {#each items as { session, lines } (session.id)}
                      {const status = $derived(workspace.status(session))}
                      <Command.Item
                        class="item"
                        style="display: block; padding: 6px 10px 7px"
                        value={session.id}
                        onSelect={() => {
                          show(false)
                          onopen(session)
                        }}
                      >
                        <div class="hit">
                          <b>{@render marked(session.name)}</b>
                          {#if status.mark && status.mark !== 'done'}
                            <Dot kind={status.mark} /><span class="sr">{status.label}</span>
                          {/if}
                          <small>{facts(session)}</small>
                        </div>
                        <div class="said">{@render marked(excerpt(lines, words))}</div>
                      </Command.Item>
                    {/each}
                  </Command.GroupItems>
                </Command.Group>
              {/if}
            {/each}
            {#if words.length && project}
              <Command.Item class="item" value="everywhere" onSelect={everywhere}>
                Search all projects
              </Command.Item>
            {/if}
          </Command.Viewport>
        </Command.List>
      </Command.Root>
    </Dialog.Content>
  </Dialog.Portal>
</Dialog.Root>

<style>
  .line {
    display: flex;
    align-items: center;
    gap: 9px;
    padding: 0 16px;
    border-bottom: 1px solid var(--line);
    color: var(--muted);
  }

  .line :global(input) {
    color: var(--text);
  }

  .line button {
    display: flex;
    flex: none;
    align-items: center;
    gap: 5px;
    height: 24px;
    padding: 0 6px 0 8px;
    border-radius: 5px;
    background: var(--active);
    color: var(--text);
    font-size: 12.5px;
  }

  .line button:hover {
    background: var(--send-hover);
  }

  .hit {
    display: flex;
    align-items: center;
    gap: 8px;
    font-size: 13px;
    line-height: 20px;
  }

  .hit b {
    min-width: 0;
    overflow: hidden;
    font-weight: 400;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .hit small {
    flex: none;
    margin-left: auto;
  }

  .said {
    overflow: hidden;
    color: var(--muted);
    font-size: 12.5px;
    line-height: 19px;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  mark {
    background: none;
    color: var(--text);
    font-weight: 600;
  }

  p {
    margin: 0;
    padding: 10px;
    color: var(--muted);
    font-size: 13px;
  }
</style>
