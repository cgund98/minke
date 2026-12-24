<script lang="ts" generics="T extends string">
  import { Select } from 'bits-ui'
  import Icon from './Icon.svelte'

  interface Props {
    label: string
    value: T
    options: readonly T[]
    width: number
    /** Options that are shown, but cannot be chosen. */
    disabled?: readonly T[]
  }

  let { label, value = $bindable(), options, width, disabled = [] }: Props = $props()
</script>

<Select.Root
  type="single"
  bind:value={() => value as string, (next) => (value = next as T)}
  allowDeselect={false}
>
  <Select.Trigger class="trigger" aria-label="{label}: {value}">
    {value}
    <Icon name="down" size={12} />
  </Select.Trigger>
  <Select.Portal>
    <Select.Content
      class="popover"
      style="width: {width}px"
      align="start"
      sideOffset={4}
      collisionPadding={8}
    >
      {#each options as option (option)}
        <Select.Item
          class="item"
          value={option}
          label={option}
          disabled={disabled.includes(option)}
        >
          <span>{option}</span>
          {#if option === value}<Icon name="check" size={14} />{/if}
        </Select.Item>
      {/each}
    </Select.Content>
  </Select.Portal>
</Select.Root>
