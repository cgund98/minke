<script lang="ts">
  import Button from '../../components/ui/Button.svelte'
  import Dot from '../../components/ui/Dot.svelte'
  import Icon from '../../components/ui/Icon.svelte'
  import type { PullItem, SampleSession } from '../../state/types'
  import type { SampleWorkspace } from '../../mock/workspace.svelte'
  import Blank from './Blank.svelte'
  import { focusBranch } from './focus'
  import WindowBar from './WindowBar.svelte'
  import WindowBody from './WindowBody.svelte'

  let { workspace, session }: { workspace: SampleWorkspace; session: SampleSession } = $props()

  const sidebar = $derived(session.sidebar)
  const branch = $derived(session.branch)
  const pr = $derived(branch.pr)
  const fresh = $derived(branch.fresh)
  const sent = $derived(pr?.items.filter((item) => item.sent) ?? [])
  const picked = $derived(fresh.filter(({ id }) => !branch.skipped.has(id)))
  const title = $derived.by(() => {
    if (pr?.state === 'merged') return 'Merged'
    if (pr?.state === 'approved') return 'Approved'
    if (pr?.draft) return 'Draft'
    return fresh.length ? 'Changes requested' : 'Open, waiting for review'
  })
</script>

{#snippet about(item: PullItem)}
  <span class="top">
    <b>{item.from}</b>
    {item.kind === 'check' ? 'failed ' : ''}{item.when}{item.sent ? ' · sent to Claude' : ''}
  </span>
  <code>{item.file}:{item.line}</code>
  <span>{item.text}</span>
{/snippet}

{#if pr}
  <WindowBar>
    <span class="title" title={pr.title}>{pr.title}</span>
    {#snippet end()}#{pr.number}{/snippet}
  </WindowBar>
  <WindowBody {sidebar} id="pr">
    <div class="page">
      <p class="state">{title}</p>

      <section>
        <h3>Checks</h3>
        <p class="check">
          {#if pr.checks === 'running'}<Dot kind="working" />6 running
          {:else if pr.checks === 'failed'}
            <span class="bad"><Icon name="failed" size={14} /></span>1 failed
            <span class="dim">5 passed</span>
          {:else}<span class="good"><Icon name="check" size={14} /></span>6 passed{/if}
        </p>
      </section>

      {#if fresh.length}
        <section>
          <h3>New feedback</h3>
          <form
            onsubmit={(event) => {
              event.preventDefault()
              workspace.sendFeedback(
                session,
                picked.map(({ id }) => id)
              )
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
              <Button
                type="submit"
                size="compact"
                disabled={!picked.length || workspace.git.locked(session)}
              >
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
    No pull request yet.
    {branch.remote ? '' : 'It can be created once the branch is pushed.'}
    <span class="open">
      <Button
        kind="second"
        size="compact"
        onclick={() => {
          sidebar.show('branch')
          void focusBranch()
        }}
      >
        Open Branch
      </Button>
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
