<script lang="ts">
  import { Collapsible, Select } from 'bits-ui'
  import { tick } from 'svelte'
  import Icon from '../../components/ui/Icon.svelte'
  import IconButton from '../../components/ui/IconButton.svelte'
  import { FILTERS, type Activity, type Filter } from '../../state/activity.svelte'
  import { summaryOf } from '../../state/calls'
  import type { FilePlace } from '../../state/file-links'
  import type { SidebarSize } from '../../state/sidebar.svelte'
  import { many } from '../../state/status'
  import Blank from './Blank.svelte'
  import CallRow from './CallRow.svelte'
  import CallView from './CallView.svelte'
  import WindowBar from './WindowBar.svelte'

  interface Props {
    activity: Activity
    size: SidebarSize
    /** The folder of the worktree. */
    folder?: string
    onfile: (place: FilePlace) => void
  }

  let { activity, size, folder = '', onfile }: Props = $props()

  // A window behind another one is not on the page, so this ends when it is covered.
  $effect(() => activity.follow())
  $effect(() => activity.findAgain())

  // Without the chat, this is the only list there is.
  const listed = $derived(activity.listed || size.fills)
  const count = $derived(activity.calls.length)
  /** There may be more where this came from. */
  const total = $derived(`${count}${activity.hasOlder ? '+' : ''}`)

  let list = $state<HTMLElement>()
  let body = $state<HTMLElement>()
  let previous = $state<HTMLButtonElement>()
  let next = $state<HTMLButtonElement>()

  const isFirst = $derived(activity.index < 1 && !activity.hasOlder)
  const isLast = $derived(activity.index < 0 || activity.index === count - 1)

  /** Keeps the current call in sight in the list. */
  const currentKey = $derived(activity.current?.key)
  $effect(() => {
    void currentKey
    row()?.scrollIntoView?.({ block: 'nearest' })
  })
  const row = () => list?.querySelector<HTMLElement>('[aria-current="true"]')

  // A call was pressed in the chat.
  $effect(() => {
    if (!activity.wantsFocus || !body) return
    activity.wantsFocus = false
    ;((listed && row()) || body).focus({ preventScroll: true })
  })

  async function step(by: -1 | 1) {
    await activity.step(by)
    await tick()
    // A button that is off loses the focus, and the arrow keys with it.
    if (isLast && by > 0 && isLeft()) previous?.focus()
    if (isFirst && by < 0 && isLeft()) next?.focus()
  }
  const isLeft = () =>
    !document.activeElement ||
    document.activeElement === document.body ||
    document.activeElement.matches(':disabled')

  function onkeydown(event: KeyboardEvent) {
    const { key, target, defaultPrevented } = event
    // Enter and the arrow keys belong to a word that is still being composed.
    if (event.isComposing) return
    if (defaultPrevented || event.altKey || event.metaKey || event.ctrlKey) return
    const inField = target instanceof HTMLInputElement
    const inList = target instanceof Node && !!list?.contains(target)
    let by: -1 | 1
    if (inField && key === 'Enter') by = event.shiftKey ? -1 : 1
    else if (event.shiftKey) return
    else if (!inField && (key === 'ArrowLeft' || key === 'ArrowRight'))
      by = key === 'ArrowLeft' ? -1 : 1
    else if ((inField || inList) && (key === 'ArrowUp' || key === 'ArrowDown'))
      by = key === 'ArrowUp' ? -1 : 1
    else return
    event.preventDefault()
    void step(by).then(() => {
      if (inList) row()?.focus({ preventScroll: true })
    })
  }

  function goTo(group: string) {
    size.filled = false
    activity.goTo(group, size.cramped)
  }
</script>

