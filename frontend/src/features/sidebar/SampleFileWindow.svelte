<script lang="ts">
  import { DropdownMenu } from 'bits-ui'
  import { readFile } from '../../mock/files'
  import type { SampleSession } from '../../state/types'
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
    <DropdownMenu.Group>
      <DropdownMenu.GroupHeading class="group">Open in</DropdownMenu.GroupHeading>
      <!-- These need a real worktree. -->
      {#each ['VS Code', 'Zed', 'Finder'] as app (app)}
        <DropdownMenu.Item class="item">{app}</DropdownMenu.Item>
      {/each}
    </DropdownMenu.Group>
    <DropdownMenu.Separator class="separator" />
  {/snippet}
</FileWindow>
