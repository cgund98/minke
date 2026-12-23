<script lang="ts">
  import { onMount } from 'svelte'
  import type { Session } from '../../state/types'
  import type { Workspace } from '../../state/workspace.svelte'
  import Composer from '../composer/Composer.svelte'
  import MessageView from './MessageView.svelte'
  import SessionBar from './SessionBar.svelte'
  import Strip from './Strip.svelte'
  import Turn from './Turn.svelte'
  import Inline from '../../components/ui/Inline.svelte'

  interface Props {
    workspace: Workspace
    session: Session
    /** Archives or deletes the session, and shows another. */
    onarchive: () => void
    ondelete: () => void
  }

  let { workspace, session, onarchive, ondelete }: Props = $props()

  let scroller = $state<HTMLElement>()
  let composer = $state<Composer>()

  onMount(() => composer?.focus())

  // What is new is at the end.
  $effect(() => {
    void [session.messages.length, session.state.kind]
    if (scroller) scroller.scrollTop = scroller.scrollHeight
  })
</script>

<SessionBar {workspace} {session} {onarchive} {ondelete} />

<!-- It takes focus so that the keyboard can scroll it. -->
<!-- svelte-ignore a11y_no_noninteractive_tabindex -->
<main aria-label="Conversation" tabindex="0" bind:this={scroller}>
  <div class="column">
    {#each session.messages as message, index (index)}<MessageView {message} />{/each}
    {#if session.state.kind === 'working'}
      <Turn>
        <p class="activity"><Inline text={session.state.activity} /></p>
      </Turn>
    {/if}
  </div>
</main>

<footer>
  <Composer
    draft={session.draft}
    tokens={session.tokens}
    onsend={() => workspace.send(session)}
    bind:this={composer}
  >
    {#snippet strip()}
      <Strip
        {session}
        onstop={() => {
          workspace.stop(session)
          composer?.focus()
        }}
        onanswer={(answer) => {
          workspace.answer(session, answer)
          composer?.focus()
        }}
        onadvance={() => workspace.advance(session)}
        {onarchive}
        onrestore={() => workspace.restore(session)}
      />
    {/snippet}
  </Composer>
</footer>

<style>
  main {
    display: flex;
    flex-direction: column;
    min-height: 0;
    overflow-y: auto;
    scrollbar-color: var(--send) transparent;
    scrollbar-gutter: stable both-edges;
    scrollbar-width: thin;
  }

  main:focus-visible {
    outline-offset: -2px;
  }

  /* A short conversation sits at the bottom, by the message box. */
  .column {
    width: 100%;
    max-width: calc(var(--column) + 2 * var(--pad));
    margin: auto auto 0;
    padding: 12px var(--pad) 26px;
  }

  .activity {
    margin: 0;
    color: var(--muted);
    font-size: 13px;
  }

  footer {
    padding: 0 24px 10px;
  }
</style>
