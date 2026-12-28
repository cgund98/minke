<script lang="ts">
  import { AlertDialog, DropdownMenu } from 'bits-ui'
  import type { Snippet } from 'svelte'
  import Button from '../../components/ui/Button.svelte'
  import Dot from '../../components/ui/Dot.svelte'
  import Icon from '../../components/ui/Icon.svelte'
  import type { Port } from '../../state/environment.svelte'
  import { APP_NAMES, type AppId } from '../../state/installed-apps.svelte'
  import {
    capitalized,
    placeName,
    runtimeLabel,
    RUNTIMES,
    type RuntimeChoice
  } from '../../state/runtimes'
  import type { Sidebar } from '../../state/sidebar.svelte'
  import Copyable from './Copyable.svelte'
  import type { Act, EnvironmentAbout, SetupStep } from './environment'
  import WindowBody from './WindowBody.svelte'

  interface Props {
    sidebar: Sidebar
    about: EnvironmentAbout
    /** "container", for the middle of a sentence. */
    place: string
    /** Claude would be stopped. */
    busy: boolean
    /** Shown while they are worked on, or when one has failed. */
    steps?: SetupStep[]
    /** The end of what the failed step has printed. */
    log?: string
    /** Why the last thing that was asked for did not work. */
    problem?: string
    path: string
    ports: Port[]
    onfix: () => void
    onact: (act: Act) => void
    /** What the folder is, for the middle of a sentence. */
    folder?: string
    /** The apps that can open the folder. Without any, there is no menu. */
    apps: readonly AppId[]
    onopen: (app: AppId) => void
    /** Opens a server. Without it, the browser follows the link. */
    onport?: (outside: number) => void
    /** What runs the sandbox. */
    runtime?: string
    /** Moves the session to a sandbox of another kind. Without it, there is no choice. */
    onruntime?: (runtime: RuntimeChoice) => void
    /** Why a kind of sandbox cannot be had now, or nothing. */
    whyUnavailable?: (runtime: RuntimeChoice) => string | Promise<string>
    /** Shells would end. */
    hasTerminals?: boolean
    /** What the person has to know or decide first. */
    /** It gets what asks before it rebuilds. */
    notice?: Snippet<[rebuild: () => void]>
    /** Says what a rebuild costs. */
    rebuilding: Snippet
    /** The facts. It gets what asks before it rebuilds. */
    folds: Snippet<[rebuild: () => void]>
  }

  let {
    sidebar,
    about,
    place,
    busy,
    steps = [],
    log,
    problem,
    path,
    folder = 'worktree',
    ports,
    apps,
    onfix,
    onact,
    onopen,
    onport,
    runtime,
    onruntime,
    whyUnavailable,
    hasTerminals = false,
    notice,
    rebuilding,
    folds
  }: Props = $props()

  const on = $derived(about.lamp === 'on')
  const canMove = $derived(about.lamp !== 'working')
  const SAID = { done: 'Done:', now: 'Now:', failed: 'Failed:', next: 'Next:' } as const

  /** What waits for a yes. */
  let asking = $state<Act>('Stop')
  let confirming = $state(false)

  /** Where the session would move, which waits for a yes. */
  let target = $state<RuntimeChoice>('docker')
  let moving = $state(false)
  let reasons = $state.raw<Partial<Record<RuntimeChoice, string>>>({})

  async function readReasons() {
    if (!whyUnavailable) return
    const found = await Promise.all(
      RUNTIMES.map(async (one) => [one, (await whyUnavailable(one)).split('\n')[0]] as const) // The rest is for the log.
    )
    reasons = Object.fromEntries(found)
  }

  /** Rebuilding always asks. The others ask only while Claude would be stopped. */
  function ask(act: Act) {
    asking = act
    if (act === 'Rebuild' || busy) confirming = true
    else onact(act)
  }
</script>

