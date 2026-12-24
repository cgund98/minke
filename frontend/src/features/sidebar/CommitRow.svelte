<script lang="ts">
  import type { Snippet } from 'svelte'
  import Button from '../../components/ui/Button.svelte'
  import Counts from '../../components/ui/Counts.svelte'
  import Icon from '../../components/ui/Icon.svelte'
  import { fold, shortSha, sum } from '../../state/branch.svelte'
  import { edgeAt, type Drop, type Edge } from '../../state/commit-drop'
  import type { Commit } from '../../state/types'
  import CommitMenu, { type Choices } from './CommitMenu.svelte'

  interface Props {
    commit: Commit
    /** Said under it, such as who made it. */
    note?: string
    /** A button after the note. */
    noted?: { label: string; run: () => void }
    /** The note is about something the person has to deal with. */
    needs?: boolean
    /** On origin until the next push. */
    replaced?: boolean
    open: boolean
    ontoggle: () => void
    onshow: () => void
    /** Set if its message can change. */
    onedit?: () => void
    /** What can be done with it. Takes the place of the facts when the row is pointed at or focused. */
    action?: { label: string; run: () => void }
    /** The rest of what can be done with it, in a menu beside that. */
    choices?: Choices
    /** Always shows. */
    undo?: { what: string; run: () => void }
    /** It can be dragged. */
    ondragstart?: (event: DragEvent) => void
    ondragend?: () => void
    lifted?: boolean
    /** What dropping here would do, while something that fits is dragged. */
    drop?: (edge: Edge) => Pick<Drop, 'label' | 'edge'> | undefined
    ondropped?: (edge: Edge) => void
    /** A message to write, in place of what is in the commit. */
    form?: Snippet
  }

  let {
    commit,
    note,
    noted,
    needs = false,
    replaced = false,
    open,
    ontoggle,
    onshow,
    onedit,
    action,
    choices = [],
    undo,
    ondragstart,
    ondragend,
    lifted = false,
    drop,
    ondropped,
    form
  }: Props = $props()

  const id = $props.id()
  const files = $derived(fold(commit.files))
  const acts = $derived(!!action || choices.some((group) => group.length))
  /** Where the pointer is while something is dragged over the row. */
  let over = $state.raw<{ edge: Edge }>()
  const dropping = $derived(over && drop?.(over.edge))
  const edgeOf = (event: DragEvent & { currentTarget: HTMLElement }) =>
    edgeAt(event.clientY, event.currentTarget.getBoundingClientRect())
</script>

