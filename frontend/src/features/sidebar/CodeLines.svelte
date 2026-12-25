<script lang="ts">
  import { coloring } from './coloring.svelte'
  import Highlighted from './Highlighted.svelte'
  import type { Language } from './syntax'

  /** The lines of a code block, for a `pre`. */
  let { lines, language }: { lines: string[]; language: Language | undefined } = $props()

  const parts = coloring(() => ({ lines, language }))
</script>

{#each lines.keys() as index (index)}<Highlighted
    tokens={[...parts(index), { text: '\n' }]}
  />{/each}