{#snippet older()}
  {#if activity.hasOlder}
    <button type="button" class="older" onclick={() => activity.loadOlder()}>
      Show earlier calls
    </button>
  {/if}
{/snippet}

{#if !activity.all.length}
  <Blank>Claude has not used any tools {activity.hasOlder ? 'lately' : 'yet'}.</Blank>
  {@render older()}
{:else}
  <!-- The arrow keys work from anywhere in the window. What they do has buttons. -->
  <!-- svelte-ignore a11y_no_static_element_interactions -->
  <div class="window" {onkeydown}>
    <Collapsible.Root bind:open={() => listed, (open) => (activity.listed = open)}>
      {#snippet child({ props })}
        <div {...props} class="parts">
          <WindowBar>
            {#if !size.fills}
              <Collapsible.Trigger
                class="trigger calls-trigger"
                title={listed ? 'Hide the list' : 'List every call'}
              >
                {count ? `${activity.index + 1} of ${total}` : 'No calls'}
                <Icon name="down" size={12} />
              </Collapsible.Trigger>
            {/if}
            <input
              placeholder="Find in calls and output"
              aria-label="Find in calls and output"
              autocomplete="off"
              spellcheck="false"
              bind:value={activity.words}
            />
            {#snippet end()}
              {#if size.fills}{many(count, 'call')}{/if}
              <!-- A filter in use never hides. -->
              {#if listed || activity.filter !== 'All calls'}
                <Select.Root
                  type="single"
                  allowDeselect={false}
                  bind:value={
                    () => activity.filter as string,
                    (filter) => (activity.filter = filter as Filter)
                  }
                >
                  <Select.Trigger class="trigger" aria-label="Show: {activity.filter}">
                    {activity.filter}
                    <Icon name="down" size={12} />
                  </Select.Trigger>
                  <Select.Portal>
                    <Select.Content
                      class="popover"
                      style="width: 200px"
                      align="end"
                      sideOffset={4}
                      collisionPadding={8}
                    >
                      {#each Object.entries(FILTERS) as [name, holds] (name)}
                        <Select.Item class="item" value={name} label={name}>
                          <span>{name}</span>
                          <small>{activity.all.filter(holds).length}</small>
                          {#if name === activity.filter}<Icon name="check" size={14} />{/if}
                        </Select.Item>
                      {/each}
                    </Select.Content>
                  </Select.Portal>
                </Select.Root>
              {/if}
              <span class="steps">
                <IconButton
                  icon="left"
                  label="Previous call"
                  disabled={isFirst}
                  onclick={() => step(-1)}
                  bind:element={previous}
                />
                <IconButton
                  icon="right"
                  label="Next call"
                  disabled={isLast}
                  onclick={() => step(1)}
                  bind:element={next}
                />
              </span>
            {/snippet}
          </WindowBar>
          {#if activity.searchFailed}
            <p role="status">
              Long outputs could not be searched.
              <button type="button" onclick={() => (activity.words = activity.words)}>
                Try again
              </button>
            </p>
          {/if}
          <div class="both">
            <Collapsible.Content>
              {#snippet child({ props })}
                {#if listed}
                  <div {...props} class="list" role="region" aria-label="Calls" bind:this={list}>
                    {@render older()}
                    {#each activity.found as { key, calls } (key)}
                      {const group = $derived(
                        activity.groups.find((each) => each.key === key)?.calls ?? calls
                      )}
                      <section>
                        <h3>
                          <button type="button" title="Show in chat" onclick={() => goTo(key)}>
                            {summaryOf(group.filter(({ inside }) => !inside))}
                          </button>
                        </h3>
                        <ul>
                          {#each calls as call (call.key)}
                            <li class={{ inner: call.inside }}>
                              <CallRow
                                {call}
                                among={group}
                                current={call.key === currentKey}
                                inner={activity.innerOf(call).length}
                                tabindex={call.key === currentKey ? 0 : -1}
                                onclick={() => activity.choose(call.key)}
                              />
                            </li>
                          {/each}
                        </ul>
                      </section>
                    {/each}
                  </div>
                {/if}
              {/snippet}
            </Collapsible.Content>
            <div class={['one', { below: listed }]}>
              {#if activity.current}
                <CallView
                  {activity}
                  call={activity.current}
                  {listed}
                  {folder}
                  {onfile}
                  bind:element={body}
                />
              {:else}
                <Blank>
                  {activity.words.trim() ? 'Nothing matches.' : 'None in this session.'}
                </Blank>
                {#if !listed}{@render older()}{/if}
              {/if}
            </div>
          </div>
        </div>
      {/snippet}
    </Collapsible.Root>
  </div>
{/if}

<style>
  .window,
  .parts,
  .both,
  .one {
    display: flex;
    flex: 1;
    flex-direction: column;
    min-width: 0;
    min-height: 0;
  }

  .window :global(.calls-trigger) {
    flex: none;
    justify-content: space-between;
    min-width: 82px;
    margin-left: -7px;
    color: var(--text);
    font-variant-numeric: tabular-nums;
  }

  .window :global(.calls-trigger svg) {
    transition: transform 0.12s;
  }

  .window :global(.calls-trigger[data-state='open']:not(:hover)) {
    background: none;
  }

  .window :global(.calls-trigger[data-state='open'] svg) {
    transform: rotate(180deg);
  }

  /* The caret shows the focus. */
  input {
    flex: 1;
    min-width: 0;
    height: 28px;
    padding: 0;
    border: 0;
    outline: none;
    background: none;
    color: var(--text);
    font: inherit;
  }

  input::placeholder {
    color: var(--muted);
    opacity: 1;
  }

  p {
    flex: none;
    margin: 0;
    padding: 8px 12px;
    border-bottom: 1px solid var(--line);
    color: var(--muted);
  }

  p button {
    color: var(--text);
    text-decoration: underline;
    text-underline-offset: 3px;
  }

  .steps {
    display: flex;
    gap: 2px;
    margin-right: -8px;
  }

  .steps :global(button:disabled) {
    background: none;
    cursor: default;
    opacity: 0.35;
  }

  .list {
    flex: 0 1 46%;
    min-height: 0;
    padding: 0 8px 12px;
    overflow: hidden auto;
    scrollbar-color: var(--send) transparent;
    scrollbar-width: thin;
  }

  .one {
    flex: 1 1 54%;
    background: var(--input);
  }

  .below {
    border-top: 1px solid var(--line);
  }

  h3 {
    position: sticky;
    z-index: 1;
    top: 0;
    margin: 0;
    padding: 12px 8px 4px;
    background: var(--bg);
    color: var(--muted);
    font-size: 12px;
    font-weight: 500;
    line-height: 18px;
  }

  h3 button {
    font-weight: 500;
    text-align: left;
  }

  h3 button:hover {
    color: var(--text);
    text-decoration: underline;
    text-underline-offset: 3px;
  }

  ul {
    margin: 0;
    padding: 0;
    list-style: none;
  }

  .inner {
    padding-left: 24px;
  }

  .older {
    display: block;
    height: 26px;
    margin: 8px auto 0;
    padding: 0 10px;
    border-radius: 6px;
    color: var(--muted);
    font-size: 12px;
  }

  .older:hover {
    background: var(--hover);
    color: var(--text);
  }

  @container window (min-width: 760px) {
    .both {
      flex-direction: row;
    }

    .list {
      flex: 0 0 400px;
    }

    .below {
      border-top: 0;
      border-left: 1px solid var(--line);
    }
  }
</style>
