<script lang="ts">
  import Icon from '../../components/ui/Icon.svelte'
  import Inline from '../../components/ui/Inline.svelte'
  import type { FilePlace } from '../../state/file-links'
  import type { Activity } from '../../state/activity.svelte'
  import type { Call } from '../../state/calls'
  import type { Message } from '../../state/types'
  import Prose from '../sidebar/Prose.svelte'
  import CallList from './CallList.svelte'
  import Feedback from './Feedback.svelte'
  import Turn from './Turn.svelte'

  interface Props {
    message: Message
    activity: Activity
    /** Shows a call in Activity. */
    oncall: (call: Call, line: HTMLElement) => void
    /** What pressing a file does, or nothing if there is nothing to show. */
    linkTo: (path: string) => (() => void) | undefined
    /** The folder of the worktree, for the files that Claude names in full. */
    folder?: string
    /** Opens a file that Claude names. */
    onfile?: (place: FilePlace) => void
  }

  let { message, activity, oncall, linkTo, folder = '', onfile }: Props = $props()
</script>

{#if message.kind === 'user'}
  {const pictures = $derived(message.files.filter((file) => file.image))}
  {const others = $derived(message.files.filter((file) => !file.image))}
  <div class="user">
    <span class="sr">You:</span>
    {#if pictures.length}
      <div class={['pictures', { one: pictures.length === 1 }]}>
        {#each pictures as { id, name, image } (id)}<img
            src={image}
            alt={name}
            title={name}
          />{/each}
      </div>
    {/if}
    {#if others.length}
      <div class="files">
        {#each others as { id, name } (id)}
          <span title={name}><Icon name="file" size={14} /><span>{name}</span></span>
        {/each}
      </div>
    {/if}
    {#if message.text}<p>{message.text}</p>{/if}
    {#if message.note}<small>{message.note}</small>{/if}
  </div>
{:else if message.kind === 'feedback'}
  <Feedback lead={message.text} note={message.note} items={message.items} {linkTo} />
{:else if message.kind === 'record'}
  <p class="record">
    {message.text}
    {#if message.code}<code>{message.code}</code>{/if}
  </p>
{:else}
  <Turn>
    <div class="agent">
      {#each message.parts as part, index (index)}
        {#if part.kind === 'text'}<p><Inline text={part.text} /></p>
        {:else if part.kind === 'markdown'}<Prose text={part.text} chatIn={folder} {onfile} />
        {:else if part.kind === 'calls'}<CallList group={part} {activity} {oncall} />
        {:else}
          <ul>
            {#each part.items as item, index (index)}<li><Inline text={item} /></li>{/each}
          </ul>
        {/if}
      {/each}
    </div>
  </Turn>
{/if}

<style>
  .user {
    display: grid;
    justify-items: end;
    gap: 6px;
    max-width: 560px;
    margin: 24px 0 24px auto;
  }

  .user:first-child {
    margin-top: 0;
  }

  .user p {
    margin: 0;
    padding: 9px 14px;
    border-radius: 10px;
    background: var(--bubble);
    overflow-wrap: anywhere;
    white-space: pre-wrap;
  }

  .user small {
    color: var(--muted);
    font-size: 12.5px;
  }

  .pictures {
    display: grid;
    grid-template-columns: repeat(3, 1fr);
    gap: 8px;
  }

  .pictures img {
    display: block;
    width: 100%;
    aspect-ratio: 16 / 10;
    border: 1px solid var(--line);
    border-radius: 9px;
    object-fit: cover;
    object-position: top;
  }

  .pictures.one {
    grid-template-columns: auto;
  }

  .one img {
    width: auto;
    max-width: 100%;
    max-height: 200px;
    aspect-ratio: auto;
  }

  .files {
    display: flex;
    flex-wrap: wrap;
    justify-content: flex-end;
    gap: 6px;
  }

  .files > span {
    display: flex;
    align-items: center;
    gap: 7px;
    max-width: 270px;
    height: 30px;
    padding: 0 11px 0 9px;
    border: 1px solid var(--line);
    border-radius: 8px;
    color: var(--soft);
    font-size: 13px;
  }

  .files span span {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .agent {
    display: grid;
    /* The long lines of a list of calls are cut, and do not widen it. */
    grid-template-columns: minmax(0, 1fr);
    gap: 10px;
    overflow-wrap: anywhere;
  }

  .agent > p,
  .agent > ul {
    margin: 0;
    text-wrap: pretty;
  }

  .agent > ul {
    padding-left: 18px;
  }

  .agent > ul > li {
    padding-left: 4px;
  }

  .agent > ul > li::marker {
    color: var(--muted);
  }

  .record {
    margin: 12px 0;
    color: var(--muted);
    font-size: 13px;
  }

  .record code {
    color: var(--soft);
  }
</style>
