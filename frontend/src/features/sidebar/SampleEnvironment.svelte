<script lang="ts">
  import Button from '../../components/ui/Button.svelte'
  import { factsOf, SAMPLE_APPS, SETUP_LOG } from '../../mock/sandbox'
  import type { SampleSession } from '../../state/types'
  import type { SampleWorkspace } from '../../mock/workspace.svelte'
  import Copyable from './Copyable.svelte'
  import Environment from './Environment.svelte'
  import type { Act, EnvironmentAbout, SetupStep } from './environment'
  import Facts from './Facts.svelte'
  import Fold from './Fold.svelte'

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
  const said = $derived.by((): Omit<EnvironmentAbout, 'lamp'> => {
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
  const steps = $derived.by((): SetupStep[] => {
    if (condition !== 'setup' && condition !== 'failed') return []
    return [
      'Created the worktree',
      `Started the ${place}`,
      'Install dependencies',
      'Start Claude Code'
    ].map((name, index) => ({
      name,
      state:
        index < STAGE ? 'done' : index > STAGE ? 'next' : condition === 'failed' ? 'failed' : 'now'
    }))
  })

  function act(what: Act) {
    if (what === 'Stop') workspace.stopSandbox(session)
    else workspace.startSandbox(session, what === 'Restart' ? 'Restarting' : 'Rebuilding')
  }
</script>

<Environment
  {sidebar}
  about={{ lamp, ...said }}
  {place}
  {busy}
  {steps}
  log={condition === 'failed' ? SETUP_LOG : undefined}
  path={facts.path}
  ports={environment.ports}
  apps={SAMPLE_APPS}
  onfix={() => workspace.startSandbox(session, condition === 'offline' ? 'Checking' : 'Starting')}
  onact={act}
  onopen={() => {
    // There is no real worktree.
  }}
  onport={() => {
    // There is no real server.
  }}
>
  {#snippet rebuilding()}
    This makes a new {place} from <code>{facts.image}</code> and runs setup again. Anything installed
    by hand in the old one is lost.
  {/snippet}
  {#snippet folds(rebuild)}
    <Fold {sidebar} id="sandbox" title={kind} note={facts.name}>
      <Facts>
        <dt>Name</dt>
        <dd><Copyable text={facts.name} what="{place} name" /></dd>
        <dt>ID</dt>
        <dd><Copyable text={facts.id} what="{place} ID" /></dd>
        <dt>Runtime</dt>
        <dd>{facts.runtime}</dd>
        <dt>Image</dt>
        <dd><code>{facts.image}</code></dd>
        {#if on}
          <dd class="second">
            <Button size="compact" kind="second" onclick={rebuild}>Rebuild…</Button>
          </dd>
        {/if}
      </Facts>
    </Fold>
    <Fold {sidebar} id="resources" title="Resources" note="{facts.memory}, {facts.cpu}">
      <Facts>
        <dt>Memory</dt>
        <dd>{facts.memory}</dd>
        <dt>CPU</dt>
        <dd>{facts.cpu}</dd>
      </Facts>
    </Fold>
    <Fold
      {sidebar}
      id="branch"
      title="Branch"
      note="{session.branch.name} from {session.branch.base}"
    >
      <Facts>
        <dt>Branch</dt>
        <dd><Copyable text={session.branch.name} what="branch name" /></dd>
        <dt>From</dt>
        <dd>{session.branch.base}</dd>
        <dt>Repository</dt>
        <dd><code>{facts.repository}</code></dd>
      </Facts>
    </Fold>
    <Fold {sidebar} id="reach" title="What it can reach" note="This worktree, package registries">
      <Facts>
        <dt>Your files</dt>
        <dd>This worktree only, as <code>{facts.mount}</code></dd>
        <dt>Network</dt>
        <dd>Package registries</dd>
        <dt>Credentials</dt>
        <dd>None from your computer</dd>
      </Facts>
    </Fold>
  {/snippet}
</Environment>