<li>
  <!-- Whatever dragging does is in the row's buttons and menu too. -->
  <!-- svelte-ignore a11y_no_static_element_interactions -->
  <div
    class={[
      'row',
      dropping?.edge,
      { lifted, target: drop?.(undefined), over: dropping && !dropping.edge, acts }
    ]}
    draggable={!!ondragstart}
    {ondragstart}
    {ondragend}
    ondragover={(event) => {
      if (!drop?.(undefined)) return
      event.preventDefault()
      over = { edge: edgeOf(event) }
    }}
    ondragleave={(event) => {
      if (!event.currentTarget.contains(event.relatedTarget as Node | null)) over = undefined
    }}
    ondrop={(event) => {
      event.preventDefault()
      over = undefined
      ondropped?.(edgeOf(event))
    }}
  >
    <button
      type="button"
      class="main"
      title={commit.subject}
      aria-expanded={open}
      aria-controls={open ? id : undefined}
      onclick={ontoggle}
    >
      <Icon name="right" size={12} />
      <span class="subject">
        {#if replaced}<s>{commit.subject}</s>{:else}{commit.subject}{/if}
      </span>
    </button>
    {#if undo}
      <Button size="small" kind="plain" aria-label="Undo {undo.what}" onclick={undo.run}>
        Undo
      </Button>
    {/if}
    <span class="facts">
      <code>{shortSha(commit)}</code><span><Counts {...sum(files)} /></span>
    </span>
    {#if acts}
      <span class="action">
        {#if action}
          <Button size="small" kind="plain" onclick={action.run}>{action.label}</Button>
        {/if}
        {#if choices.length}<CommitMenu sha={commit.sha} subject={commit.subject} {choices} />{/if}
      </span>
    {/if}
    {#if dropping && !dropping.edge}<b>{dropping.label}</b>{/if}
  </div>
  {#if note}
    <p class={['note', { needs }]}>
      {note}
      {#if noted}<button type="button" onclick={noted.run}>{noted.label}</button>{/if}
    </p>
  {/if}

  {#if open}
    <div class="inside" {id}>
      {#if form}{@render form()}
      {:else}
        {#if commit.body}<p>{commit.body}</p>{/if}
        <ul>
          {#each files as { path, added, removed } (path)}
            <li>
              <span class="path" title={path}>{path}</span>
              <span><Counts {added} {removed} /></span>
            </li>
          {/each}
        </ul>
        <div class="buttons">
          <Button size="small" kind="plain" onclick={onshow}>Show changes</Button>
          {#if onedit}
            <Button size="small" kind="plain" onclick={onedit}>Edit message</Button>
          {/if}
        </div>
      {/if}
    </div>
  {/if}
</li>

<style>
  li {
    list-style: none;
  }

  .row {
    position: relative;
    display: flex;
    align-items: center;
    height: 34px;
    padding-right: 14px;
  }

  .row:hover {
    background: var(--hover);
  }

  .main {
    display: flex;
    flex: 1;
    align-items: center;
    gap: 6px;
    min-width: 0;
    height: 34px;
    padding-left: 14px;
    text-align: left;
  }

  .main:focus-visible {
    outline-offset: -2px;
  }

  .main :global(svg) {
    flex: none;
    color: var(--muted);
    transition: transform 0.12s;
  }

  .main[aria-expanded='true'] :global(svg) {
    transform: rotate(90deg);
  }

  .subject {
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  s,
  code {
    color: var(--muted);
  }

  code {
    font-size: 12px;
  }

  .facts {
    display: flex;
    flex: none;
    align-items: center;
    gap: 12px;
    margin-left: 12px;
    font-size: 12px;
    font-variant-numeric: tabular-nums;
  }

  .action {
    position: absolute;
    right: 3px;
    display: flex;
    opacity: 0;
  }

  .row:hover .action,
  .row:has(:focus-visible) .action,
  .row:has(:global([data-state='open'])) .action {
    opacity: 1;
  }

  .acts:hover .facts,
  .acts:has(:focus-visible) .facts,
  .acts:has(:global([data-state='open'])) .facts {
    visibility: hidden;
  }

  /* Every place a dragged row can go is marked. The one under the pointer says what will happen. */
  .lifted {
    opacity: 0.45;
  }

  .target {
    box-shadow: inset 0 0 0 1px var(--outline);
  }

  .over {
    background: var(--selected);
    box-shadow: inset 0 0 0 1px var(--accent);
  }

  /* Between two commits, a line shows where it goes. */
  .newer::after,
  .older::after {
    position: absolute;
    right: 0;
    left: 0;
    height: 2px;
    background: var(--accent);
    content: '';
    pointer-events: none;
  }

  .newer::after {
    top: -1px;
  }

  .older::after {
    bottom: -1px;
  }

  .over > :not(b) {
    visibility: hidden;
  }

  b {
    position: absolute;
    left: 32px;
    font-weight: 550;
    pointer-events: none;
  }

  p {
    margin: 0 0 8px;
    color: var(--soft);
    line-height: 20px;
    overflow-wrap: anywhere;
    white-space: pre-wrap;
  }

  .note {
    margin: -7px 14px 6px 32px;
    color: var(--muted);
    font-size: 12px;
    line-height: 18px;
  }

  .needs {
    color: var(--needs);
  }

  .note button {
    color: var(--text);
    text-decoration: underline;
    text-underline-offset: 2px;
  }

  .inside {
    padding: 2px 14px 12px 32px;
  }

  ul {
    margin: 0;
    padding: 0;
    color: var(--soft);
    font-variant-numeric: tabular-nums;
    line-height: 24px;
  }

  ul li {
    display: flex;
    gap: 12px;
    font-size: 12px;
  }

  .path {
    flex: 1;
    min-width: 0;
    overflow: hidden;
    font-size: 13px;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .buttons {
    display: flex;
    justify-content: space-between;
    margin: 8px -11px 0;
  }
</style>
