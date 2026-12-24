<script lang="ts">
  import Button from '../../components/ui/Button.svelte'
  import Dot from '../../components/ui/Dot.svelte'
  import Inline from '../../components/ui/Inline.svelte'
  import type { Action, Foot } from '../../state/branch-steps'
  import { BRANCH_STEP } from './focus'

  interface Props {
    /** What git is doing. */
    busy: string
    foot: Foot | undefined
    onpress: (action: Action) => void
  }

  let { busy, foot, onpress }: Props = $props()
</script>

<!-- What sending does, then the button that does it. -->
{#if busy}
  <div class="foot">
    <p class="busy" role="status"><Dot kind="working" />{busy}</p>
  </div>
{:else if foot}
  {const { words, main, other } = $derived(foot)}
  <div class="foot">
    <p><Inline text={words} /></p>
    <div class="buttons">
      {#if other}
        <Button size="small" kind="second" onclick={() => onpress(other)}>{other.label}</Button>
      {/if}
      {#if main}
        <Button
          id={BRANCH_STEP}
          size="small"
          disabled={main.disabled}
          onclick={() => onpress(main)}
        >
          {main.label}
        </Button>
      {/if}
    </div>
  </div>
{/if}

<style>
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

  p {
    flex: 1 1 170px;
    margin: 0;
    color: var(--soft);
    font-size: 12px;
    line-height: 18px;
  }

  p :global(code) {
    color: inherit;
    font-size: 12px;
  }

  .busy {
    display: flex;
    align-items: center;
    gap: 9px;
  }

  .buttons {
    display: flex;
    gap: 6px;
    margin-left: auto;
  }
</style>
