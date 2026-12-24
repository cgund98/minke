<script lang="ts">
  import Button from '../../components/ui/Button.svelte'
  import Counts from '../../components/ui/Counts.svelte'
  import Dot from '../../components/ui/Dot.svelte'
  import Icon from '../../components/ui/Icon.svelte'
  import Inline from '../../components/ui/Inline.svelte'
  import {
    canOpenPr,
    canRewrite,
    footOf,
    isCommitting,
    rowFor,
    rowOf,
    squashLabel,
    type Action,
    type BranchGit,
    type Ship,
    type Step,
    type Written
  } from '../../state/branch-steps'
  import { sum, type Branch, type Row, type Writing } from '../../state/branch.svelte'
  import type { Scope, Sidebar } from '../../state/sidebar.svelte'
  import { feedback, many } from '../../state/status'
  import type { Commit, CommitMessage } from '../../state/types'
  import CommitRow from './CommitRow.svelte'
  import { BRANCH_FIELD, BRANCH_STEP, focusBranch, focusBranchStep, focusTab } from './focus'
  import MessageFields from './MessageFields.svelte'
  import WindowBar from './WindowBar.svelte'
  import WindowBody from './WindowBody.svelte'

  interface Props {
    branch: Branch
    sidebar: Sidebar
    /** Does the steps. */
    git: BranchGit
  }

  let { branch, sidebar, git }: Props = $props()

  const locked = $derived(git.locked)
  /** Claude may still change files, so there is nothing to commit yet. */
  const working = $derived(locked && !branch.busy)
  const row = $derived(rowOf(branch))
  const foot = $derived(working ? undefined : footOf(branch))
  const newest = $derived(branch.commits.at(-1))
  const rewrites = $derived(canRewrite(branch) && !locked)
  const theirs = $derived(branch.problem?.kind === 'moved' ? branch.problem.commits : [])
  const isHooked = $derived(branch.problem?.kind === 'hook')
  const hooked = $derived(
    branch.problem?.kind === 'hook' && branch.problem.push ? 'push' : 'commit'
  )

  // A new version of a commit renews those after it, so the line goes under the oldest one that
  // origin does not have.
  const line = $derived.by(() => {
    const first = branch.commits.findIndex((commit) => branch.unpushed.includes(commit))
    return first < 0 ? branch.commits.length : first
  })
  const above = $derived(branch.commits.slice(line).toReversed())
  const below = $derived(branch.commits.slice(0, line).toReversed())

  const prWords = $derived.by(() => {
    const { pr, rest } = branch
    if (!pr) return ''
    if (pr.state !== 'open') return pr.state
    const news = rest.kind === 'review' ? feedback(rest) : ''
    if (news) return news
    return `${pr.draft ? 'draft' : 'open'}, ${pr.checks === 'running' ? 'checks running' : 'waiting for review'}`
  })

  /** What the person typed for the newest commit's message, until it is saved. */
  let edited = $state<Partial<CommitMessage>>({})
  /** The commit that it is for. */
  let editedFor = ''

  let page = $state<HTMLElement>()
  let dragged = $state<'files' | Commit>()

  /** What was pressed is gone while git runs, so the focus moves on to the next step. */
  async function act(done: Promise<unknown>) {
    await done
    const at = document.activeElement
    if (page?.isConnected && (at === document.body || page.contains(at))) await focusBranchStep()
  }

  function open(next: Row) {
    branch.open(next)
    void focusBranch()
  }

  function ship(steps: Ship) {
    const { shape, pr } = steps
    const message = pr ?? (shape && branch.messageOf(shape === 'one' ? 'one' : 'add'))
    // An empty first line is never sent. The field is shown instead.
    if (message && shape !== 'into' && !message.subject.trim())
      return open(pr ? 'pr' : shape === 'one' ? 'squash' : 'files')
    void act(git.ship(steps))
  }

  function go(step: Step) {
    if (locked) return
    if (step === 'fix') git.askToFix()
    else if (step === 'bring') void act(git.bringIn())
    else if (step === 'skip') void act(git.skipHook())
    else ship(step)
  }

  function press({ step, open: next }: Action) {
    if (step) return go(step)
    if (next === undefined) return
    branch.open(next)
    void (next === 'pr' ? focusBranch() : focusBranchStep())
  }

  // With one commit, squashing is the same, and keeps the text typed for it.
  const foldIn = () => ship({ shape: branch.commits.length === 1 ? 'one' : 'into' })
  const squash = () => ship({ shape: 'one' })

  function type(writing: Writing, change: Partial<CommitMessage>) {
    branch.typed[writing] = { ...branch.typed[writing], ...change }
  }

  const writeFor = (what: Written) =>
    git.writeMessage && ((signal: AbortSignal) => git.writeMessage!(what, signal))

  function edit() {
    if (newest?.sha !== editedFor) edited = {}
    editedFor = newest?.sha ?? ''
    open('edit')
  }

  async function save() {
    if (!newest) return
    const message = { subject: newest.subject, body: newest.body, ...edited }
    if (!message.subject.trim()) return void focusBranch()
    const before = newest.sha
    const saving = git.reword(message)
    await act(saving)
    const isSame = branch.commits.at(-1)?.sha === before
    if (await saving) {
      edited = {}
      // The message is as it was, so nothing has closed the form.
      if (isSame) branch.open(before)
    } else if (isSame && !isHooked) branch.open('edit') // A hook has its own way on.
  }

  function cancel() {
    edited = {}
    if (newest) branch.open(newest.sha)
  }

  function show(scope: Scope) {
    sidebar.scope = scope
    sidebar.scrolled.delete('changes')
    sidebar.show('changes')
    void focusTab('changes')
  }

  function drag(event: DragEvent, what: typeof dragged) {
    dragged = what
    event.dataTransfer?.setData('text/plain', '')
    // Below the pointer, so that the words of the place it goes to stay readable.
    event.dataTransfer?.setDragImage(event.currentTarget as HTMLElement, -14, -18)
  }

  function dropOn(commit: Commit) {
    if (!dragged || dragged === commit) return undefined
    if (dragged === 'files' && commit === newest)
      return { label: 'Fold into this commit', run: foldIn }
    return { label: `${squashLabel(branch)} into one`, run: squash }
  }
