<script module lang="ts">
  // Drawn on a 16 by 16 grid, in the current text color.
  const PATHS = {
    archive: 'M2.5 3h11v3h-11zM3.5 6v7h9V6M6.5 8.5h3',
    attach:
      'm13.2 7.4-5.1 5.1a3.2 3.2 0 0 1-4.6-4.6l5.4-5.3a2.1 2.1 0 0 1 3 3L6.7 10.9a1 1 0 0 1-1.5-1.5l4.7-4.6',
    check: 'm3.5 8.3 3 3 6-6.3',
    close: 'm4 4 8 8M12 4l-8 8',
    comment:
      'M2.5 4A1.5 1.5 0 0 1 4 2.5h8A1.5 1.5 0 0 1 13.5 4v5.5A1.5 1.5 0 0 1 12 11H7.5l-3 2.5V11H4a1.5 1.5 0 0 1-1.5-1.5z',
    down: 'm4 6 4 4 4-4',
    failed: 'M13.75 8a5.75 5.75 0 1 1-11.5 0 5.75 5.75 0 0 1 11.5 0zM6 6l4 4M10 6l-4 4',
    file: 'M4 2.5h5L12 5.5v8H4zM9 2.5v3h3',
    folder: 'M2 12V4a1 1 0 0 1 1-1h3.3L8 4.75h5a1 1 0 0 1 1 1V12a1 1 0 0 1-1 1H3a1 1 0 0 1-1-1z',
    more: 'M3.5 8h.01M8 8h.01M12.5 8h.01',
    open: 'M2 12V4a1 1 0 0 1 1-1h3.3L8 4.75h4a1 1 0 0 1 1 1V7M2 12.5 4 7.7A1 1 0 0 1 5 7h9.3l-2 5.3a1 1 0 0 1-1 .7H2.6a.6.6 0 0 1-.6-.6z',
    plus: 'M8 3v10M3 8h10',
    right: 'm6 4 4 4-4 4',
    sandbox: 'M8 1.8 13.5 5v6L8 14.2 2.5 11V5zM2.7 5.1 8 8.2l5.3-3.1M8 8.2V14',
    search: 'M11.25 7a4.25 4.25 0 1 1-8.5 0 4.25 4.25 0 0 1 8.5 0zM10.2 10.2l3.3 3.3',
    send: 'M8 13V3.5M4 7.2l4-4 4 4',
    settings:
      'M2 5h6.5M12.5 5H14M2 11h1.5M7.5 11H14M12.5 5a2 2 0 1 1-4 0 2 2 0 0 1 4 0zM7.5 11a2 2 0 1 1-4 0 2 2 0 0 1 4 0z',
    stop: 'M4 4h8v8H4z'
  }

  export type IconName = keyof typeof PATHS
</script>

<script lang="ts">
  let { name, size = 16 }: { name: IconName; size?: number } = $props()
</script>

<svg class={name} width={size} height={size} viewBox="0 0 16 16" aria-hidden="true">
  <path d={PATHS[name]} />
</svg>

<style>
  svg {
    display: block;
    flex: none;
    fill: none;
    stroke: currentColor;
    stroke-width: 1.5;
    stroke-linecap: round;
    stroke-linejoin: round;
  }

  .more {
    stroke-width: 2;
  }

  .stop {
    fill: currentColor;
  }
</style>
