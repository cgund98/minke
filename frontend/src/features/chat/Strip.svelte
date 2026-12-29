<script lang="ts">
  import { placeName } from '../../state/runtimes'
  import Button from '../../components/ui/Button.svelte'
  import Dot from '../../components/ui/Dot.svelte'
  import Icon from '../../components/ui/Icon.svelte'
  import type { Schemas } from '../../api/events'
  import type { LiveSession } from '../../state/live-session.svelte'
  import type { LiveWorkspace } from '../../state/live-workspace.svelte'
  import { openInBrowser } from '../../infra/shell'
  import { hasNews } from '../../state/branch-steps'
  import type { WindowId } from '../../state/sidebar.svelte'
  import Approval from './Approval.svelte'
  import BranchStrip from './BranchStrip.svelte'
  import Elapsed from './Elapsed.svelte'
  import Questions from './Questions.svelte'
  import StripFrame from './StripFrame.svelte'

  interface Props {
    workspace: LiveWorkspace
    session: LiveSession
    /** The person has done what was asked. */
    ondone: () => void
    /** Opens a window in the sidebar. */
    onwindow: (id: WindowId) => void
    onarchive: () => void
  }

  let { workspace, session, ondone, onwindow, onarchive }: Props = $props()

  const head = $derived(session.head)
  const request = $derived(head?.requests?.[0])

  const branch = $derived(session.branch)
  /** Without a worktree, the chat says what is wrong. */
  const news = $derived(session.worktree.condition === 'ready' && branch.known && hasNews(branch))
  /** Claude rests because the person said so, and there is nothing to press about it. */
  const isJustStopped = $derived(
    head?.hold === 'stopped' && !head.canContinue && !session.held && !session.error
  )

  /** Why nothing goes on, although nothing is wrong. */
  const HOLDS: Record<string, string | undefined> = {
    stopped: 'Stopped',
    sandbox_stopped: 'The sandbox stopped',
    minke_quit: 'Minke was closed while Claude worked'
  }

  const ASKS: Partial<Record<Schemas['ChatTool']['kind'], string>> = {
    command: 'Claude asks to run a command',
    edit: 'Claude asks to change a file',
    read: 'Claude asks to read a file',
    web: 'Claude asks to use the web'
  }

  /** Runs what a button does, and returns to the message box. */
  function act(action: () => Promise<unknown>) {
    void action()
    ondone()
  }
</script>

{#snippet next(label: string, action: () => Promise<unknown>)}
  <Button size="small" kind="second" onclick={() => act(action)}>{label}</Button>
{/snippet}

<!-- Errors are not here but in the chat, or in a popup. -->
{#if session.archived}
  <StripFrame>
    <p>Archived</p>
    {@render next('Restore', () => workspace.restore(session))}
  </StripFrame>
{:else if request?.questions?.length}
  {#key request.id}
    <Questions
      questions={request.questions}
      onanswer={(answers) =>
        act(() =>
          session.answer(
            request.id,
            answers ? { decision: 'allow_once', answers } : { decision: 'deny' }
          )
        )}
    />
  {/key}
{:else if request}
  <Approval
    title={ASKS[request.tool.kind] ?? `Claude asks to use ${request.tool.name}`}
    command={request.tool.title || request.tool.description || request.tool.name}
    onanswer={(answer) => {
      const decision = { once: 'allow_once', session: 'allow_session', deny: 'deny' } as const
      act(() => session.answer(request.id, { decision: decision[answer] }))
    }}
  >
    {session.info.isolated
      ? `In ${placeName(session.info.runtime)}`
      : 'On this computer, without a sandbox'}, in
    <code>{session.info.folder}</code>
  </Approval>
{:else if head && ['working', 'setting_up'].includes(head.status)}
  <StripFrame>
    <p>
      <Dot kind="working" />
      <span>
        {head.status === 'setting_up' ? (head.activity ?? 'Starting') : 'Working'},
        <Elapsed since={Date.parse(head.since)} />
      </span>
    </p>
    <Button size="small" kind="second" onclick={() => act(() => session.stop())}>
      <Icon name="stop" size={12} />Stop
    </Button>
  </StripFrame>
{:else if head && !(news && isJustStopped) && (head.hold || head.canContinue || session.held || session.error)}
  <StripFrame>
    <p>{HOLDS[head.hold ?? ''] ?? 'Stopped'}</p>
    {#if session.error}<!-- Its button is in the chat. -->
    {:else if head.canContinue}{@render next('Continue', () => session.goOn())}
    {:else if session.held}{@render next('Send again', () => session.release())}{/if}
  </StripFrame>
{:else if news}
  <BranchStrip
    {branch}
    git={branch}
    sidebar={session.sidebar}
    {onwindow}
    {ondone}
    onhost={() => void openInBrowser(branch.codeReview.url)}
    {onarchive}
  />
{:else if session.info.isolated && session.skills.list.some(({ available }) => !available)}
  <!-- Never in the way of Claude's work: it waits until Claude rests. -->
  <StripFrame>
    <p>Your skills or agents have changed. A rebuild gives Claude the new list.</p>
    <Button size="small" kind="second" onclick={() => onwindow('environment')}>
      Open environment
    </Button>
  </StripFrame>
{/if}
<!-- When Claude is idle and the branch needs nothing, there is no strip. -->
