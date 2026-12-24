<script lang="ts">
  import { readFile } from '../../mock/files'
  import { SAMPLE_APPS } from '../../mock/sandbox'
  import type { SampleSession } from '../../state/types'
  import OpenInItems from '../open-in/OpenInItems.svelte'
  import FileWindow from './FileWindow.svelte'
  import { MISSING } from './windows'

  /** A file of the sample data, with marks where the session changed it. */
  let { session, path }: { session: SampleSession; path: string } = $props()

  const file = $derived(readFile(session, path))
</script>

<FileWindow
  sidebar={session.sidebar}
  branch={session.branch}
  {path}
  file={file.kind === 'text' ? file : undefined}
  instead={file.kind === 'missing' ? MISSING : "This file's contents are not in the sample data."}
>
  {#snippet actions()}
    <!-- These need a real worktree. -->
    <OpenInItems apps={SAMPLE_APPS} onopen={() => {}} />
  {/snippet}
</FileWindow>
