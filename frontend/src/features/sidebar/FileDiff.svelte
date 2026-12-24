<script lang="ts">
  import { Collapsible } from 'bits-ui'
  import Counts from '../../components/ui/Counts.svelte'
  import Icon from '../../components/ui/Icon.svelte'
  import type { FileCount, Hunk } from '../../state/types'
  import { base, folder } from './windows'

  interface Props {
    file: FileCount & {
      hunks: Hunk[]
      /** Said below the lines, such as why there are none. */
      note?: string
    }
    open: boolean
    ontoggle: () => void
  }

  let { file, open, ontoggle }: Props = $props()

  const SIGNS: Record<string, { kind: string; sign: string }> = {
    '+': { kind: 'added', sign: '+' },
    '-': { kind: 'removed', sign: '−' }
  }

  /** Removed lines have the number they had before. */
  function numbered(hunk: Hunk) {
    let { before, after } = hunk
    return hunk.lines.map((line) => {
      const { kind = '', sign = '' } = SIGNS[line[0] ?? ''] ?? {}
      const number = kind === 'removed' ? before : after
      if (kind !== 'added') before++
      if (kind !== 'removed') after++
      return { kind, sign, number, text: line.slice(1) }
    })
  }
</script>

<div class="file" data-path={file.path}>
  <Collapsible.Root bind:open={() => open, ontoggle}>
    <Collapsible.Trigger>
      {#snippet child({ props })}
        <button {...props} title={file.path}>
          <Icon name="down" size={12} />
          <span class="name">{base(file.path)}</span>
          <span class="folder">{folder(file.path)}</span>
          <span class="counts"><Counts added={file.added} removed={file.removed} /></span>
        </button>
      {/snippet}
    </Collapsible.Trigger>
    <Collapsible.Content>
      <div class="lines">
        {#each file.hunks as hunk, index (index)}
          {#if index}<hr />{/if}
          {#each numbered(hunk) as { kind, sign, number, text }, at (at)}
            <div class={['line', kind]}>
              <span class="number">{number}</span><span class="sign">{sign}</span><code>
                {text || ' '}
              </code>
            </div>
          {/each}
        {/each}
        {#if file.note}<p>{file.note}</p>{/if}
      </div>
    </Collapsible.Content>
  </Collapsible.Root>
</div>

<style>
  /* Lines between two parts are left out. */
  hr {
    margin: 6px 0;
    border: 0;
    border-top: 1px dashed var(--line);
  }

  .file {
    border-bottom: 1px solid var(--line);
  }

  button {
    position: sticky;
    z-index: 1;
    top: 0;
    display: flex;
    align-items: center;
    gap: 8px;
    width: 100%;
    height: 34px;
    padding: 0 14px;
    background: var(--rail);
    text-align: left;
  }

  button:hover {
    background: var(--hover);
  }

  button:focus-visible {
    outline-offset: -2px;
  }

  button :global(svg) {
    color: var(--muted);
    transition: transform 0.12s;
  }

  button[aria-expanded='false'] :global(svg) {
    transform: rotate(-90deg);
  }

  .name {
    flex: none;
  }

  .folder {
    min-width: 0;
    overflow: hidden;
    color: var(--muted);
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .counts {
    flex: none;
    margin-left: auto;
    font-size: 12px;
    font-variant-numeric: tabular-nums;
  }

  .lines {
    padding: 6px 0 8px;
    font: 12px/20px var(--mono);
  }

  .line {
    display: flex;
  }

  .number,
  .sign {
    flex: none;
    color: var(--muted);
    user-select: none;
  }

  .number {
    width: 44px;
    padding-right: 10px;
    text-align: right;
  }

  .sign {
    width: 16px;
  }

  code {
    flex: 1;
    min-width: 0;
    padding-right: 14px;
    font: inherit;
    overflow-wrap: anywhere;
    white-space: pre-wrap;
  }

  .added {
    background: color-mix(in srgb, var(--add) 13%, transparent);
  }

  .removed {
    background: color-mix(in srgb, var(--del) 13%, transparent);
  }

  .added > :not(code) {
    color: var(--add);
  }

  .removed > :not(code) {
    color: var(--del);
  }

  p {
    margin: 6px 0 0;
    padding: 0 14px 0 60px;
    color: var(--muted);
    font: 12px/20px var(--sans);
  }
</style>
