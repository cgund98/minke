<script lang="ts">
  import { AlertDialog, DropdownMenu } from 'bits-ui'
  import Button from '../../components/ui/Button.svelte'
  import CopyButton from '../../components/ui/CopyButton.svelte'
  import Dot from '../../components/ui/Dot.svelte'
  import Icon from '../../components/ui/Icon.svelte'
  import { factsOf, SETUP_LOG } from '../../mock/sandbox'
  import type { SampleSession } from '../../state/types'
  import type { SampleWorkspace } from '../../mock/workspace.svelte'
  import Fold from './Fold.svelte'
  import WindowBody from './WindowBody.svelte'

  let { workspace, session }: { workspace: SampleWorkspace; session: SampleSession } = $props()

  const sidebar = $derived(session.sidebar)
  const environment = $derived(session.environment)
  const condition = $derived(environment.condition)
  const kind = $derived(environment.sandbox)
  const place = $derived(environment.place)
  const facts = $derived(factsOf(session))
  const on = $derived(condition === 'running')
  const busy = $derived(session.state.kind === 'working' || session.state.kind === 'approval')

  const SAFE = 'Your changes are safe in the worktree.'
  const about = $derived.by((): { title: string; text: string; fix?: string } => {
    switch (condition) {
      case 'running': {
        const since =
          environment.since === 'just now' ? 'started just now' : `up ${environment.since}`
        return { title: `Running in a ${place}`, text: `${facts.runtime} · ${since}` }
      }
      case 'setup':
        return { title: `${kind} is being set up`, text: facts.runtime }
      case 'starting':
        return { title: `${kind} is ${environment.doing.toLowerCase()}`, text: facts.runtime }
      case 'stopped':
        return {
          title: `${kind} stopped`,
          text: `${SAFE} Sending a message starts it again.`,
          fix: 'Start'
        }
      case 'failed':
        return {
          title: 'Setup failed',
          text: `The ${place} started, but installing dependencies did not finish.`,
          fix: 'Try again'
        }
      case 'crashed':
        return {
          title: `${kind} ran out of memory`,
          text: `The ${place} reached its ${facts.limit} limit and stopped. ${SAFE}`,
          fix: 'Start again'
        }
      case 'offline':
        return {
          title: `${facts.runtime} is not running`,
          text: `Start ${facts.runtime} on your computer, then check again. ${SAFE}`,
          fix: 'Check again'
        }
    }
  })
  const lamp = $derived.by(() => {
    if (on) return 'on'
    if (condition === 'setup' || condition === 'starting') return 'working'
    return condition === 'failed' || condition === 'crashed' ? 'needs' : 'off'
  })

  const STAGE = 2
  const stages = $derived([
    'Created the worktree',
    `Started the ${place}`,
    'Install dependencies',
    'Start Claude Code'
  ])

  type Act = 'Stop' | 'Restart' | 'Rebuild'
  /** What waits for a yes. */
  let asking = $state<Act>('Stop')
  let confirming = $state(false)

  /** Rebuilding always asks. The others ask only while Claude would be stopped. */
  function ask(act: Act) {
    asking = act
    if (act === 'Rebuild' || busy) confirming = true
    else go(act)
  }

  function go(act: Act) {
    if (act === 'Stop') workspace.stopSandbox(session)
    else workspace.startSandbox(session, act === 'Restart' ? 'Restarting' : 'Rebuilding')
  }
</script>

