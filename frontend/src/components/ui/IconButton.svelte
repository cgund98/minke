<script lang="ts">
  import type { HTMLButtonAttributes } from 'svelte/elements'
  import Icon, { type IconName } from './Icon.svelte'

  interface Props extends HTMLButtonAttributes {
    icon: IconName
    label: string
    size?: number
    element?: HTMLButtonElement
  }

  let { icon, label, size = 16, element = $bindable(), ...rest }: Props = $props()
</script>

<button type="button" aria-label={label} title={label} bind:this={element} {...rest}>
  <Icon name={icon} {size} />
</button>

<style>
  button {
    display: grid;
    flex: none;
    place-items: center;
    width: 28px;
    height: 28px;
    border-radius: 6px;
    color: var(--muted);
  }

  button:disabled {
    opacity: 0.4;
  }

  button:hover:enabled,
  button[aria-expanded='true'] {
    background: var(--selected);
    color: var(--text);
  }
</style>
