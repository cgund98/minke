<script lang="ts">
  import Inline from '../../components/ui/Inline.svelte'
  import type { PictureAnswer } from '../../components/ui/picture-loading'
  import type { FilePlace } from '../../state/file-links'
  import type { Activity } from '../../state/activity.svelte'
  import type { Call } from '../../state/calls'
  import type { Attachment, Message } from '../../state/types'
  import Prose from '../sidebar/Prose.svelte'
  import CallList from './CallList.svelte'
  import Feedback from './Feedback.svelte'
  import SentFiles from './SentFiles.svelte'
  import Turn from './Turn.svelte'

  interface Props {
    message: Message
    activity: Activity
    /** Shows a call in Activity. */
    oncall: (call: Call, line: HTMLElement) => void
    /** Returns a picture that the person has sent. */
    picture?: (id: string) => Promise<PictureAnswer>
    onattachment?: (file: Attachment) => void
    /** Opens the SKILL.md of a skill that the message asked for. */
    onskill?: (name: string) => void
    /** Returns a picture of the worktree. Without it, they are links. */
    worktreePicture?: (path: string) => Promise<PictureAnswer>
    /** Nothing follows it in the conversation. */
    isLast?: boolean
    /** Claude is still at work on this message. */
    working?: boolean
    /** Claude is at work on this or another message, and may change a picture. */
    changing?: boolean
    /** What pressing a file does, or nothing if there is nothing to show. */
    linkTo: (path: string) => (() => void) | undefined
    /** The folder of the worktree, for the files that Claude names in full. */
    folder?: string
    /** Opens a file that Claude names. */
    onfile?: (place: FilePlace) => void
  }

  let {
    message,
    activity,
    oncall,
    picture = () => Promise.resolve('No longer there'),
    onattachment,
    onskill,
    worktreePicture,
    isLast = false,
    working = false,
    changing = false,
    linkTo,
    folder = '',
    onfile
  }: Props = $props()
</script>

{#if message.kind === 'user'}
  <div class="user">
    <span class="sr">You:</span>
    {#if message.skill}
      <!-- Before the files, because the skill is what Claude starts with. -->
      {#if onskill}
        <button
          type="button"
          class="skill"
          title="Open SKILL.md"
          onclick={() => onskill(message.skill!)}
        >
          {message.skill}
        </button>
      {:else}<span class="skill">{message.skill}</span>{/if}
    {/if}
    {#if message.files.length}<SentFiles
        files={message.files}
        load={picture}
        onopen={onattachment}
      />{/if}
    {#if message.text}<p>{message.text}</p>{/if}
    {#if message.note}<small>{message.note}</small>{/if}
  </div>
{:else if message.kind === 'feedback'}
  {#if message.files.length}
    <div class="user"><SentFiles files={message.files} load={picture} onopen={onattachment} /></div>
  {/if}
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
        {:else if part.kind === 'markdown'}<Prose
            text={part.text}
            chatIn={folder}
            {onfile}
            picture={worktreePicture}
            waits={working}
            {changing}
          />
        {:else if part.kind === 'calls'}<CallList
            group={part}
            {activity}
            isLast={isLast && index === message.parts.length - 1}
            {working}
            {oncall}
          />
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
    /* A wide picture is scaled down to the message, and does not widen the column. */
    grid-template-columns: minmax(0, 1fr);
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

  .skill {
    color: var(--accent);
    text-align: left;
    overflow-wrap: anywhere;
  }

  button.skill:hover {
    text-decoration: underline;
    text-underline-offset: 3px;
  }

  .user small {
    color: var(--muted);
    font-size: 12.5px;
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
