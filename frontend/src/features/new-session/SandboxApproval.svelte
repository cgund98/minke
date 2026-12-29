<script lang="ts">
  import Button from '../../components/ui/Button.svelte'
  import { placeName } from '../../state/runtimes'
  import type { SandboxConfig } from '../../state/workspace.svelte'

  interface Props {
    /** One that is not approved, or that cannot be used. */
    config: SandboxConfig
    /** Where the session works, or will. */
    runtime?: string
    onapprove: () => void
    onreload: () => void
  }

  let { config, runtime, onapprove, onreload }: Props = $props()

  const id = $props.id()
  const settings = $derived(config.settings)
  const inVM = $derived(runtime === 'microvm')
  const onHost = $derived(runtime === 'host')
  /** What runs, and what it gets to see. On this computer, only what the file names. */
  const facts = $derived(
    [
      {
        label: 'Image',
        lines: [
          (onHost || (inVM && settings.imageArchive) ? settings.image : config.effective?.image) ??
            ''
        ]
      },
      { label: 'Image file for VMs', lines: [settings.imageArchive ?? ''] },
      { label: 'Setup', lines: settings.setup ?? [] },
      { label: 'Copied files', lines: settings.copy ?? [] },
      { label: 'Kept folders', lines: settings.caches ?? [] },
      // The agent can read the whole folder around each one.
      { label: 'Skills', lines: onHost ? [] : (settings.skills ?? []) },
      // Claude follows the text of each file as instructions.
      { label: 'Agents', lines: onHost ? [] : (settings.agents ?? []) },
      {
        label: 'Variables',
        lines: Object.entries(settings.env ?? {}).map(([name, value]) => `${name}=${value}`)
      }
    ].filter(({ lines }) => lines.some(Boolean))
  )
</script>

<section aria-labelledby={id}>
  {#if config.problem}
    <h2 {id}>The sandbox settings cannot be used</h2>
    <p class="bad">{config.problem}</p>
    <Button size="compact" kind="second" onclick={onreload}>Check again</Button>
  {:else}
    <h2 {id}>{onHost ? 'Work without a sandbox?' : "Run this project's sandbox?"}</h2>
    <p>
      {#if onHost}
        <code>.minke/sandbox.toml</code> is new or has changed. With it, new sessions work on this computer.
        Claude can then reach all of your files, and whatever your programs can use.
      {:else}
        <code>.minke/sandbox.toml</code> is new or has changed. What it names runs in
        {placeName(runtime)}, with the network and your Claude token in reach.
      {/if}
    </p>
    <dl>
      {#each facts as { label, lines } (label)}
        <dt>{label}</dt>
        <dd>
          {#each lines as line, index (index)}<code>{line}</code>{/each}
        </dd>
      {/each}
    </dl>
    <Button size="compact" kind="second" onclick={onapprove}>Approve</Button>
  {/if}
</section>

<style>
  section {
    margin-top: 14px;
    padding: 12px 14px;
    border: 1px solid var(--line);
    border-radius: 9px;
  }

  h2 {
    margin: 0;
    font-size: 13px;
    font-weight: 550;
  }

  p {
    margin: 4px 0 10px;
    color: var(--muted);
    font-size: 12.5px;
    line-height: 18px;
  }

  .bad {
    color: var(--error);
    overflow-wrap: anywhere;
  }

  dl {
    display: grid;
    grid-template-columns: max-content minmax(0, 1fr);
    gap: 6px 16px;
    max-height: 200px;
    margin: 0 0 12px;
    overflow-y: auto;
    font-size: 12.5px;
    line-height: 18px;
  }

  dt {
    color: var(--muted);
  }

  dd {
    margin: 0;
  }

  dd code {
    display: block;
    overflow-wrap: anywhere;
    white-space: pre-wrap;
  }

  code {
    font: 12px/18px var(--mono);
  }
</style>
