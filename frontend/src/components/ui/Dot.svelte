<script lang="ts">
  /**
   * Amber and still when something needs the person; neutral and pulsing while something is in
   * progress. Green for a sandbox that is up, and a ring for one that is not.
   */
  let { kind }: { kind: 'needs' | 'working' | 'on' | 'off' } = $props()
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

  .on {
    background: var(--add);
  }

  .off {
    background: none;
    box-shadow: inset 0 0 0 1.5px var(--muted);
  }

  @keyframes pulse {
    50% {
      opacity: 0.3;
    }
  }
</style>
