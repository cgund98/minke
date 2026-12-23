<script lang="ts">
  /** Amber and still when something needs the person; neutral and pulsing while something runs. */
  let { kind }: { kind: 'needs' | 'working' } = $props()
</script>

<span class={kind} aria-hidden="true"></span>

<style>
  span {
    display: block;
    flex: none;
    width: 8px;
    height: 8px;
    border-radius: 50%;
    background: var(--needs-dot);
  }

  .working {
    background: var(--busy);
    animation: pulse 1.6s ease-in-out infinite;
  }

  @keyframes pulse {
    50% {
      opacity: 0.3;
    }
  }
</style>
