<script lang="ts">
  import type { Hunk } from '../../state/types'

  /** The lines of a diff. */
  let { hunks }: { hunks: Hunk[] } = $props()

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

<div class="lines">
  {#each hunks as hunk, index (index)}
    {#if index}<hr />{/if}
    {#each numbered(hunk) as { kind, sign, number, text }, at (at)}
      <div class={['line', kind]}>
        <span class="number">{number}</span><span class="sign">{sign}</span><code>
          {text || ' '}
        </code>
      </div>
    {/each}
  {/each}
</div>

<style>
  /* Lines between two parts are left out. */
  hr {
    margin: 6px 0;
    border: 0;
    border-top: 1px dashed var(--line);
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
</style>
