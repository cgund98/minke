<script lang="ts">
  import Counts from '../../components/ui/Counts.svelte'
  import Dot from '../../components/ui/Dot.svelte'
  import Icon from '../../components/ui/Icon.svelte'
  import { age, type Status } from '../../state/status'
  import type { Session } from '../../state/types'

  interface Props {
    session: Session
    status: Status
    current: boolean
    onopen: () => void
  }

  let { session, status, current, onopen }: Props = $props()

  const ago = $derived(age(session.updatedAt))
  // What it is doing matters more than when it last did something.
  const when = $derived(
    (status.mark && status.mark !== 'done') || session.deletion
      ? ''
      : ago
        ? `${ago} ago`
        : status.changes
          ? 'not committed'
          : ''
  )
</script>

<button
  type="button"
  class={{ needs: status.mark === 'needs' }}
  aria-current={current ? 'page' : undefined}
  onclick={onopen}
>
  <span class="name" title={session.name}>{session.name}</span>
  <span class="mark">
    {#if status.mark === 'done'}<Icon name="check" size={14} />
    {:else if status.mark}<Dot kind={status.mark} />{/if}
    {#if status.label}<span class="sr">{status.label}</span>{/if}
  </span>
  <span class="facts">
    {#if session.archived && !session.deletion}Archived{:else}
      {#if status.changes}<Counts {...status.changes} /> ·{/if}
      {[status.text, when].filter(Boolean).join(' · ')}
    {/if}
  </span>
</button>

<style>
  button {
    display: grid;
    grid-template-columns: minmax(0, 1fr) 14px;
    column-gap: 9px;
    width: 100%;
    padding: 6px 10px 7px;
    border-radius: 6px;
    text-align: left;
  }

  button:hover {
    background: var(--hover);
  }

  button[aria-current] {
    background: var(--selected);
  }

  button:focus-visible {
    outline-offset: -2px;
  }

  .name,
  .facts {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .name {
    color: var(--soft);
    font-size: 13px;
    line-height: 19px;
  }

  [aria-current] .name,
  .needs .name {
    color: var(--text);
  }

  .needs .name {
    font-weight: 550;
  }

  .mark {
    display: grid;
    place-items: center;
    height: 19px;
    color: var(--muted);
  }

  .facts {
    grid-column: 1 / -1;
    color: var(--muted);
    font-size: 12px;
    font-variant-numeric: tabular-nums;
    line-height: 18px;
  }

  .needs .facts {
    color: var(--needs);
  }
</style>
