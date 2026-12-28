<script lang="ts">
  import { Command, Popover } from 'bits-ui'
  import Icon from '../../components/ui/Icon.svelte'
  import { findSkills, GROUPS, type Skill } from '../../state/skills'

  interface Props {
    skills: Skill[]
    /** The name of the skill that is chosen now. */
    chosen?: string
    open: boolean
    /** The words in the search field. */
    search: string
    onpick: (skill: Skill) => void
    /** The person ended it without a choice. */
    onclose: (how: 'escape' | 'backspace' | 'away') => void
    /** The list has gone, and the focus is free. */
    onfocus: () => void
  }

  let {
    skills,
    chosen,
    open = $bindable(),
    search = $bindable(),
    onpick,
    onclose,
    onfocus
  }: Props = $props()

  const found = $derived(findSkills(skills, search))
  const grouped = $derived(!search.trim())
  /** The row that Enter takes. */
  let marked = $state('')
  $effect(() => {
    // The first row that can be taken, whenever the list changes.
    const first = found.find(({ available }) => available)
    marked = first?.name ?? ''
  })
  let how: 'escape' | 'backspace' | 'away' = 'away'

  function show(next: boolean) {
    if (next) {
      how = 'away'
      open = true
      return
    }
    open = false
    onclose(how)
  }

  function pick(skill: Skill) {
    if (!skill.available) return
    how = 'away'
    open = false
    onpick(skill)
  }
</script>

{#snippet row(skill: Skill)}
  <Command.Item
    class="item skill"
    value={skill.name}
    disabled={!skill.available}
    onSelect={() => pick(skill)}
  >
    <span class="name">{skill.name}</span>
    <small class="about">
      {skill.available ? (skill.description ?? '') : 'Rebuild the sandbox to use it'}
    </small>
    {#if skill.name === chosen}<Icon name="check" size={14} />{/if}
  </Command.Item>
{/snippet}

<Popover.Root bind:open={() => open, show}>
  <Popover.Trigger class="trigger" aria-label="Skills" title="Skills ( / )">
    <Icon name="skill" size={14} />Skills
  </Popover.Trigger>
  <Popover.Portal>
    <Popover.Content
      class="popover skills"
      style="width: 560px; padding: 0; overflow: hidden"
      side="top"
      align="start"
      sideOffset={4}
      collisionPadding={8}
      aria-label="Skills"
      onEscapeKeydown={() => (how = 'escape')}
      onCloseAutoFocus={(event) => {
        // The message box gets the focus, not the button.
        event.preventDefault()
        onfocus()
      }}
    >
      <Command.Root shouldFilter={false} loop bind:value={marked} label="Search skills">
        <div class="field">
          <Command.Input
            class="search-field"
            placeholder="Search skills"
            aria-label="Search skills"
            bind:value={search}
            onkeydown={(event) => {
              if (event.key === 'Backspace' && !search) {
                how = 'backspace'
                show(false)
              }
            }}
          />
        </div>
        <Command.List>
          <Command.Viewport style="max-height: 306px; overflow-y: auto; padding: 5px">
            {#if !found.length}
              <p class="none">{search.trim() ? 'No matches' : 'No skills yet'}</p>
            {/if}
            {#if grouped}
              {#each GROUPS as { id, label } (id)}
                {const inside = $derived(found.filter(({ group }) => group === id))}
                {#if inside.length}
                  <Command.Group>
                    <Command.GroupHeading class="group">{label}</Command.GroupHeading>
                    <Command.GroupItems>
                      {#each inside as skill (skill.name)}{@render row(skill)}{/each}
                    </Command.GroupItems>
                  </Command.Group>
                {/if}
              {/each}
            {:else}
              <Command.Group>
                <Command.GroupItems>
                  {#each found as skill (skill.name)}{@render row(skill)}{/each}
                </Command.GroupItems>
              </Command.Group>
            {/if}
          </Command.Viewport>
        </Command.List>
      </Command.Root>
    </Popover.Content>
  </Popover.Portal>
</Popover.Root>

<style>
  .field {
    border-bottom: 1px solid var(--line);
  }

  .none {
    margin: 0;
    padding: 6px 9px 8px;
    color: var(--muted);
  }
</style>
