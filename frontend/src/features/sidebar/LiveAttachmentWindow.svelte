<script lang="ts">
  import type { Answer } from '../../api/request'
  import { keepTrying } from '../../components/ui/picture-loading'
  import type { Schemas } from '../../api/events'
  import type { LiveSession } from '../../state/live-session.svelte'
  import { attachmentWindow } from '../../state/sidebar.svelte'
  import FileWindow from './FileWindow.svelte'
  import PictureWindow from './PictureWindow.svelte'
  import { insteadOf, textOf } from './windows'

  /** A file that was sent. It never changes, so it is read once. */
  let { session, id, name }: { session: LiveSession; id: string; name: string } = $props()

  let answer = $state.raw<Answer<Schemas['AttachmentContent']>>()
  $effect(() => {
    const wanted = id
    return keepTrying(
      () => session.attachment(wanted),
      (next) => {
        answer = next
        return !!next.data || next.kind === 'attachment-not-found'
      }
    )
  })

  const content = $derived(answer?.data?.content)
  /** The agent can use this one, and the name alone says too little. */
  const place = $derived(answer?.data?.attachment.path)
  const gone = $derived(
    answer?.kind === 'attachment-not-found' ? 'This file is no longer there.' : answer?.problem
  )
  const window = $derived(attachmentWindow({ id, name }))
</script>

{#if content?.kind === 'image' && place}
  <PictureWindow
    {session}
    id={window}
    path={name}
    copied={place}
    inFinder={place}
    version={content.version}
    load={() => session.picture(id)}
  />
{:else}
  <FileWindow
    sidebar={session.sidebar}
    id={window}
    path={name}
    copied={place}
    inFinder={place}
    onproblem={(problem) => (session.problem = problem)}
    file={textOf(content)}
    instead={insteadOf(content) || gone || 'Loading…'}
  />
{/if}