{#snippet copyable(text: string, what: string)}
  <span class="copyable"><code>{text}</code><CopyButton {text} {what} /></span>
{/snippet}

<WindowBody {sidebar} id="environment">
  <div class="page">
    <section class="head">
      <div>
        <p class="status" role="status"><Dot kind={lamp} />{about.title}</p>
        <p class={['why', { soft: !on }]}>{about.text}</p>
      </div>
      <div class="buttons">
        {#if about.fix}
          <Button
            size="compact"
            onclick={() =>
              workspace.startSandbox(session, condition === 'offline' ? 'Checking' : 'Starting')}
          >
            {about.fix}
          </Button>
        {:else if on}
          <Button size="compact" kind="second" onclick={() => ask('Restart')}>Restart</Button>
          <Button size="compact" kind="second" onclick={() => ask('Stop')}>Stop</Button>
        {/if}
      </div>
    </section>

    {#if condition === 'setup' || condition === 'failed'}
      <section>
        <h3>Setup</h3>
        <ol>
          {#each stages as stage, index (index)}
            <li class={{ next: index > STAGE }}>
              <span class="mark">
                {#if index < STAGE}
                  <span class="done"><Icon name="check" size={12} /></span>
                {:else if index === STAGE}
                  <Dot kind={condition === 'failed' ? 'needs' : 'working'} />
                {:else}<span aria-hidden="true">·</span>{/if}
              </span>
              <span class="sr">
                {index < STAGE
                  ? 'Done:'
                  : index > STAGE
                    ? 'Next:'
                    : condition === 'failed'
                      ? 'Failed:'
                      : 'Now:'}
              </span>
              {stage}
            </li>
          {/each}
        </ol>
        {#if condition === 'failed'}
          <!-- svelte-ignore a11y_no_noninteractive_tabindex -->
          <pre tabindex="0" role="region" aria-label="Setup log">{SETUP_LOG}</pre>
        {/if}
      </section>
    {/if}

    <section>
      <h3>Worktree</h3>
      <div class="path">
        {@render copyable(facts.path, 'worktree path')}
        <DropdownMenu.Root>
          <DropdownMenu.Trigger class="trigger">
            Open in <Icon name="down" size={12} />
          </DropdownMenu.Trigger>
          <DropdownMenu.Portal>
            <DropdownMenu.Content class="popover" style="width: 160px" align="end" sideOffset={4}>
              <!-- These need a real worktree. -->
              {#each ['VS Code', 'Zed', 'Finder'] as app (app)}
                <DropdownMenu.Item class="item">{app}</DropdownMenu.Item>
              {/each}
            </DropdownMenu.Content>
          </DropdownMenu.Portal>
        </DropdownMenu.Root>
      </div>
    </section>

    {#if on && environment.ports.length}
      <section>
        <h3>Server</h3>
        {#each environment.ports as { inside, outside } (inside)}
          <p class="port">
            <!-- A link once there is a server. -->
            {@render copyable(`localhost:${outside}`, 'server address')}
            <span>port {inside} in the {place}</span>
          </p>
        {/each}
      </section>
    {/if}

    <section class="folds">
      <Fold {sidebar} id="sandbox" title={kind} note={facts.name}>
        <dl>
          <dt>Name</dt>
          <dd>{@render copyable(facts.name, `${place} name`)}</dd>
          <dt>ID</dt>
          <dd>{@render copyable(facts.id, `${place} ID`)}</dd>
          <dt>Runtime</dt>
          <dd>{facts.runtime}</dd>
          <dt>Image</dt>
          <dd><code>{facts.image}</code></dd>
          {#if on}
            <dd class="rebuild">
              <Button size="compact" kind="second" onclick={() => ask('Rebuild')}>Rebuild…</Button>
            </dd>
          {/if}
        </dl>
      </Fold>
      <Fold {sidebar} id="resources" title="Resources" note="{facts.memory}, {facts.cpu}">
        <dl>
          <dt>Memory</dt>
          <dd>{facts.memory}</dd>
          <dt>CPU</dt>
          <dd>{facts.cpu}</dd>
        </dl>
      </Fold>
      <Fold
        {sidebar}
        id="branch"
        title="Branch"
        note="{session.branch.name} from {session.branch.base}"
      >
        <dl>
          <dt>Branch</dt>
          <dd>{@render copyable(session.branch.name, 'branch name')}</dd>
          <dt>From</dt>
          <dd>{session.branch.base}</dd>
          <dt>Repository</dt>
          <dd><code>{facts.repository}</code></dd>
        </dl>
      </Fold>
      <Fold {sidebar} id="reach" title="What it can reach" note="This worktree, package registries">
        <dl>
          <dt>Your files</dt>
          <dd>This worktree only, as <code>{facts.mount}</code></dd>
          <dt>Network</dt>
          <dd>Package registries</dd>
          <dt>Credentials</dt>
          <dd>None from your computer</dd>
        </dl>
      </Fold>
    </section>
  </div>
</WindowBody>

<AlertDialog.Root bind:open={confirming}>
  <AlertDialog.Portal>
    <AlertDialog.Overlay class="overlay" />
    <AlertDialog.Content class="dialog">
      <AlertDialog.Title class="dialog-title">{asking} the {place}?</AlertDialog.Title>
      <AlertDialog.Description class="dialog-text">
        {#if asking === 'Rebuild'}
          This makes a new {place} from <code>{facts.image}</code> and runs setup again. Anything installed
          by hand in the old one is lost.
        {/if}
        {#if busy}Claude is in the middle of something and will be stopped.{/if}
        Your changes stay in the worktree.
      </AlertDialog.Description>
      <div class="dialog-actions">
        <AlertDialog.Cancel>
          {#snippet child({ props })}<Button {...props} kind="second">Cancel</Button>{/snippet}
        </AlertDialog.Cancel>
        <AlertDialog.Action
          onclick={() => {
            confirming = false
            go(asking)
          }}
        >
          {#snippet child({ props })}<Button {...props}>{asking}</Button>{/snippet}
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
  dl,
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
    flex-wrap: wrap;
    align-items: center;
    justify-content: space-between;
    gap: 0 10px;
  }

  .path :global(.trigger) {
    margin: -3px 0;
  }

  .port {
    justify-content: flex-start;
    color: var(--muted);
  }

  /* The button is taller than the line it is in. */
  .copyable {
    display: flex;
    height: 20px;
    align-items: center;
    gap: 4px;
    min-width: 0;
    color: var(--text);
  }

  code {
    min-width: 0;
    font-size: 12px;
    overflow-wrap: anywhere;
  }

  dl .rebuild {
    grid-column: 2;
    min-height: 30px;
  }

  .folds {
    padding-top: 6px;
    border-top: 1px solid var(--line);
  }

  dl {
    display: grid;
    grid-template-columns: 92px minmax(0, 1fr);
    align-items: center;
    gap: 0 12px;
  }

  dt,
  dd {
    display: flex;
    align-items: center;
    min-height: 26px;
    margin: 0;
  }

  dt {
    color: var(--soft);
  }

  dd {
    gap: 4px;
  }
</style>
