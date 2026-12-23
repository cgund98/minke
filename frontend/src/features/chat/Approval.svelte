<script lang="ts">
  import type { Snippet } from 'svelte'
  import Button from '../../components/ui/Button.svelte'
  import StripFrame from './StripFrame.svelte'

  interface Props {
    title: string
    /** What Claude wants to run or change. */
    command: string
    onanswer: (answer: 'once' | 'session' | 'deny') => void
    /** Where it happens. */
    children: Snippet
  }

  let { title, command, onanswer, children }: Props = $props()

  const id = $props.id()
</script>

<StripFrame ask={id}>
  <h2 {id}>{title}</h2>
  <code>{command}</code>
  <div class="row">
    <p>{@render children()}</p>
    <div class="actions">
      <Button size="large" kind="plain" onclick={() => onanswer('deny')}>Deny</Button>
      <Button size="large" kind="second" onclick={() => onanswer('session')}>
        Allow for this session
      </Button>
      <Button size="large" onclick={() => onanswer('once')}>Allow once</Button>
    </div>
  </div>
</StripFrame>

<style>
  code {
    display: block;
    max-height: 176px;
    margin: 8px 0 6px;
    overflow-y: auto;
    font: 13.5px/22px var(--mono);
    overflow-wrap: anywhere;
    white-space: pre-wrap;
  }

  p :global(code) {
    font-size: 12.5px;
  }
</style>
