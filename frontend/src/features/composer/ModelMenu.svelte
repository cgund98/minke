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
  /** The API leaves it to the model when the model does not know it. */
  const chosen = $derived(efforts.includes(choice.effort) ? choice.effort : '')
  const effort = $derived(named(chosen))
  const newest = $derived(models.filter(({ older }) => !older))
  const older = $derived(models.filter(({ older }) => older))

  /** The CLI's own words for an effort are in lower case. */
  function named(effort: string): string {
    if (effort === 'xhigh') return 'Extra high'
    return effort.charAt(0).toUpperCase() + effort.slice(1)
  }

  const choose = (id: string) => onchange({ ...choice, model: id })
</script>

{#snippet option(value: string, checked: boolean)}
  <span>{value}</span>
  {#if checked}<Icon name="check" size={14} />{/if}
{/snippet}

{#snippet choices(models: Model[])}
  {#each models as { id, name } (id)}
    <DropdownMenu.RadioItem class="item" value={id}>
      {@render option(name, id === choice.model)}
    </DropdownMenu.RadioItem>
  {/each}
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
      <DropdownMenu.RadioGroup value={choice.model} onValueChange={choose}>
        <DropdownMenu.GroupHeading class="group">Model</DropdownMenu.GroupHeading>
        {@render choices(newest)}
      </DropdownMenu.RadioGroup>
      {#if efforts.length}
        <DropdownMenu.Separator class="separator" />
        <DropdownMenu.Sub>
          <DropdownMenu.SubTrigger class="item">
            <span>Effort</span><small>{effort || 'Default'}</small><Icon name="right" size={12} />
          </DropdownMenu.SubTrigger>
          <DropdownMenu.SubContent class="popover" style="width: 150px" collisionPadding={8}>
            <DropdownMenu.RadioGroup
              value={choice.effort}
              onValueChange={(effort) => onchange({ ...choice, effort })}
            >
              <!-- Leaves it to the model. -->
              {#each ['', ...efforts] as effort (effort)}
                <DropdownMenu.RadioItem class="item" value={effort}>
                  {@render option(named(effort) || 'Default', effort === choice.effort)}
                </DropdownMenu.RadioItem>
              {/each}
            </DropdownMenu.RadioGroup>
          </DropdownMenu.SubContent>
        </DropdownMenu.Sub>
      {/if}
      {#if older.length}
        <DropdownMenu.Separator class="separator" />
        <DropdownMenu.Sub>
          <DropdownMenu.SubTrigger class="item">
            <span>More models</span>
            {#if model?.older}<small>{model.name}</small>{/if}
            <Icon name="right" size={12} />
          </DropdownMenu.SubTrigger>
          <DropdownMenu.SubContent class="popover" style="width: 150px" collisionPadding={8}>
            <DropdownMenu.RadioGroup value={choice.model} onValueChange={choose}>
              {@render choices(older)}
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
