<script lang="ts">
  import { DropdownMenu } from 'bits-ui'
  import Icon from '../../components/ui/Icon.svelte'
  import type { Model, ModelChoice } from '../../state/types'

  interface Props {
    models: Model[]
    choice: ModelChoice
    onchange: (choice: ModelChoice) => void
  }

  let { models, choice, onchange }: Props = $props()

  const model = $derived(models.find(({ id }) => id === choice.model))
  const name = $derived(model?.name ?? (choice.model || 'Default model'))
  const efforts = $derived((model ?? models[0])?.efforts ?? [])
  const effort = $derived(named(choice.effort))

  /** The CLI's own words for an effort are in lower case. */
  function named(effort: string): string {
    return effort.charAt(0).toUpperCase() + effort.slice(1)
  }
</script>

{#snippet option(value: string, checked: boolean)}
  <span>{value}</span>
  {#if checked}<Icon name="check" size={14} />{/if}
{/snippet}

<DropdownMenu.Root>
  <DropdownMenu.Trigger
    class="trigger"
    style="height: 28px"
    aria-label="Model: {name}{effort && `, effort: ${effort}`}"
  >
    {name}
    {#if effort}<span class="effort">{effort}</span>{/if}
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
        {#each models as { id, name } (id)}
          <DropdownMenu.RadioItem class="item" value={id}>
            {@render option(name, id === choice.model)}
          </DropdownMenu.RadioItem>
        {/each}
      </DropdownMenu.RadioGroup>
      {#if efforts.length}
        <DropdownMenu.Separator class="separator" />
        <DropdownMenu.Sub>
          <DropdownMenu.SubTrigger class="item">
            <span>Effort</span><small>{effort}</small><Icon name="right" size={12} />
          </DropdownMenu.SubTrigger>
          <DropdownMenu.SubContent class="popover" style="width: 150px" collisionPadding={8}>
            <DropdownMenu.RadioGroup
              value={choice.effort}
              onValueChange={(effort) => onchange({ ...choice, effort })}
            >
              {#each efforts as effort (effort)}
                <DropdownMenu.RadioItem class="item" value={effort}>
                  {@render option(named(effort), effort === choice.effort)}
                </DropdownMenu.RadioItem>
              {/each}
            </DropdownMenu.RadioGroup>
          </DropdownMenu.SubContent>
        </DropdownMenu.Sub>
      {/if}
    </DropdownMenu.Content>
  </DropdownMenu.Portal>
</DropdownMenu.Root>

<style>
  .effort {
    color: var(--muted);
  }
</style>
