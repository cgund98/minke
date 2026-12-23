<script lang="ts">
  /** When Claude tries again, counting down. */
  let { until }: { until: number } = $props()

  let now = $state(Date.now())
  const left = $derived(Math.ceil((until - now) / 1000))

  $effect(() => {
    const timer = setInterval(() => (now = Date.now()), 500)
    return () => clearInterval(timer)
  })
</script>

<span>{left > 0 ? `Trying again in ${left}s` : 'Trying now'}</span>

<style>
  span {
    font-variant-numeric: tabular-nums;
  }
</style>