<WindowBody {sidebar} id="environment">
  <div class="page">
    <section class="head">
      <div>
        <p class="status" role="status"><Dot kind={about.lamp} />{about.title}</p>
        <p class={['why', { soft: !on }]}>{about.text}</p>
      </div>
      <div class="buttons">
        {#if about.fix}
          <Button size="compact" onclick={onfix}>{about.fix}</Button>
        {:else if on}
          <Button size="compact" kind="second" onclick={() => ask('Restart')}>Restart</Button>
          <Button size="compact" kind="second" onclick={() => ask('Stop')}>Stop</Button>
        {/if}
      </div>
    </section>

    {#if problem}<section><p class="problem" role="alert">{problem}</p></section>{/if}
    {@render notice?.(() => ask('Rebuild'))}

    {#if steps.length || log}
      <section>
        <h3>Setup</h3>
        <ol>
          {#each steps as { name, state }, index (index)}
            <li class={{ next: state === 'next' }}>
              <span class="mark">
                {#if state === 'done'}<span class="done"><Icon name="check" size={12} /></span>
                {:else if state === 'next'}<span aria-hidden="true">·</span>
                {:else}<Dot kind={state === 'failed' ? 'needs' : 'working'} />{/if}
              </span>
              <span class="sr">{SAID[state]}</span>
              <span class="step" title={name}>{name}</span>
            </li>
          {/each}
        </ol>
        {#if log}
          <!-- svelte-ignore a11y_no_noninteractive_tabindex -->
          <pre tabindex="0" role="region" aria-label="Setup log">{log}</pre>
        {/if}
      </section>
    {/if}

    <section>
      <h3>{capitalized(folder)}</h3>
      <div class="path">
        <Copyable text={path} what="{folder} path" />
        {#if apps.length}
          <DropdownMenu.Root>
            <DropdownMenu.Trigger class="trigger">
              Open in <Icon name="down" size={12} />
            </DropdownMenu.Trigger>
            <DropdownMenu.Portal>
              <DropdownMenu.Content class="popover" style="width: 160px" align="end" sideOffset={4}>
                {#each apps as app (app)}
                  <DropdownMenu.Item class="item" onSelect={() => onopen(app)}>
                    {APP_NAMES[app]}
                  </DropdownMenu.Item>
                {/each}
              </DropdownMenu.Content>
            </DropdownMenu.Portal>
          </DropdownMenu.Root>
        {/if}
      </div>
    </section>

    {#if onruntime && runtime}
      <section>
        <h3>Sandbox</h3>
        <div class="path">
          <span>
            {runtimeLabel(runtime)}
          </span>
          <DropdownMenu.Root onOpenChange={(open) => open && void readReasons()}>
            <DropdownMenu.Trigger class="trigger" aria-label="Change sandbox" disabled={!canMove}>
              Change <Icon name="down" size={12} />
            </DropdownMenu.Trigger>
            <DropdownMenu.Portal>
              <DropdownMenu.Content class="popover" style="width: 240px" align="end" sideOffset={4}>
                {#each RUNTIMES as one (one)}
                  <DropdownMenu.Item
                    class="item"
                    disabled={one === runtime || !!reasons[one]}
                    onSelect={() => {
                      target = one
                      moving = true
                    }}
                  >
                    <span class="choice">
                      {runtimeLabel(one)}
                      {#if one !== runtime && reasons[one]}<small>
                          {capitalized(reasons[one])}
                        </small>{/if}
                    </span>
                    {#if one === runtime}<Icon name="check" size={14} />{/if}
                  </DropdownMenu.Item>
                {/each}
              </DropdownMenu.Content>
            </DropdownMenu.Portal>
          </DropdownMenu.Root>
        </div>
      </section>
    {/if}

    {#if on && ports.length}
      <section>
        <h3>{ports.length === 1 ? 'Server' : 'Servers'}</h3>
        {#each ports as { inside, outside } (inside)}
          <p class="port">
            <Copyable
              text="localhost:{outside}"
              what="server address"
              href="http://localhost:{outside}"
              onopen={(event) => {
                if (!onport) return
                event.preventDefault()
                onport(outside)
              }}
            />
            <span>port {inside} in the {place}</span>
          </p>
        {/each}
      </section>
    {/if}

    <section class="folds">{@render folds(() => ask('Rebuild'))}</section>
  </div>
</WindowBody>

<AlertDialog.Root bind:open={confirming}>
  <AlertDialog.Portal>
    <AlertDialog.Overlay class="overlay" />
    <AlertDialog.Content class="dialog">
      <AlertDialog.Title class="dialog-title">{asking} the {place}?</AlertDialog.Title>
      <AlertDialog.Description class="dialog-text">
        {#if asking === 'Rebuild'}{@render rebuilding()}{/if}
        {#if busy}Claude is in the middle of something and will be stopped.{/if}
        Your changes stay in the {folder}.
      </AlertDialog.Description>
      <div class="dialog-actions">
        <AlertDialog.Cancel>
          {#snippet child({ props })}<Button {...props} kind="second">Cancel</Button>{/snippet}
        </AlertDialog.Cancel>
        <AlertDialog.Action
          onclick={() => {
            confirming = false
            onact(asking)
          }}
        >
          {#snippet child({ props })}<Button {...props}>{asking}</Button>{/snippet}
        </AlertDialog.Action>
      </div>
    </AlertDialog.Content>
  </AlertDialog.Portal>
</AlertDialog.Root>

<AlertDialog.Root bind:open={moving}>
  <AlertDialog.Portal>
    <AlertDialog.Overlay class="overlay" />
    <AlertDialog.Content class="dialog">
      <AlertDialog.Title class="dialog-title">
        Move this session {target === 'host' ? 'out of its sandbox' : `to ${placeName(target)}`}?
      </AlertDialog.Title>
      <AlertDialog.Description class="dialog-text">
        {#if target === 'host'}
          Nothing restricts Claude on this computer: it can reach all of your files, and whatever
          your programs can use.
        {:else}
          Minke makes {placeName(target)} from the project’s settings and runs its setup.
        {/if}
        {#if runtime === 'microvm'}What was installed by hand in the old VM is lost, with its Docker
          images and volumes.
        {:else if runtime === 'docker'}What was installed by hand in the old container is lost.{/if}
        {#if busy}Claude is in the middle of something and will be stopped.{/if}
        {#if hasTerminals}The shells in this session’s terminals end.{/if}
        The conversation and your changes stay.
      </AlertDialog.Description>
      <div class="dialog-actions">
        <AlertDialog.Cancel>
          {#snippet child({ props })}<Button {...props} kind="second">Cancel</Button>{/snippet}
        </AlertDialog.Cancel>
        <AlertDialog.Action
          onclick={() => {
            moving = false
            onruntime?.(target)
          }}
        >
          {#snippet child({ props })}<Button {...props}>Move</Button>{/snippet}
        </AlertDialog.Action>
      </div>
    </AlertDialog.Content>
  </AlertDialog.Portal>
</AlertDialog.Root>

<style>
  .page {
    max-width: 648px;
    padding: 14px;
  }

  p,
  ol {
    margin: 0;
    padding: 0;
  }

  section {
    margin-top: 20px;
  }

  .head {
    display: flex;
    align-items: flex-start;
    justify-content: space-between;
    gap: 12px;
    margin-top: 0;
  }

  .status {
    display: flex;
    align-items: center;
    gap: 8px;
    font-size: 14px;
    font-weight: 550;
    line-height: 26px;
  }

  .why {
    padding-left: 16px;
    color: var(--muted);
    line-height: 20px;
    text-wrap: pretty;
  }

  .soft {
    color: var(--soft);
  }

  .buttons {
    display: flex;
    flex: none;
    gap: 6px;
  }

  h3 {
    margin: 0 0 6px;
    color: var(--muted);
    font-size: 12px;
    font-weight: 500;
  }

  li {
    display: flex;
    align-items: center;
    gap: 9px;
    height: 26px;
  }

  .step {
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .next {
    color: var(--muted);
  }

  .mark {
    display: grid;
    flex: none;
    place-items: center;
    width: 12px;
  }

  .done {
    color: var(--add);
  }

  pre {
    margin: 8px 0 0;
    padding: 10px 12px;
    border-radius: 8px;
    background: var(--field);
    font: 12px/18px var(--mono);
    overflow-wrap: anywhere;
    white-space: pre-wrap;
  }

  .path,
  .port {
    display: flex;
    min-height: 20px;
    align-items: center;
    justify-content: space-between;
    gap: 0 10px;
  }

  .path :global(.trigger) {
    flex: none;
    margin: -3px 0;
  }

  .port {
    flex-wrap: wrap;
    justify-content: flex-start;
    color: var(--muted);
  }

  .choice {
    display: grid;
    padding: 5px 0;
    min-width: 0;
  }

  small {
    color: var(--muted);
    font-size: 11.5px;
    line-height: 16px;
    white-space: normal;
  }

  .problem {
    color: var(--error);
    overflow-wrap: anywhere;
    line-height: 20px;
  }

  .folds {
    padding-top: 6px;
    border-top: 1px solid var(--line);
  }
</style>
