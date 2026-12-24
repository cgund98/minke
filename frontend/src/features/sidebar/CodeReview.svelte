<script lang="ts">
  import Button from '../../components/ui/Button.svelte'
  import Dot from '../../components/ui/Dot.svelte'
  import Icon from '../../components/ui/Icon.svelte'
  import Inline from '../../components/ui/Inline.svelte'
  import type { Branch } from '../../state/branch.svelte'
  import type { Sidebar } from '../../state/sidebar.svelte'
  import type { ReviewItem } from '../../state/types'
  import Blank from './Blank.svelte'
  import { focusBranch } from './focus'
  import WindowBar from './WindowBar.svelte'
  import WindowBody from './WindowBody.svelte'

  interface Props {
    branch: Branch
    sidebar: Sidebar
    /** Nothing can be sent while Claude or Git works. */
    locked: boolean
    /** Sends the feedback with these IDs to Claude. */
    onsend: (ids: string[]) => void
    /** Shows the code review in the browser. */
    onhost: () => void
    /** What is missing for code reviews, or why this one may be out of date. */
    hint?: string
    /** Why the last thing asked of the host did not work. */
    problem?: string
    /** Tries that again. */
    onretry?: () => void
  }

  let { branch, sidebar, locked, onsend, onhost, hint, problem, onretry }: Props = $props()

  const review = $derived(branch.review)
  const fresh = $derived(branch.fresh)
  const sent = $derived(review?.items.filter((item) => item.sent) ?? [])
  const picked = $derived(fresh.filter(({ id }) => !branch.skipped.has(id)))
  const title = $derived.by(() => {
    if (review?.state === 'merged') return 'Merged'
    if (review?.state === 'closed') return 'Closed'
    if (review?.draft) return 'Draft'
    if (fresh.length) return 'Changes requested'
    if (review?.state === 'approved') return 'Approved'
    return review?.awaited ? 'Open, waiting for review' : 'Open'
  })

  function openBranch() {
    sidebar.show('branch')
    void focusBranch()
  }

  const placeOf = ({ file, line }: ReviewItem) => (line ? `${file}:${line}` : `${file}, outdated`)
</script>

