<script lang="ts">
  import { untrack } from 'svelte'
  import Button from '../../components/ui/Button.svelte'
  import { canOpenApps, openIn, openServer } from '../../infra/shell'
  import { installedApps } from '../../state/installed-apps.svelte'
  import type { LiveSession } from '../../state/live-session.svelte'
  import type { LiveWorkspace } from '../../state/live-workspace.svelte'
  import { doing } from '../../state/live-environment.svelte'
  import { elapsed } from '../../state/status'
  import type { SandboxConfig } from '../../state/workspace.svelte'
  import SandboxApproval from '../new-session/SandboxApproval.svelte'
  import Blank from './Blank.svelte'
  import Copyable from './Copyable.svelte'
  import Environment from './Environment.svelte'
  import type { Act, EnvironmentAbout, SetupStep } from './environment'
  import Facts from './Facts.svelte'
  import Fold from './Fold.svelte'

  let { workspace, session }: { workspace: LiveWorkspace; session: LiveSession } = $props()

  const sidebar = $derived(session.sidebar)
  const environment = $derived(session.environment)
  const sandbox = $derived(environment.state)
  const details = $derived(environment.details)
  const isolated = $derived(session.info.isolated)
  const kind = $derived(isolated ? 'Container' : 'Sandbox')
  const place = $derived(kind.toLowerCase())
  const runtime = $derived(details?.runtimeName || (isolated ? 'Docker' : 'This computer'))
  const phase = $derived(sandbox?.phase)

  // Measuring costs a program in the container, so only while somebody looks.
  $effect(() => untrack(() => environment.watch()))

  let now = $state.raw(Date.now())
  $effect(() => {
    const timer = setInterval(() => (now = Date.now()), 1000)
    return () => clearInterval(timer)
  })

  const SAFE = 'Your changes are safe in the worktree.'
  const about = $derived.by((): EnvironmentAbout => {
    const up = sandbox?.since ? ` · up ${longer(Date.parse(sandbox.since))}` : ''
    switch (phase) {
      case 'running':
        return isolated
          ? { lamp: 'on', title: 'Running in a container', text: runtime + up }
          : {
              lamp: 'on',
              title: 'Running on this computer',
              text: `Without a sandbox that protects it${up}`
            }
      case 'setting_up':
        return { lamp: 'working', title: `${kind} is being set up`, text: runtime }
      case 'setup_failed':
        return {
          lamp: 'needs',
          title: 'Setup failed',
          text:
            sandbox?.failure?.stage === 'setup'
              ? 'The container runs, but a command of the project’s setup did not succeed.'
              : (sandbox?.failure?.message ?? 'It did not finish.'),
          fix: 'Try again'
        }
      case 'failed':
        return {
          lamp: 'needs',
          title: `${kind} did not start`,
          text: sandbox?.failure?.message ?? '',
          fix: 'Try again'
        }
      case 'unavailable':
        if (sandbox?.elsewhere)
          return {
            lamp: 'off',
            title: `Another ${runtime} has this container`,
            text: `Start that ${runtime} again, or make a new container in the one that runs now. Anything installed by hand in the old one is lost. ${SAFE}`,
            fix: 'Make a new container'
          }
        return {
          lamp: 'off',
          title: `${runtime} does not answer`,
          text: `Start ${runtime} on your computer, then check again. ${SAFE}`,
          fix: 'Check again'
        }
      case 'stopped':
        if (sandbox?.stopCause === 'out_of_memory')
          return {
            lamp: 'needs',
            title: `${kind} ran out of memory`,
            text: `It reached its limit and stopped. ${SAFE}`,
            fix: 'Start again'
          }
        return {
          lamp: 'off',
          title: sandbox?.since ? `${kind} stopped` : `${kind} has not started yet`,
          text: `${sandbox?.since ? `${SAFE} ` : ''}Sending a message starts it.`,
          fix: 'Start'
        }
      default:
        return { lamp: 'working', title: `${kind} is ${environment.short}`, text: runtime }
    }
  })

  /** Bringing a container up, and what of the project's setup is done. */
  const steps = $derived.by((): SetupStep[] => {
    const failed = phase === 'setup_failed'
    const comesUp =
      phase === 'working' && doing(sandbox?.operation) !== 'stopping' && sandbox?.stage
    if (!isolated || !(failed || comesUp || phase === 'setting_up')) return []
    const STAGES = ['folder', 'sandbox', 'check', 'setup']
    const at = STAGES.indexOf((failed && sandbox?.failure?.stage) || sandbox?.stage || 'setup')
    const before = ['Worktree', 'Container and its image', 'What Claude needs in the image']
    const setup = details?.setup ?? []
    const first = setup.findIndex(({ done }) => !done)
    const inSetup = STAGES[at] === 'setup'
    const current: SetupStep['state'] = failed ? 'failed' : 'now'
    const stateOf = (isDone: boolean, isCurrent: boolean): SetupStep['state'] =>
      isDone ? 'done' : isCurrent ? current : 'next'
    return [
      ...before.map((name, index) => ({ name, state: stateOf(index < at, index === at) })),
      ...setup.map(({ command, done }, index) => ({
        name: command,
        state: stateOf(inSetup && done, inSetup && index === first)
      }))
    ]
  })

  const settings = $derived(details?.settings ?? 'current')
  let config = $state.raw<SandboxConfig>()
  let refused = $state('')
  const needsConfig = $derived(settings === 'not_approved' || settings === 'invalid')

  async function readConfig() {
    config = await workspace.sandboxConfig(session.project)
    void environment.measure()
  }
  $effect(() => {
    if (needsConfig) untrack(() => void readConfig())
  })

  async function approve() {
    if (!config) return
    const answer = await workspace.approveSandboxConfig(session.project, config)
    refused = typeof answer === 'string' ? answer : ''
    await readConfig()
  }

  async function open(action: Promise<void>) {
    environment.problem = ''
    try {
      await action
    } catch (error) {
      environment.problem = String(error)
    }
  }

  const act = (what: Act) =>
    void environment.run(({ Stop: 'stop', Restart: 'restart', Rebuild: 'rebuild' } as const)[what])

  /** "2d 3h", "3h 12m", or as in the chat. */
  function longer(since: number): string {
    const minutes = Math.floor((now - since) / 60_000)
    if (minutes < 60) return elapsed(since, now)
    const hours = Math.floor(minutes / 60)
    return hours < 24 ? `${hours}h ${minutes % 60}m` : `${Math.floor(hours / 24)}d ${hours % 24}h`
  }

  const size = (megabytes: number) =>
    megabytes < 1024 ? `${megabytes} MB` : `${+(megabytes / 1024).toFixed(1)} GB`
  /** Before the first start, the settings are not read yet. */
  const unlimited = $derived(isolated ? 'Set when it starts' : 'No limit')
  const memory = $derived.by(() => {
    const { memoryUsedMb: used, memoryLimitMb: limit } = details ?? {}
    if (!limit) return unlimited
    if (used === undefined) return `Up to ${size(limit)}`
    return `${size(used)} of ${size(limit)}`
  })
  const cpu = $derived(
    details?.cpus ? `${details.cpus} ${details.cpus === 1 ? 'core' : 'cores'}` : unlimited
  )
