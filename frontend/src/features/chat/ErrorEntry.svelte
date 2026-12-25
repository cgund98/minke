<script lang="ts">
  import type { Snippet } from 'svelte'
  import Button from '../../components/ui/Button.svelte'
  import Dot from '../../components/ui/Dot.svelte'
  import Icon from '../../components/ui/Icon.svelte'
  import Inline from '../../components/ui/Inline.svelte'
  import type { SessionError } from '../../state/session-error'
  import Countdown from './Countdown.svelte'

  interface Props extends Pick<SessionError, 'title' | 'text' | 'output' | 'retry'> {
    /** What the one button says. */
    label?: string
    onsolve?: () => void
    /** For an error that the person can solve in Settings. */
    onsettings?: () => void
    /** Below the text. */
    children?: Snippet
    /** In place of the one button. */
    buttons?: Snippet
  }

  let { title, text, output, retry, label, onsolve, onsettings, children, buttons }: Props =
    $props()

  let details = $state(false)
  let copied = $state(false)
  const id = $props.id()

  async function copy() {
    await navigator.clipboard.writeText(output ?? '')
    copied = true
  }
</script>

<!-- An error of one session, where it happened. -->
<section aria-label="Error">
  {#if retry}<span class="dot"><Dot kind="working" /></span>
  {:else}<span class="alert"><Icon name="alert" /></span>{/if}
  <div>
    <div role={retry ? 'status' : 'alert'}>
      <b>{title}</b>
      {#if text}<p><Inline {text} /></p>{/if}
    </div>
    {#if retry}
      <p>
        <Countdown until={retry.at} />, attempt {retry.attempt} of {retry.maxAttempts}
      </p>
    {/if}
    {@render children?.()}
    {#if details}
      <div class="output" {id}>
        <!-- It takes focus so that the keyboard can scroll it. -->
        <!-- svelte-ignore a11y_no_noninteractive_tabindex -->
        <pre tabindex="0" aria-label="Error output">{output}</pre>
        <span>
          <Button size="small" kind="plain" onclick={copy}>{copied ? 'Copied' : 'Copy'}</Button>
        </span>
      </div>
    {/if}
    {#if (label && onsolve) || onsettings || buttons || output}
      <div class="actions">
        {@render buttons?.()}
        {#if label && onsolve}<Button size="compact" onclick={onsolve}>{label}</Button>{/if}
        {#if onsettings}
          <Button size="compact" kind="second" onclick={onsettings}>Open Settings</Button>
        {/if}
        {#if output}
          <Button
            size="compact"
            kind="plain"
            aria-expanded={details}
            aria-controls={id}
            onclick={() => (details = !details)}
          >
            {details ? 'Hide details' : 'Details'}
          </Button>
        {/if}
      </div>
    {/if}
  </div>
</section>

<style>
  section {
    display: grid;
    grid-template-columns: 16px minmax(0, 1fr);
    gap: 0 10px;
    margin-top: 22px;
  }

  .alert {
    margin-top: 3px;
    color: var(--error);
  }

  .dot {
    margin: 7px 4px 0;
  }

  b {
    font-weight: 550;
  }

  p {
    margin: 0;
    color: var(--soft);
    overflow-wrap: anywhere;
  }

  .actions {
    display: flex;
    gap: 6px;
    margin-top: 10px;
  }

  .output {
    position: relative;
    margin-top: 10px;
  }

  pre {
    max-height: 150px;
    margin: 0;
    padding: 9px 64px 9px 12px;
    overflow: auto;
    border: 1px solid var(--line);
    border-radius: 7px;
    background: var(--field);
    color: var(--soft);
    font: 12px/19px var(--mono);
    overflow-wrap: anywhere;
    white-space: pre-wrap;
  }

  .output span {
    position: absolute;
    top: 7px;
    right: 7px;
  }
</style>
