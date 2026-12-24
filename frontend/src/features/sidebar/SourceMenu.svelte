<script lang="ts">
  import SearchSelect from '../../components/ui/SearchSelect.svelte'

  interface Props {
    base: string
    /** Whether the branch has commits, which go along. */
    moves: boolean
    /** The branches that can be the source. */
    sources: () => Promise<string[]>
    onpick: (base: string) => void
  }

  /** The source branch in the bar. Picking another one moves the branch at once. */
  let { base, moves, sources, onpick }: Props = $props()

  let names = $state.raw<string[]>([])
  let open = $state(false)

  // Git may have made or deleted some since the last time.
  $effect(() => {
    if (open) void sources().then((found) => (names = found))
  })

  const find = (text: string) => ({
    heading: moves ? 'Move this branch onto' : 'Start this branch from',
    items: names.filter((name) => name.toLowerCase().includes(text)).map((value) => ({ value }))
  })
</script>

<SearchSelect
  label="Source branch"
  value={base}
  search="Search branches"
  width={260}
  {find}
  onpick={(name) => name !== base && onpick(name)}
  bind:open
/>
