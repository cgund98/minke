<script lang="ts">
  import type { Snippet } from 'svelte'
  import type { HTMLButtonAttributes } from 'svelte/elements'

  interface Props extends HTMLButtonAttributes {
    kind?: 'primary' | 'second' | 'plain' | 'danger'
    size?: 'small' | 'compact' | 'medium' | 'large'
    children: Snippet
  }

  let { kind = 'primary', size = 'medium', children, ...rest }: Props = $props()
</script>

<button type="button" class={[kind, size]} {...rest}>{@render children()}</button>

<style>
  button {
    display: inline-flex;
    align-items: center;
    gap: 7px;
    height: 30px;
    padding: 0 14px;
    border-radius: 7px;
    font-size: 13px;
    font-weight: 500;
    white-space: nowrap;
  }

  .large {
    height: 34px;
    font-size: 13.5px;
  }

  .small {
    gap: 5px;
    height: 20px;
    padding: 0 8px;
    border-radius: 5px;
    font-size: 12px;
    line-height: 20px;
  }

  .compact {
    height: 26px;
    padding: 0 10px;
    border-radius: 6px;
    font-size: 12.5px;
  }

  button:disabled {
    opacity: 0.5;
    pointer-events: none;
  }

  .primary {
    background: var(--button);
    color: var(--button-text);
  }

  .primary:hover {
    background: var(--button-hover);
  }

  .second {
    box-shadow: inset 0 0 0 1px var(--outline);
  }

  .plain {
    padding: 0 11px;
    color: var(--soft);
  }

  .second:hover,
  .plain:hover {
    background: var(--veil);
  }

  .danger {
    background: var(--danger);
    color: var(--danger-text);
  }

  .danger:hover {
    background: var(--danger-hover);
  }
</style>
