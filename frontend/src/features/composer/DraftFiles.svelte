<script lang="ts">
  import BlobImage from '../../components/ui/BlobImage.svelte'
  import Button from '../../components/ui/Button.svelte'
  import Icon from '../../components/ui/Icon.svelte'
  import type { Draft, DraftFile } from '../../state/draft.svelte'

  /** The files that go with the next message. */
  interface Props {
    draft: Draft
    /** Something that had the focus is gone. */
    onfocus: () => void
  }

  let { draft, onfocus }: Props = $props()

  /** Pictures that the browser cannot draw. */
  let broken = $state.raw<DraftFile[]>([])
  const isPicture = (file: DraftFile) =>
    file.content.type.startsWith('image/') && !broken.includes(file)
</script>

<ul aria-label="Files to send">
  {#if draft.skill}
    <!-- First, because the skill is what Claude starts with. -->
    <li class="skill">
      <Icon name="skill" size={14} />
      <span class="name" title={draft.skill.description}>{draft.skill.name}</span>
      <button
        type="button"
        class="remove"
        aria-label="Remove skill {draft.skill.name}"
        onclick={() => {
          draft.skill = undefined
          onfocus()
        }}
      >
        <Icon name="close" size={12} />
      </button>
    </li>
  {/if}
  {#each draft.files as file (file.id)}
    <li>
      {#if file.state === 'copying'}<span class="dot"></span><span class="sr">Copying</span>
      {:else if isPicture(file)}
        <span class="picture">
          <BlobImage content={file.content} alt="" onerror={() => (broken = [...broken, file])} />
        </span>
      {:else}<Icon name="file" size={14} />{/if}
      <span class="name" title={file.name}>{file.name}</span>
      {#if file.state === 'failed'}
        <span class="why" role="alert" title={file.problem}>not copied</span>
        <Button
          size="small"
          kind="plain"
          aria-label="Try again to copy {file.name}"
          onclick={() => {
            draft.copy(file)
            onfocus()
          }}
        >
          Try again
        </Button>
      {:else if file.state === 'refused'}
        <span class="why" role="alert">{file.problem}</span>
      {/if}
      <button
        type="button"
        class="remove"
        aria-label="Remove {file.name}"
        onclick={() => {
          draft.remove(file)
          onfocus()
        }}
      >
        <Icon name="close" size={12} />
      </button>
    </li>
  {/each}
</ul>

<style>
  ul {
    display: flex;
    flex-wrap: wrap;
    gap: 6px;
    max-height: 96px;
    margin: 8px 0 0;
    padding: 0 10px;
    overflow-y: auto;
    font-size: 12.5px;
    list-style: none;
  }

  li {
    display: flex;
    align-items: center;
    gap: 7px;
    max-width: 100%;
    height: 28px;
    padding: 0 4px 0 8px;
    border: 1px solid var(--line);
    border-radius: 7px;
    color: var(--soft);
  }

  .skill {
    color: var(--accent);
  }

  .name {
    max-width: 180px;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .picture {
    flex: none;
    width: 28px;
    height: 20px;
    margin-left: -4px;
    overflow: hidden;
    border-radius: 4px;
  }

  .dot {
    flex: none;
    width: 8px;
    height: 8px;
    margin: 0 3px;
    border-radius: 50%;
    background: var(--muted);
    animation: copying 1.2s ease-in-out infinite alternate;
  }

  @keyframes copying {
    to {
      opacity: 0.35;
    }
  }

  @media (prefers-reduced-motion: reduce) {
    .dot {
      animation: none;
    }
  }

  .why {
    color: var(--error);
    white-space: nowrap;
  }

  .remove {
    display: grid;
    flex: none;
    place-items: center;
    width: 20px;
    height: 20px;
    border-radius: 5px;
    color: var(--muted);
  }

  .remove:hover {
    background: var(--selected);
    color: var(--text);
  }
</style>