</script>

{#if !sandbox}
  <Blank>{environment.problem || 'Loading…'}</Blank>
{:else}
  <Environment
    {sidebar}
    {about}
    {place}
    busy={session.working}
    {steps}
    log={['setup_failed', 'failed'].includes(sandbox.phase) ? sandbox.failure?.log : undefined}
    problem={environment.problem || refused}
    path={session.info.folder}
    ports={details?.ports ?? []}
    onfix={() =>
      void environment.run(
        sandbox.elsewhere ? 'rebuild' : phase === 'unavailable' ? 'start' : 'retry'
      )}
    onact={act}
    apps={session.worktree.condition === 'ready' ? installedApps.shown : []}
    onopen={(app) => void open(openIn(app, session.info.folder))}
    onport={canOpenApps() ? (port) => void open(openServer(port)) : undefined}
  >
    {#snippet notice()}
      {#if phase === 'running' && sandbox.failure}
        <p class="notice">The last try to make a new container failed: {sandbox.failure.message}</p>
      {/if}
      {#if needsConfig && config && (config.problem || !config.approved)}
        <SandboxApproval {config} onapprove={approve} onreload={readConfig} />
      {:else if settings === 'changed'}
        <p class="notice">
          The sandbox settings have changed. They apply the next time Claude starts, or now with a
          rebuild. {#if sidebar.terminals.length}Both end the shells in this session’s terminals.{/if}
        </p>
      {/if}
    {/snippet}
    {#snippet rebuilding()}
      This makes a new container from the project’s settings and runs setup again. Anything
      installed by hand in the old one is lost.
    {/snippet}
    {#snippet folds(rebuild)}
      {#if isolated}
        <Fold {sidebar} id="sandbox" title={kind} note={details?.name ?? 'Not made yet'}>
          <Facts>
            {#if details?.name}
              <dt>Name</dt>
              <dd><Copyable text={details.name} what="container name" /></dd>
            {/if}
            {#if details?.id}
              <dt>ID</dt>
              <dd><Copyable text={details.id.slice(0, 12)} what="container ID" /></dd>
            {/if}
            <dt>Runtime</dt>
            <dd>{runtime}</dd>
            {#if details?.image}
              <dt>Image</dt>
              <dd><code>{details.image}</code></dd>
            {/if}
            {#if details?.name && !['working', 'setting_up', 'deleting', 'unavailable'].includes(sandbox.phase)}
              <dd class="second">
                <Button size="compact" kind="second" onclick={rebuild}>Rebuild…</Button>
              </dd>
            {/if}
          </Facts>
        </Fold>
      {/if}
      <Fold
        {sidebar}
        id="resources"
        title="Resources"
        note={memory === cpu ? memory : `${memory}, ${cpu}`}
      >
        <Facts>
          <dt>Memory</dt>
          <dd>{memory}</dd>
          <dt>CPU</dt>
          <dd>{cpu}</dd>
        </Facts>
      </Fold>
      <Fold
        {sidebar}
        id="branch"
        title="Branch"
        note="{session.info.branch} from {session.info.baseBranch}"
      >
        <Facts>
          <dt>Branch</dt>
          <dd><Copyable text={session.info.branch} what="branch name" /></dd>
          <dt>From</dt>
          <dd>{session.info.baseBranch}</dd>
        </Facts>
      </Fold>
      <Fold
        {sidebar}
        id="reach"
        title="What it can reach"
        note={isolated ? 'This worktree, the internet' : 'Everything that you can'}
      >
        <Facts wide>
          {#if isolated}
            {#each details?.mounts ?? [] as { purpose, path, access }, index (index)}
              <dt>{purpose}</dt>
              <dd>
                <code>{path}</code>{#if access === 'read'}<span>read only</span>{/if}
              </dd>
            {/each}
            {#if !details?.mounts.length}
              <dt>Files</dt>
              <dd>This worktree, and what Claude needs. Listed once it has started</dd>
            {/if}
            <dt>Network</dt>
            <dd>The internet, and servers on this computer</dd>
          {:else}
            <dt>Files</dt>
            <dd>Every file that you can open, because this session has no container</dd>
            <dt>Network</dt>
            <dd>The internet, and servers on this computer</dd>
            <dt>Credentials</dt>
            <dd>All that your programs can use</dd>
          {/if}
        </Facts>
        {#if !isolated}
          <p class="notice">
            A container sees only the worktree and what Claude needs. New sessions get one, unless
            the sandbox settings choose this computer. This one stays as it is.
          </p>
        {/if}
      </Fold>
    {/snippet}
  </Environment>
{/if}

<style>
  .notice {
    margin: 14px 0 0;
    color: var(--soft);
    line-height: 20px;
    text-wrap: pretty;
  }

  dd span {
    flex: none;
    margin-left: 4px;
    color: var(--muted);
    font-size: 12px;
  }
</style>