</script>

{#snippet fields(writing: Writing, label: string, step: Ship, id?: string)}
  <MessageFields
    {id}
    {label}
    message={branch.messageOf(writing)}
    disabled={locked}
    write={writing === 'pr' ? undefined : writeFor(writing)}
    oninput={(change) => type(writing, change)}
    onsubmit={() => go(step)}
  />
{/snippet}

{#snippet stopped(message: string, output = '')}
  <div class="inside" role="alert">
    <p class="label">{message}</p>
    {#if output}
      <!-- svelte-ignore a11y_no_noninteractive_tabindex -->
      <pre tabindex="0" role="region" aria-label="What Git said">{output}</pre>
    {/if}
  </div>
{/snippet}

{#snippet squashing()}
  <p class="label">Message after squashing</p>
  {@render fields('one', 'Commit message', { shape: 'one', push: true })}
{/snippet}

{#snippet editing()}
  {#if newest}
    <MessageFields
      id={BRANCH_FIELD}
      label="Message of this commit"
      message={{ subject: newest.subject, body: newest.body, ...edited }}
      write={locked ? undefined : writeFor('edit')}
      oninput={(change) => (edited = { ...edited, ...change })}
      onsubmit={() => void save()}
    />
    <div class="buttons">
      <Button size="small" kind="plain" onclick={cancel}>Cancel</Button>
      <Button size="small" disabled={locked} onclick={() => void save()}>Save message</Button>
    </div>
  {/if}
{/snippet}

{#snippet ours(commit: Commit)}
  {const last = $derived(commit === newest)}
  {const its = $derived(last && row === 'squash' ? 'squash' : rowFor(branch, commit))}
  {const changing = $derived(last && row === 'edit')}
  {const opened = $derived(row === its || changing)}
  <CommitRow
    {commit}
    note={commit.by &&
      `${commit.by}'s commit${branch.replaced.length ? ', kept by the next push' : ''}`}
    open={opened && !(working && its === 'squash')}
    ontoggle={() => branch.open(opened ? '' : its)}
    onshow={() => show(commit.sha)}
    onedit={last && !commit.by && branch.rewordable && !locked && !isHooked && !theirs.length
      ? edit
      : undefined}
    action={last && rewrites && branch.commits.length > 1
      ? { label: squashLabel(branch), run: squash }
      : undefined}
    undo={last && branch.undoable && !locked && !isHooked
      ? { what: branch.undoable, run: () => void act(git.undo()) }
      : undefined}
    ondragstart={rewrites && branch.commits.length > 1 ? (event) => drag(event, commit) : undefined}
    ondragend={() => (dragged = undefined)}
    lifted={dragged === commit}
    drop={dropOn(commit)}
    form={changing ? editing : its === 'squash' ? squashing : undefined}
  />
{/snippet}

{#snippet origins(commit: Commit, note: string, isTheirs: boolean)}
  <CommitRow
    {commit}
    {note}
    needs={isTheirs}
    replaced={!isTheirs}
    open={row === commit.sha}
    ontoggle={() => branch.open(row === commit.sha ? '' : commit.sha)}
    onshow={() => show(commit.sha)}
  />
{/snippet}

<WindowBar>
  <span class="name" title={branch.name}>
    {branch.name} <span class="arrow">→</span>
    {branch.base}
  </span>
  {#snippet end()}
    {branch.commits.length ? many(branch.commits.length, 'commit') : 'No commits yet'}
  {/snippet}
</WindowBar>

<WindowBody {sidebar} id="branch">
  <div class="page" bind:this={page}>
    {#if branch.blocked}<p class="label blocked" role="status">{branch.blocked}</p>{/if}
    {#if branch.problem?.kind === 'failed'}
      {@render stopped(branch.problem.message, branch.problem.output)}
    {:else if branch.problem?.kind === 'moved' && branch.problem.conflict}
      {@render stopped(branch.problem.conflict)}
    {/if}

    {#if branch.files.length}
      <!-- Dragging it is the same as its button. -->
      <div
        class={['files', { acts: rewrites, lifted: dragged === 'files' }]}
        role="group"
        aria-label="Uncommitted changes"
        draggable={rewrites}
        ondragstart={(event) => drag(event, 'files')}
        ondragend={() => (dragged = undefined)}
      >
        <button
          type="button"
          class="open"
          title="Show in Changes"
          onclick={() => show('uncommitted')}
        >
          <Icon name="changes" size={14} />{many(branch.files.length, 'file')} changed
        </button>
        <span class="counts"><Counts {...sum(branch.files)} /></span>
        {#if rewrites}
          <span class="fold">
            <Button size="small" kind="plain" onclick={foldIn}>Fold into last commit</Button>
          </span>
        {/if}
      </div>
    {/if}

    {#if branch.problem?.kind === 'hook'}
      <div class="inside">
        <div role="alert">
          <p class="label">
            {hooked === 'push'
              ? 'A hook stopped the push. Your commits are kept.'
              : 'A hook stopped the commit. Your message is kept.'}
          </p>
          <!-- svelte-ignore a11y_no_noninteractive_tabindex -->
          <pre tabindex="0" role="region" aria-label="Hook output">{branch.problem.output}</pre>
        </div>
        <div class="buttons end">
          <Button size="small" kind="second" disabled={locked} onclick={() => go('skip')}>
            {hooked === 'push' ? 'Push' : 'Commit'} without the hook
          </Button>
          <Button id={BRANCH_STEP} size="small" disabled={locked} onclick={() => go('fix')}>
            Ask Claude to fix
          </Button>
        </div>
      </div>
    {:else if isCommitting(branch) && !working}
      <div class="inside">
        {@render fields('add', 'Commit message', { shape: 'add' }, BRANCH_FIELD)}
        <div class="buttons end">
          <!-- What sends it, at the bottom, is the bright one. -->
          <Button
            id={foot ? undefined : BRANCH_STEP}
            size="small"
            kind={foot ? 'second' : 'primary'}
            disabled={locked}
            onclick={() => go({ shape: 'add' })}
          >
            Commit
          </Button>
        </div>
      </div>
    {/if}

    {#if above.length}
      <ul aria-label="Commits to push">
        {#each above as commit (commit.sha)}{@render ours(commit)}{/each}
      </ul>
    {/if}

    {#if branch.remote}
      {const creating = $derived(row === 'pr' && canOpenPr(branch) && !working)}
      <div class="line">
        On origin
        {#if branch.pr}
          <button
            type="button"
            onclick={() => {
              sidebar.show('pr')
              void focusTab('pr')
            }}
          >
            <b>PR #{branch.pr.number}</b>
            {prWords}
          </button>
        {:else}
          <button
            type="button"
            aria-expanded={creating}
            disabled={!canOpenPr(branch) || locked}
            onclick={() => branch.open(creating ? '' : 'pr')}
          >
            {creating ? 'New pull request' : 'No pull request yet'}
          </button>
        {/if}
      </div>
      {#if creating}
        <div class="inside pr">
          {@render fields(
            'pr',
            'Pull request title',
            { pr: { ...branch.messageOf('pr'), draft: branch.draft } },
            BRANCH_FIELD
          )}
          <label>
            <input type="checkbox" disabled={locked} bind:checked={branch.draft} />Open as a draft
          </label>
        </div>
      {/if}
      <ul aria-label="Commits on origin">
        {#each theirs.toReversed() as commit (commit.sha)}
          {@render origins(commit, `Pushed by ${commit.by}, not in your copy yet`, true)}
        {/each}
        {#each below as commit (commit.sha)}{@render ours(commit)}{/each}
        {#each branch.replaced.toReversed() as commit (commit.sha)}
          {@render origins(commit, 'On origin, replaced by the next push', false)}
        {/each}
      </ul>
    {/if}

    <div class="base">{branch.base}</div>
  </div>
</WindowBody>

<!-- What sending does, then the button that does it. -->
{#if branch.busy}
  <div class="foot">
    <p class="busy" role="status"><Dot kind="working" />{branch.busy}</p>
  </div>
{:else if foot}
  <div class="foot">
    <p><Inline text={foot.words} /></p>
    <div class="buttons">
      {#if foot.other}
        <Button size="small" kind="second" onclick={() => foot.other && press(foot.other)}>
          {foot.other.label}
        </Button>
      {/if}
      {#if foot.main}
        {const main = $derived(foot.main)}
        <Button id={BRANCH_STEP} size="small" onclick={() => press(main)}>{main.label}</Button>
      {/if}
    </div>
  </div>
{/if}

<style>
  .name {
    overflow: hidden;
    text-overflow: ellipsis;
  }

  .arrow {
    color: var(--muted);
  }

  .page {
    padding: 6px 0 16px;
  }

  ul {
    margin: 0;
    padding: 0;
  }

  .files {
    position: relative;
    display: flex;
    align-items: center;
    height: 34px;
    padding-right: 14px;
  }

  .files:hover {
    background: var(--hover);
  }

  .lifted {
    opacity: 0.45;
  }

  .open {
    display: flex;
    flex: 1;
    align-items: center;
    gap: 6px;
    height: 34px;
    padding-left: 12px;
    text-align: left;
  }

  .open:focus-visible {
    outline-offset: -2px;
  }

  .open :global(svg) {
    color: var(--muted);
  }

  .counts {
    font-size: 12px;
    font-variant-numeric: tabular-nums;
  }

  /* Takes the place of the counts when the row is pointed at or focused. */
  .fold {
    position: absolute;
    right: 3px;
    display: flex;
    opacity: 0;
  }

  .files:hover .fold,
  .files:has(:focus-visible) .fold {
    opacity: 1;
  }

  .acts:hover .counts,
  .acts:has(:focus-visible) .counts {
    visibility: hidden;
  }

  .inside {
    padding: 2px 14px 12px 32px;
  }

  .pr {
    padding-left: 14px;
  }

  .label {
    margin: 0 0 6px;
    color: var(--muted);
    font-size: 12px;
  }

  .buttons {
    display: flex;
    justify-content: space-between;
    gap: 6px;
    margin-top: 8px;
  }

  .end {
    justify-content: flex-end;
  }

  label {
    display: flex;
    align-items: center;
    gap: 7px;
    width: fit-content;
    margin-top: 8px;
    color: var(--soft);
    cursor: pointer;
  }

  input {
    width: 13px;
    height: 13px;
    margin: 0;
    accent-color: var(--button);
  }

  pre {
    margin: 0;
    padding: 9px 12px;
    border-radius: 8px;
    background: var(--field);
    color: var(--soft);
    font: 12px/19px var(--mono);
    overflow-wrap: anywhere;
    white-space: pre-wrap;
  }

  /* Everything under it is on origin. */
  .line {
    display: flex;
    align-items: center;
    gap: 10px;
    height: 34px;
    margin-top: 4px;
    padding: 0 7px 0 14px;
    color: var(--muted);
    font-size: 12px;
  }

  .line::before {
    flex: 1;
    order: 1;
    height: 1px;
    background: var(--outline);
    content: '';
  }

  .line button {
    flex: none;
    order: 2;
    height: 24px;
    padding: 0 7px;
    border-radius: 5px;
    color: var(--soft);
  }

  .line button:enabled:hover {
    background: var(--selected);
    color: var(--text);
  }

  b {
    color: var(--text);
    font-weight: 550;
  }

  .base {
    height: 34px;
    padding-left: 32px;
    color: var(--muted);
    line-height: 34px;
  }

  .foot {
    display: flex;
    flex: none;
    flex-wrap: wrap;
    align-items: center;
    gap: 8px 14px;
    min-height: 40px;
    padding: 9px 14px;
    border-top: 1px solid var(--line);
    background: var(--bar);
  }

  .foot p {
    flex: 1 1 170px;
    margin: 0;
    color: var(--soft);
    font-size: 12px;
    line-height: 18px;
  }

  .foot p :global(code) {
    color: inherit;
    font-size: 12px;
  }

  .foot .busy {
    display: flex;
    align-items: center;
    gap: 9px;
  }

  .foot .buttons {
    margin: 0 0 0 auto;
  }
</style>
