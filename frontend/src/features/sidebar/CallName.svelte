<script lang="ts">
  import { isScript, type Call } from '../../state/calls'
  import { many } from '../../state/status'
  import { base, folder } from './windows'

  /** What a call acts on, on one line. */
  let { call }: { call: Call } = $props()

  const lines = $derived(call.title.trimEnd().split('\n'))
</script>

{#if isScript(call)}
  <!-- Its first line says little, so what it is for comes first. -->
  {#if call.description}<b class="plain">{call.description}</b>{/if}
  <i>{many(lines.length, 'line')}, {lines[0]}</i>
{:else if call.path}
  <b>{base(call.path)}</b> <i>{folder(call.path)}</i>
{:else if call.attachment}
  <b>{call.attachment}</b> <i>attached</i>
{:else if call.kind === 'agent' || call.kind === 'question'}
  <b class="plain">{call.title}</b>
{:else}
  <b>{call.title || call.name}</b>
{/if}

<style>
  b {
    color: var(--soft);
    font: 12.5px var(--mono);
  }

  .plain {
    font: 13px var(--sans);
  }

  i {
    margin-left: 3px;
    color: var(--faint);
    font: 12.5px var(--mono);
  }

  :global(:is(button:hover, [aria-current='true'])) b {
    color: var(--text);
  }

  :global([aria-current='true']) i {
    color: var(--muted);
  }
</style>
