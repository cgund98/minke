<script lang="ts">
  import Button from '../../components/ui/Button.svelte'
  import Counts from '../../components/ui/Counts.svelte'
  import Icon from '../../components/ui/Icon.svelte'
  import Inline from '../../components/ui/Inline.svelte'
  import {
    canOpenReview,
    canRewrite,
    footOf,
    isCommitting,
    rowFor,
    rowOf,
    squashLabel,
    type Action,
    type BranchGit,
    type Edit,
    type Ship,
    type Step,
    type Written
  } from '../../state/branch-steps'
  import { dropOf, type Edge } from '../../state/commit-drop'
  import { sum, type Branch, type Row, type Writing } from '../../state/branch.svelte'
  import type { Scope, Sidebar } from '../../state/sidebar.svelte'
  import { feedback, many, waitsFor } from '../../state/status'
  import type { Commit, CommitMessage } from '../../state/types'
  import BranchFoot from './BranchFoot.svelte'
  import { commitMenuId, type Choices } from './CommitMenu.svelte'
  import CommitRow from './CommitRow.svelte'
  import {
    BRANCH_FIELD,
    BRANCH_REBASE,
    BRANCH_STEP,
    focusBranch,
    focusBranchStep,
    focusIn,
    focusTab
  } from './focus'
  import MessageFields from './MessageFields.svelte'
  import SourceBranch from './SourceBranch.svelte'
  import SourceMenu from './SourceMenu.svelte'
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
  const isHooked = $derived(branch.problem?.kind === 'hook')
  const rewrites = $derived(canRewrite(branch) && !locked)
  /** Whether any commit can be changed, not only the newest. */
  const changes = $derived(!!git.edit && branch.changeable && !locked && !isHooked)
  const theirs = $derived(branch.problem?.kind === 'moved' ? branch.problem.commits : [])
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

  const reviewWords = $derived.by(() => {
    const { review } = branch
    if (!review) return ''
    if (review.state !== 'open') return review.state
    const news = feedback(branch.news)
    if (news) return news
    return [review.draft ? 'draft' : 'open', waitsFor(review)].filter(Boolean).join(', ')
  })

  const undo = $derived(
    branch.undoable && !locked && !isHooked
      ? { what: branch.undoable.what, run: () => void act(git.undo()) }
      : undefined
  )
  /** Whether another source branch can be picked. */
  const canMove = $derived(!!git.rebase && branch.changeable && !locked)
  /** How many commits on origin have a newer version here. */
  const older = $derived(branch.replaced.length - branch.vanishing.length)

  /** What the person typed for a commit's message, until it is saved. */
  let edited = $state<Partial<CommitMessage>>({})
  /** The commit that it is for. */
  let editedFor = ''

  let page = $state<HTMLElement>()
  let dragged = $state<'files' | Commit>()

  /** What was pressed is gone while git runs, so the focus moves on to the next step. */
  async function act(done: Promise<unknown>, next: () => Promise<void> = focusBranchStep) {
    await done
    const at = document.activeElement
    if (page?.isConnected && (at === document.body || page.contains(at))) await next()
  }

  function change(edit: Edit) {
    if (!git.edit) return
    // The commit has another hash now. Its menu can move it on.
    const next = () => focusIn(commitMenuId(branch.undoable?.commit ?? ''))
    void act(git.edit(edit), edit.action === 'move' ? next : undefined)
  }

  /** What the ⋯ of a commit has. `place` counts from the newest, which is 0. */
  function choicesOf(commit: Commit, place: number): Choices {
    if (!changes) return []
    const { commits, files } = branch
    const { sha } = commit
    const older = commits[commits.length - 2 - place]
    const isNewest = place === 0
    return [
      [
        { label: 'Edit message', run: () => edit(commit) },
        ...(older
          ? [
              {
                label: 'Squash into commit below',
                run: () => change({ action: 'squash_into', commit: sha, target: older.sha })
              }
            ]
          : []),
        ...(files.length && !isNewest
          ? [
              {
                label: 'Fold changes into this',
                run: () => change({ action: 'fold_into', commit: sha })
              }
            ]
          : [])
      ],
      [
        ...(isNewest
          ? []
          : [
              {
                label: 'Move up',
                run: () => change({ action: 'move', commit: sha, position: place - 1 })
              }
            ]),
        ...(older
          ? [
              {
                label: 'Move down',
                run: () => change({ action: 'move', commit: sha, position: place + 1 })
              }
            ]
          : [])
      ],
      [
        ...(isNewest
          ? [{ label: 'Uncommit', run: () => change({ action: 'uncommit', commit: sha }) }]
          : []),
        ...(commits.length > 1
          ? [
              {
                label: 'Drop commit',
                danger: true,
                run: () => change({ action: 'drop', commit: sha })
              }
            ]
          : [])
      ]
    ]
  }

  function rebase(base?: string) {
    if (git.rebase) void act(git.rebase(base))
  }

  function open(next: Row) {
    branch.open(next)
    void focusBranch()
  }

  function ship(steps: Ship) {
    const { shape, review } = steps
    const message = review ?? (shape && branch.messageOf(shape === 'one' ? 'one' : 'add'))
    // An empty first line is never sent. The field is shown instead.
    if (message && shape !== 'into' && !message.subject.trim())
      return open(review ? 'review' : shape === 'one' ? 'squash' : 'files')
    void act(git.ship(steps))
  }

  function go(step: Step) {
    if (step === 'cancel') {
      if (git.cancelRebase) void act(git.cancelRebase(), () => focusIn(BRANCH_REBASE))
      return
    }
    if (locked) return
    if (step === 'fix') git.askToFix()
    else if (step === 'bring') void act(git.bringIn())
    else if (step === 'skip') void act(git.skipHook())
    else if (step === 'resolve') git.askToResolve?.()
    else if (step === 'continue') void (git.continueRebase && act(git.continueRebase()))
    else ship(step)
  }

  function press({ step, open: next }: Action) {
    if (step) return go(step)
    if (next === undefined) return
    branch.open(next)
    void (next === 'review' ? focusBranch() : focusBranchStep())
  }

  // With one commit, squashing is the same, and keeps the text typed for it.
  const foldIn = () => ship({ shape: branch.commits.length === 1 ? 'one' : 'into' })
  const squash = () => ship({ shape: 'one' })

  function type(writing: Writing, change: Partial<CommitMessage>) {
    branch.typed[writing] = { ...branch.typed[writing], ...change }
  }

  const writeFor = (what: Written) =>
    git.writeMessage && ((signal: AbortSignal) => git.writeMessage!(what, signal))

  function edit({ sha }: Commit) {
    if (sha !== editedFor) edited = {}
    editedFor = sha
    open(`edit:${sha}`)
  }

  async function save({ sha, subject, body }: Commit) {
    const message = { subject, body, ...edited }
    if (!message.subject.trim()) return void focusBranch()
    const saving = git.reword(sha, message)
    await act(saving)
    const isSame = branch.commits.some((commit) => commit.sha === sha)
    if (await saving) {
      edited = {}
      // The message is as it was, so nothing has closed the form.
      if (isSame) branch.open(sha)
    } else if (isSame && !isHooked) branch.open(`edit:${sha}`) // A hook has its own way on.
  }

  function cancel({ sha }: Commit) {
    edited = {}
    branch.open(sha)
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

  function dropOn(commit: Commit, edge: Edge) {
    if (!dragged) return undefined
    const drop = dropOf(branch.commits, dragged, commit, edge)
    // Without single changes, all commits become one.
    if (!drop || git.edit || (dragged === 'files' && commit === newest)) return drop
    return { ...drop, label: `${squashLabel(branch)} into one`, edge: undefined }
  }

  function dropped(commit: Commit, edge: Edge) {
    const drop = dropOn(commit, edge)
    const isFold = dragged === 'files' && commit === newest
    dragged = undefined // The row is gone before it could end the dragging itself.
    if (!drop || locked) return
    if (isFold) foldIn()
    else if (git.edit) change(drop.edit)
    else squash()
  }

  function noteOf(commit: Commit): string | undefined {
    const { paused } = branch
    if (paused?.commit === commit.sha) {
      const names = paused.files.map((path) => path.split('/').at(-1)).join(', ')
      if (!names) return 'Its conflict is resolved.'
      return `Conflicts ${paused.base ? `with ${paused.base} ` : ''}in ${names}.`
    }
    if (!commit.by) return undefined
    return `${commit.by}'s commit${branch.replaced.length ? ', kept by the next push' : ''}`
  }
</script>

{#snippet fields(writing: Writing, label: string, step: Ship, id?: string)}
  <MessageFields
    {id}
    {label}
    message={branch.messageOf(writing)}
    disabled={locked}
    write={writeFor(writing)}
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

{#snippet editing(commit: Commit)}
  <MessageFields
    id={BRANCH_FIELD}
    label="Message of this commit"
    message={{ subject: commit.subject, body: commit.body, ...edited }}
    write={locked || commit !== newest ? undefined : writeFor('edit')}
    oninput={(change) => (edited = { ...edited, ...change })}
    onsubmit={() => void save(commit)}
  />
  <div class="buttons">
    <Button size="small" kind="plain" onclick={() => cancel(commit)}>Cancel</Button>
    <Button size="small" disabled={locked} onclick={() => void save(commit)}>Save message</Button>
  </div>
{/snippet}

{#snippet ours(commit: Commit)}
  {const last = $derived(commit === newest)}
  {const its = $derived(last && row === 'squash' ? 'squash' : rowFor(branch, commit))}
  {const changing = $derived(row === `edit:${commit.sha}`)}
  {const place = $derived(branch.commits.length - 1 - branch.commits.indexOf(commit))}
  {const canLift = $derived((git.edit ? changes : rewrites) && branch.commits.length > 1)}
  {const opened = $derived(row === its || changing)}
  <CommitRow
    {commit}
    note={noteOf(commit)}
    needs={branch.paused?.commit === commit.sha && !!branch.paused.files.length}
    noted={branch.paused?.commit === commit.sha
      ? {
          label: branch.paused.files.length ? 'Show conflict' : 'Show the result',
          run: () => show('conflict')
        }
      : undefined}
    open={opened && !(working && its === 'squash')}
    ontoggle={() => branch.open(opened ? '' : its)}
    onshow={() => show(commit.sha)}
    onedit={changes ||
    (last && !commit.by && branch.rewordable && !locked && !isHooked && !theirs.length)
      ? () => edit(commit)
      : undefined}
    action={last && rewrites && branch.commits.length > 1
      ? { label: squashLabel(branch), run: squash }
      : undefined}
    choices={choicesOf(commit, place)}
    undo={branch.undoable?.commit === commit.sha ? undo : undefined}
    ondragstart={canLift ? (event) => drag(event, commit) : undefined}
    ondragend={() => (dragged = undefined)}
    lifted={dragged === commit}
    drop={dragged && ((edge) => dropOn(commit, edge))}
    ondropped={(edge) => dropped(commit, edge)}
    form={changing ? editForm : its === 'squash' ? squashing : undefined}
  />
  {#snippet editForm()}{@render editing(commit)}{/snippet}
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
    {#if !canMove}{branch.base}{/if}
  </span>
  {#if canMove && git.sources}
    <SourceMenu
      base={branch.base}
      moves={!!branch.commits.length}
      sources={() => git.sources!()}
      onpick={rebase}
    />
  {/if}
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

    {#if branch.files.length && !branch.paused}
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
      {const creating = $derived(row === 'review' && canOpenReview(branch) && !working)}
      <div class="line">
        On origin
        {#if branch.review}
          <button
            type="button"
            onclick={() => {
              sidebar.show('review')
              void focusTab('review')
            }}
          >
            <b>Review {branch.review.reference}</b>
            {reviewWords}
          </button>
        {/if}
        {#if !branch.review || branch.review.state === 'closed'}
          <button
            type="button"
            aria-expanded={creating}
            disabled={!canOpenReview(branch) || locked}
            onclick={() => branch.open(creating ? '' : 'review')}
          >
            {creating || branch.review ? 'New code review' : 'No code review yet'}
          </button>
        {/if}
      </div>
      {#if branch.reviewHint && !branch.hasCodeReviews}
        <p class="label hint"><Inline text={branch.reviewHint} /></p>
      {/if}
      {#if creating}
        <div class="inside review">
          {@render fields(
            'review',
            'Code review title',
            { review: { ...branch.messageOf('review'), draft: branch.draft } },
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
        {#each branch.vanishing.toReversed() as commit (commit.sha)}
          {@render origins(commit, 'On origin, replaced by the next push', false)}
        {/each}
      </ul>
      {#if older}
        <p class="label older">
          Origin has {older === 1 ? 'an older version' : 'older versions'} of {many(
            older,
            'commit'
          )}, replaced by the next push
        </p>
      {/if}
    {/if}

    <SourceBranch
      {branch}
      open={row === 'base'}
      ontoggle={() => branch.open(row === 'base' ? '' : 'base')}
      onrebase={git.rebase && changes ? () => rebase() : undefined}
      undo={branch.undoable && !branch.undoable.commit ? undo : undefined}
    />
  </div>
</WindowBody>

<BranchFoot busy={branch.busy} {foot} onpress={press} />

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

  .review {
    padding-left: 14px;
  }

  .label {
    margin: 0 0 6px;
    color: var(--muted);
    font-size: 12px;
  }

  .hint {
    padding: 0 14px;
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

  .older {
    margin: 4px 14px 6px 32px;
  }
</style>
