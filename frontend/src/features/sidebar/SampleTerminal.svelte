<script lang="ts">
  import Dot from '../../components/ui/Dot.svelte'
  import { run } from '../../mock/sandbox'
  import type { TerminalWindow } from '../../state/sidebar.svelte'
  import type { SampleSession } from '../../state/types'
  import Blank from './Blank.svelte'
  import WindowBar from './WindowBar.svelte'
  import WindowBody from './WindowBody.svelte'

  let { session, id }: { session: SampleSession; id: TerminalWindow } = $props()

  const environment = $derived(session.environment)
  // After a failed setup it opens, to look into what went wrong.
  const usable = $derived(['running', 'failed'].includes(environment.condition))

  let body = $state<HTMLElement>()
  let field = $state<HTMLInputElement>()

  // What is new is at the end.
  $effect(() => {
    void environment.terminal.length
    if (body) body.scrollTop = body.scrollHeight
  })
</script>

{#snippet prompt()}
  <span class="name">{session.worktree.toLowerCase()}</span> <span class="dim">/work</span> $
{/snippet}

{#if usable}
  <WindowBar>
    <Dot kind={environment.condition === 'running' ? 'on' : 'needs'} />
    <span>Inside the {environment.place}</span>
    {#snippet end()}zsh{/snippet}
  </WindowBar>
  <WindowBody sidebar={session.sidebar} {id} bind:element={body}>
    <!-- The field is what takes the focus. A click beside it is only a shortcut. -->
    <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
    <div
      class="shell"
      onclick={() => {
        if (!getSelection()?.toString()) field?.focus()
      }}
    >
      <div role="log" aria-label="Terminal output">
        {#each environment.terminal as line, index (index)}
          <div class={['line', line.kind === 'output' && line.look]}>
            {#if line.kind === 'command'}{@render prompt()}{/if}
            {line.text}
          </div>
        {/each}
      </div>
      <form
        onsubmit={(event) => {
          event.preventDefault()
          run(environment)
        }}
      >
        <label>
          <span aria-hidden="true">{@render prompt()}</span>
          <input
            aria-label="Command to run in the {environment.place}"
            autocomplete="off"
            autocapitalize="off"
            spellcheck="false"
            bind:this={field}
            bind:value={environment.command}
          />
        </label>
      </form>
    </div>
  </WindowBody>
{:else}
  <Blank>
    {#if environment.condition === 'setup'}
      The {environment.place} is still being set up. A terminal can open once it is running.
    {:else if environment.condition === 'starting'}
      The {environment.place} is starting.
    {:else}
      The {environment.place} is not running. A terminal can open once it is.
    {/if}
  </Blank>
{/if}

<style>
  .shell {
    min-height: 100%;
    padding: 10px 14px;
    background: var(--input);
    font: 12px/19px var(--mono);
    cursor: text;
    overflow-wrap: anywhere;
  }

  .line {
    min-height: 19px;
    white-space: pre-wrap;
  }

  label {
    display: flex;
    gap: 1ch;
  }

  label span {
    flex: none;
  }

  input {
    flex: 1;
    min-width: 0;
    padding: 0;
    border: 0;
    background: none;
    caret-color: var(--accent);
  }

  input:focus-visible {
    outline: none;
  }

  .name {
    color: var(--code);
  }

  .dim {
    color: var(--muted);
  }

  .good {
    color: var(--add);
  }
</style>
