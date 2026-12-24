<script lang="ts">
  import type { Activity } from '../../state/activity.svelte'
  import { fieldsOf, isScript, parsed, type Call, type CallDetail } from '../../state/calls'
  import type { FilePlace } from '../../state/file-links'
  import { many } from '../../state/status'
  import CallOutput, { MOST_LINES } from './CallOutput.svelte'
  import CallRow from './CallRow.svelte'
  import DiffLines from './DiffLines.svelte'
  import Prose from './Prose.svelte'
  import Source from './Source.svelte'
  import { base } from './windows'

  interface Props {
    activity: Activity
    call: Call
    detail: CallDetail
    /** Whether the calls of a subagent belong here, because no list shows them. */
    withInner: boolean
    /** The folder of the worktree, for the files that a subagent names in full. */
    folder: string
    onfile: (place: FilePlace) => void
  }

  let { activity, call, detail, withInner, folder, onfile }: Props = $props()

  /** Lines of a script that show before what it printed. */
  const SCRIPT_LINES = 14

  const words = $derived(activity.words.trim().toLowerCase())
  const result = $derived(detail.result)
  const output = $derived(result?.output ?? '')
  const fields = $derived(fieldsOf(detail.input))
  const prompt = $derived(fields.find(([name]) => name === 'prompt')?.[1])
  const inner = $derived(activity.innerOf(call))
  const goesOn = $derived(activity.goesOn(call))
  /** What came back from a subagent in the background is only that it has started. */
  const answer = $derived(result?.background ? activity.saidBy(call) : output)

  /** A long part shows in full if someone asked, or if words that they look for are in it. */
  const isWhole = (part: string, text: string) =>
    activity.whole.has(`${part}:${call.key}`) || (!!words && text.toLowerCase().includes(words))
  function toggle(part: string) {
    const name = `${part}:${call.key}`
    if (!activity.whole.delete(name)) activity.whole.add(name)
  }

  const excerpt = $derived(result?.excerpt)
  const read = $derived(excerpt?.text.replace(/\r?\n$/, '').split(/\r?\n/) ?? [])
  const readWhole = $derived(read.length <= MOST_LINES || isWhole('read', excerpt?.text ?? ''))
</script>

{#snippet printed(look?: 'command' | 'results')}
  <CallOutput
    text={output}
    {look}
    whole={isWhole('output', output)}
    ontoggle={() => toggle('output')}
  />
{/snippet}

{#if activity.raw.has(call.key)}
  {const sent = $derived(JSON.stringify({ name: call.name, input: parsed(detail.input) }, null, 2))}
  <h4>Sent</h4>
  <CallOutput text={sent} whole={isWhole('sent', sent)} ontoggle={() => toggle('sent')} />
  <h4>Returned</h4>
  {#if output}{@render printed()}{:else}<p>Nothing</p>{/if}
{:else if call.kind === 'command'}
  <div class={{ script: isScript(call) }}>
    <CallOutput
      text={call.title}
      prompt
      most={SCRIPT_LINES}
      whole={isWhole('script', call.title)}
      ontoggle={() => toggle('script')}
    />
  </div>
  {#if output}{@render printed('command')}
  {:else if result}<p>It printed nothing.</p>{/if}
{:else if result?.patch?.length}
  <DiffLines hunks={result.patch} />
{:else if result?.image}
  <img src={result.image} alt={base(call.path ?? call.title)} />
{:else if excerpt}
  <div class="read">
    <Source
      lines={readWhole ? read : read.slice(0, MOST_LINES)}
      first={excerpt.first}
      path={call.path ?? ''}
      edits={[]}
      wrap
    />
    {#if !readWhole}
      <button type="button" onclick={() => toggle('read')}>Show all {read.length} lines</button>
    {/if}
  </div>
{:else if call.kind === 'agent'}
  {#if prompt}
    <h4>Asked</h4>
    <div class="words"><Prose text={prompt} chatIn={folder} {onfile} /></div>
  {/if}
  {#if withInner && inner.length}
    <h4>Its {many(inner.length, 'call')}</h4>
    <ul>
      {#each inner as each (each.key)}
        <li>
          <CallRow
            call={each}
            among={inner}
            current={false}
            onclick={() => activity.show(each.key)}
          />
        </li>
      {/each}
    </ul>
  {/if}
  {#if answer}
    <h4>{goesOn ? 'Said last' : 'Answered'}</h4>
    <div class="words"><Prose text={answer} chatIn={folder} {onfile} /></div>
  {:else if goesOn && result}<p>It works in the background.</p>{/if}
{:else}
  {#if fields.length}
    <dl>
      {#each fields as [name, value] (name)}
        <div>
          <dt>{name}</dt>
          <dd>{value}</dd>
        </div>
      {/each}
    </dl>
  {/if}
  {#if output}{@render printed(call.kind === 'search' ? 'results' : undefined)}
  {:else if result}<p>It returned nothing.</p>{/if}
{/if}

<style>
  h4 {
    margin: 0;
    padding: 8px 12px 0;
    color: var(--muted);
    font-size: 12px;
    font-weight: 500;
  }

  p {
    margin: 0;
    padding: 6px 12px 10px;
    color: var(--muted);
  }

  .words {
    padding: 6px 12px 10px;
    color: var(--soft);
  }

  /* So that it is plain where the script ends and what it printed begins. */
  .script {
    padding-bottom: 8px;
    border-bottom: 1px solid var(--line);
  }

  .read {
    padding-top: 6px;
  }

  .read button {
    height: 26px;
    padding: 0 14px 0 44px;
    color: var(--muted);
    font-size: 12px;
  }

  .read button:hover {
    color: var(--text);
  }

  ul {
    margin: 0;
    padding: 2px 4px 6px;
    list-style: none;
  }

  /* Never larger than it is. */
  img {
    display: block;
    max-width: calc(100% - 24px);
    margin: 12px;
    border-radius: 4px;
  }

  dl {
    margin: 0;
    padding: 6px 12px 0;
    font: 12px/19px var(--mono);
  }

  dl div {
    display: flex;
    gap: 1ch;
  }

  dt {
    flex: none;
    color: var(--muted);
  }

  dt::after {
    content: ':';
  }

  dd {
    min-width: 0;
    margin: 0;
    overflow-wrap: anywhere;
    white-space: pre-wrap;
  }
</style>