{#snippet about(item: ReviewItem)}
  <span class="top">
    <b>{item.from}</b>
    {item.kind === 'check' ? 'failed ' : ''}{item.when}{item.outside
      ? ' · outside the project'
      : ''}{item.sent ? ' · sent to Claude' : ''}
  </span>
  {#if item.file}<code>{placeOf(item)}</code>{/if}
  <span>{item.text}</span>
{/snippet}

{#if review}
  <WindowBar>
    <span class="title" title={review.title}>{review.title}</span>
    {#snippet end()}
      {review.reference}
      <Button kind="second" size="small" onclick={onhost}>Open on {review.host}</Button>
    {/snippet}
  </WindowBar>
  <WindowBody {sidebar} id="review">
    <div class="page">
      <p class="state">{title}</p>
      {#if review.needsRebase && review.state !== 'merged' && review.state !== 'closed'}
        <p class="rebase">
          {review.needsRebase === 'conflicts'
            ? `Conflicts with ${branch.base}. Rebase in Branch.`
            : `${branch.base} has new commits. Rebase in Branch.`}
          <Button kind="second" size="small" onclick={openBranch}>Open Branch</Button>
        </p>
      {/if}
      {#if hint}<p class="hint"><Inline text={hint} /></p>{/if}
      {#if problem}
        <p class="problem" role="alert">
          {problem}
          {#if onretry}
            <Button kind="second" size="small" onclick={onretry}>Try again</Button>
          {/if}
        </p>
      {/if}

      <section>
        <h3>Checks</h3>
        <p class="check">
          {#if review.checks.running}<Dot kind="working" />{review.checks.running} running{/if}
          {#if review.checks.failed}
            <span class="bad"><Icon name="failed" size={14} /></span>{review.checks.failed} failed
            <span class="dim">{review.checks.passed} passed</span>
          {:else if review.checks.passed}
            <span class="good"><Icon name="check" size={14} /></span>{review.checks.passed} passed
          {:else if !review.checks.running}
            <span class="dim">{review.checks.waiting ? 'None has reported yet' : 'None'}</span>
          {/if}
        </p>
        {#if review.checks.failing?.length}
          <ul>
            {#each review.checks.failing as name, index (index)}<li>{name}</li>{/each}
          </ul>
        {/if}
      </section>

      {#if fresh.length}
        <section>
          <h3>New feedback</h3>
          <form
            onsubmit={(event) => {
              event.preventDefault()
              onsend(picked.map(({ id }) => id))
            }}
          >
            {#each fresh as item (item.id)}
              <label class="item">
                <input
                  type="checkbox"
                  bind:checked={
                    () => !branch.skipped.has(item.id),
                    (on) => void (on ? branch.skipped.delete(item.id) : branch.skipped.add(item.id))
                  }
                />
                <span class="text">{@render about(item)}</span>
              </label>
            {/each}
            <div class="send">
              <Button type="submit" size="compact" disabled={!picked.length || locked}>
                {picked.length ? `Send ${picked.length} to Claude` : 'Send to Claude'}
              </Button>
            </div>
          </form>
        </section>
      {/if}

      {#if sent.length}
        <section>
          <h3>Earlier feedback</h3>
          {#each sent as item (item.id)}
            <div class="item">
              <span class="good"><Icon name="check" size={14} /></span>
              <span class="text">{@render about(item)}</span>
            </div>
          {/each}
        </section>
      {:else if !fresh.length}
        <section>
          <h3>Comments</h3>
          <p class="dim">
            None yet. New ones appear here, and the session is marked in the navbar.
          </p>
        </section>
      {/if}
    </div>
  </WindowBody>
{:else}
  <Blank>
    No code review yet.
    {#if hint}<Inline text={hint} />
    {:else if !branch.remote}It can be created once the branch is pushed.{/if}
    <span class="open">
      <Button kind="second" size="compact" onclick={openBranch}>Open Branch</Button>
    </span>
  </Blank>
{/if}

<style>
  .title {
    overflow: hidden;
    text-overflow: ellipsis;
  }

  .page {
    max-width: 648px;
    padding: 14px;
  }

  p {
    margin: 0;
  }

  .state {
    font-weight: 550;
  }

  section {
    margin-top: 20px;
  }

  h3 {
    margin: 0 0 6px;
    color: var(--muted);
    font-size: 12px;
    font-weight: 500;
  }

  .check {
    display: flex;
    align-items: center;
    gap: 8px;
  }

  .hint {
    margin-top: 10px;
    color: var(--soft);
  }

  .rebase,
  .problem {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 10px;
    margin-top: 10px;
  }

  .problem {
    color: var(--del);
  }

  ul {
    margin: 6px 0 0;
    padding: 0 0 0 22px;
    color: var(--soft);
  }

  .good {
    color: var(--add);
  }

  .bad {
    color: var(--del);
  }

  .dim,
  .top {
    color: var(--muted);
  }

  .item {
    display: flex;
    align-items: flex-start;
    gap: 10px;
    padding: 10px 0;
    border-top: 1px solid var(--line);
    border-radius: 0;
  }

  .item > :first-child {
    flex: none;
    margin: 3px 0 0;
  }

  label {
    cursor: pointer;
  }

  input {
    width: 14px;
    height: 14px;
    accent-color: var(--button);
  }

  .text {
    display: grid;
    gap: 3px;
    min-width: 0;
    overflow-wrap: anywhere;
    white-space: pre-line;
  }

  b {
    color: var(--text);
    font-weight: 550;
  }

  code {
    color: var(--code);
    font-size: 12px;
  }

  .send {
    display: flex;
    justify-content: flex-end;
    padding-top: 10px;
    border-top: 1px solid var(--line);
  }

  .open {
    display: block;
    margin-top: 14px;
  }
</style>
