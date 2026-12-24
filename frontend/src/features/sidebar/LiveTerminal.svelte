<script lang="ts">
  import { untrack } from 'svelte'
  import Button from '../../components/ui/Button.svelte'
  import Dot from '../../components/ui/Dot.svelte'
  import { canOpenApps, openServer } from '../../infra/shell'
  import type { LiveSession } from '../../state/live-session.svelte'
  import type { TerminalWindow } from '../../state/sidebar.svelte'
  import { isolationName } from '../../state/runtimes'
  import { screenReader } from '../../state/screen-reader.svelte'
  import { theme } from '../../state/theme.svelte'
  import Blank from './Blank.svelte'
  import { focusTab } from './focus'
  import type { TerminalScreen } from './terminal-screen'
  import WindowBar from './WindowBar.svelte'
  import { titleOf } from './windows'

  /** A shell in the sandbox. It goes on while this window is covered or gone. */
  let { session, id }: { session: LiveSession; id: TerminalWindow } = $props()

  const terminal = $derived(session.terminal(id))
  const environment = $derived(session.environment)
  const isolated = $derived(session.info.isolated)
  const place = $derived(isolated ? isolationName(session.info.runtime) : 'sandbox')
  const phase = $derived(environment.state?.phase)
  // After a failed setup, a shell is how to find out why.
  const running = $derived(phase === 'running' || phase === 'setup_failed')
  /** There is a shell to show, or one can start. */
  const usable = $derived(!!terminal.shellId || !!terminal.ended || running)
  const ports = $derived(running ? (environment.details?.ports ?? []) : [])

  // Finding servers costs a program in the sandbox, so only while somebody looks.
  $effect(() => {
    if (isolated) return untrack(() => environment.watch())
  })

  let element = $state<HTMLElement>()
  let screen = $state.raw<TerminalScreen>()
  let problem = $state('')

  $effect(() => {
    const parent = element
    if (!parent) return
    const live = untrack(() => terminal)
    const label = `${titleOf(id)}. Press Control, Shift, and Tab to leave it.`
    let made: TerminalScreen | undefined
    let isOver = false
    void import('./terminal-screen').then(
      ({ terminalScreen }) => {
        if (isOver) return
        made = terminalScreen(parent, {
          label,
          ontype: (bytes) => live.type(bytes),
          onresize: (size) => live.resize(size),
          onleave: () => void focusTab(id)
        })
        screen = made
      },
      () => (problem = 'The terminal could not be loaded.')
    )
    return () => {
      isOver = true
      screen = undefined
      made?.dispose()
    }
  })

  /** Changes with each shell that is asked for. */
  let shells = $state(0)
  $effect(() => {
    void shells
    const shown = screen
    if (shown) return untrack(() => terminal.show(shown))
  })

  $effect(() => {
    void theme.palette
    screen?.recolor()
  })
  $effect(() => screen?.setReadable(screenReader.on))

  // Not later: by then the person may write to Claude.
  $effect(() => {
    if (session.sidebar.entering !== id) return
    if (!usable) session.sidebar.entering = undefined
    if (!screen) return
    session.sidebar.entering = undefined
    const { focus } = screen
    // After whatever has opened this window has given the focus to its tab.
    setTimeout(focus)
  })

  function renew() {
    terminal.renew()
    shells++
    screen?.focus()
  }

  const reason = $derived.by(() => {
    if (terminal.problem) return terminal.problem
    const { reason, exitCode } = terminal.ended ?? {}
    switch (reason) {
      case 'exited':
        return exitCode && exitCode > 0
          ? `The shell has ended with code ${exitCode}.`
          : 'The shell has ended.'
      case 'sandbox_stopped':
        return `The ${place} was stopped or restarted.`
      case 'taken_over':
        return 'Another window shows this terminal.'
      case 'gone':
        return 'The shell is gone.'
      default:
        return ''
    }
  })

  async function open(event: MouseEvent, port: number) {
    if (!canOpenApps()) return
    event.preventDefault()
    problem = ''
    try {
      await openServer(port)
    } catch (error) {
      problem = String(error)
    }
  }
</script>

{#snippet start()}
  <Button
    size="compact"
    kind="second"
    onclick={() => void environment.run(phase === 'failed' ? 'retry' : 'start')}
  >
    Start the {place}
  </Button>
{/snippet}

{#if usable}
  <WindowBar>
    <Dot kind={running ? 'on' : 'off'} />
    <span>{isolated ? `Inside the ${place}` : 'On this computer'}</span>
    <button
      type="button"
      class="reader"
      aria-pressed={screenReader.on}
      onclick={() => screenReader.toggle()}
    >
      Screen reader support
    </button>
    {#snippet end()}
      {#if ports.length}
        <nav aria-label="Servers">
          {#each ports as { inside, outside } (inside)}
            <a
              href="http://localhost:{outside}"
              target="_blank"
              rel="noreferrer"
              title="Port {inside} in the {place}, at localhost:{outside} on this computer"
              onclick={(event) => void open(event, outside)}
            >
              {inside}<span aria-hidden="true">↗</span>
            </a>
          {/each}
        </nav>
      {/if}
    {/snippet}
  </WindowBar>
  <div class="screen">
    <div class="fitted" bind:this={element}></div>
  </div>
  {#if reason || terminal.lost || problem || terminal.unread}
    <div class="foot">
      <p role="status">
        {reason ||
          problem ||
          (terminal.lost
            ? 'The connection to the shell was lost. Trying again…'
            : 'The program does not read what is typed, so some of it was dropped. Ctrl+C ends it.')}
      </p>
      {#if terminal.ended?.reason === 'taken_over'}
        <Button size="compact" kind="second" onclick={renew}>Show it here</Button>
      {:else if reason && running}
        <Button size="compact" kind="second" onclick={renew}>New shell</Button>
      {:else if reason && (phase === 'stopped' || phase === 'failed')}
        {@render start()}
      {/if}
    </div>
  {/if}
{:else if !phase}
  <Blank>{environment.problem || 'Loading…'}</Blank>
{:else if phase === 'stopped' || phase === 'failed'}
  <Blank>
    {environment.problem ||
      (phase === 'failed'
        ? `The ${place} did not start. Environment says why.`
        : `The ${place} is not running.`)}
  </Blank>
  <div class="start">{@render start()}</div>
{:else if phase === 'unavailable'}
  <Blank>The {place} cannot be reached. Environment says why.</Blank>
{:else}
  <Blank>The {place} is {environment.short}…</Blank>
{/if}

<style>
  .screen {
    flex: 1;
    min-height: 0;
    padding: 8px 4px 8px 14px;
    background: var(--input);
  }

  .fitted {
    height: 100%;
    overflow: hidden;
  }

  /* For who comes by keyboard. */
  .reader:not(:focus-visible) {
    position: absolute;
    width: 1px;
    height: 1px;
    overflow: hidden;
    clip-path: inset(50%);
  }

  .reader {
    padding: 0 8px;
    border-radius: 5px;
    color: var(--soft);
    font-size: 12px;
  }

  nav {
    display: flex;
    gap: 10px;
  }

  a {
    color: var(--accent);
    text-decoration: none;
  }

  a span {
    margin-left: 3px;
  }

  a:hover {
    text-decoration: underline;
  }

  .foot {
    display: flex;
    flex: none;
    align-items: center;
    justify-content: space-between;
    gap: 12px;
    padding: 8px 14px;
    border-top: 1px solid var(--line);
  }

  .foot p {
    margin: 0;
    color: var(--soft);
  }

  .start {
    display: flex;
    justify-content: center;
    margin-top: -32px;
  }
</style>
