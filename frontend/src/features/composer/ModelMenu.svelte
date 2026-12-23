<script lang="ts">
  import { DropdownMenu } from 'bits-ui'
  import Icon from '../../components/ui/Icon.svelte'
  import { EFFORTS, MODELS } from '../../mock/rules'
  import type { ModelChoice } from '../../state/types'

  interface Props {
    choice: ModelChoice
    onchange: (choice: ModelChoice) => void
  }

  let { choice, onchange }: Props = $props()
</script>

{#snippet option(value: string, checked: boolean)}
  <span>{value}</span>
  {#if checked}<Icon name="check" size={14} />{/if}
{/snippet}

<DropdownMenu.Root>
  <DropdownMenu.Trigger
    class="trigger"
    style="height: 28px"
    aria-label="Model: {choice.model}, effort: {choice.effort}"
  >
    {choice.model} <span class="effort">{choice.effort}</span>
    <Icon name="down" size={12} />
  </DropdownMenu.Trigger>
  <DropdownMenu.Portal>
    <DropdownMenu.Content
      class="popover"
      style="width: 190px"
      side="top"
      align="end"
      sideOffset={4}
      collisionPadding={8}
    >
      <DropdownMenu.RadioGroup
        value={choice.model}
        onValueChange={(model) => onchange({ ...choice, model })}
      >
        <DropdownMenu.GroupHeading class="group">Model</DropdownMenu.GroupHeading>
        {#each MODELS as model (model)}
          <DropdownMenu.RadioItem class="item" value={model}>
            {@render option(model, model === choice.model)}
          </DropdownMenu.RadioItem>
        {/each}
      </DropdownMenu.RadioGroup>
      <DropdownMenu.Separator class="separator" />
      <DropdownMenu.Sub>
        <DropdownMenu.SubTrigger class="item">
          <span>Effort</span><small>{choice.effort}</small><Icon name="right" size={12} />
        </DropdownMenu.SubTrigger>
        <DropdownMenu.SubContent class="popover" style="width: 150px" collisionPadding={8}>
          <DropdownMenu.RadioGroup
            value={choice.effort}
            onValueChange={(effort) => onchange({ ...choice, effort })}
          >
            {#each EFFORTS as effort (effort)}
              <DropdownMenu.RadioItem class="item" value={effort}>
                {@render option(effort, effort === choice.effort)}
              </DropdownMenu.RadioItem>
            {/each}
          </DropdownMenu.RadioGroup>
        </DropdownMenu.SubContent>
      </DropdownMenu.Sub>
    </DropdownMenu.Content>
  </DropdownMenu.Portal>
</DropdownMenu.Root>

<style>
  .effort {
    color: var(--muted);
  }
</style>
