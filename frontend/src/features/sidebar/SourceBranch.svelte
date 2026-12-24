<script lang="ts">
  import Button from '../../components/ui/Button.svelte'
  import Icon from '../../components/ui/Icon.svelte'
  import type { Branch } from '../../state/branch.svelte'
  import { many } from '../../state/status'
  import { BRANCH_REBASE } from './focus'

  interface Props {
    branch: Branch
    open: boolean
    ontoggle: () => void
    /** Without it, the branch cannot go onto what is new. */
    onrebase?: () => void
    undo?: { what: string; run: () => void }
  }

  /** The last row of Branch: the source branch, with what is new on it. */
  let { branch, open, ontoggle, onrebase, undo }: Props = $props()

  const id = $props.id()
  const { base, behind, behindCount } = $derived(branch)
  const more = $derived(behindCount - behind.length)
  /** The window says the rest itself: that git is blocked, or who has pushed. */
  const why = $derived(
    branch.blocked || branch.paused || branch.problem?.kind === 'moved' ? '' : branch.fixed
  )
</script>

<section aria-label="Source branch">
  <div class={['row', { plain: !behindCount }]}>
    {#if behindCount}
      <button
        type="button"
        aria-expanded={open}
        aria-controls={open ? id : undefined}
        onclick={ontoggle}
      >
        <Icon name="right" size={12} />
        <span class="name">{base}</span>
        <span class="new">{many(behindCount, 'new commit')}</span>
      </button>
    {:else}<span class="name">{base}</span>{/if}
    {#if undo}
      <Button size="small" kind="plain" aria-label="Undo {undo.what}" onclick={undo.run}>
        Undo
      </Button>
    {/if}
    {#if behindCount && onrebase}
      <Button id={BRANCH_REBASE} size="small" kind="second" onclick={onrebase}>Rebase</Button>
    {/if}
  </div>
  {#if why}<p>{why}</p>{/if}
  {#if open && behindCount}
    <ul {id}>
      {#each behind as commit (commit.sha)}
        <li>
          <span title={commit.subject}>{commit.subject}</span><small>{commit.by ?? 'You'}</small>
        </li>
      {/each}
      {#if more > 0}<li><small>and {more} more</small></li>{/if}
    </ul>
  {/if}
</section>

<style>
  .row {
    display: flex;
    align-items: center;
    height: 34px;
    padding-right: 7px;
    color: var(--muted);
  }

  /* Its outline ends where the numbers above it do. Undo has no outline, so its text does. */
  .row > :global(.second) {
    margin-right: 7px;
  }

  .plain {
    padding-left: 32px;
  }

  button {
    display: flex;
    flex: 1;
    align-items: center;
    gap: 6px;
    min-width: 0;
    height: 34px;
    padding-left: 14px;
    text-align: left;
  }

  button:focus-visible {
    outline-offset: -2px;
  }

  button :global(svg) {
    flex: none;
    transition: transform 0.12s;
  }

  [aria-expanded='true'] :global(svg) {
    transform: rotate(90deg);
  }

  .name {
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .plain .name {
    flex: 1;
  }

  .new {
    flex: none;
    margin-left: 4px;
    color: var(--soft);
    font-size: 12px;
  }

  p {
    margin: -7px 14px 6px 32px;
    color: var(--muted);
    font-size: 12px;
    line-height: 18px;
  }

  ul {
    margin: 0;
    padding: 2px 14px 12px 32px;
  }

  li {
    display: flex;
    gap: 12px;
    color: var(--soft);
    line-height: 24px;
    list-style: none;
  }

  li span {
    flex: 1;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  small {
    color: var(--muted);
    font-size: 12px;
  }
</style>
