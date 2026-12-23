<script lang="ts">
  import { elapsed } from '../../state/status'

  /** The time since something began, counting on. */
  let { since }: { since: number } = $props()

  let now = $state(Date.now())

  $effect(() => {
    const timer = setInterval(() => (now = Date.now()), 1000)
    return () => clearInterval(timer)
  })
</script>

{elapsed(since, now)}
