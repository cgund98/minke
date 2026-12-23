<script lang="ts">
  let { added, removed }: { added: number; removed: number } = $props()
</script>

<span class="added">+{added}</span> <span class="removed">−{removed}</span>

<style>
  .added {
    color: var(--add);
  }

  .removed {
    color: var(--del);
  }
</style>
