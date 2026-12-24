<script lang="ts">
  import type { Snippet } from 'svelte'
  import Icon from '../../components/ui/Icon.svelte'

  /** Which sandbox the session has, and how it is. It opens the Environment window. */
  let { onclick, children }: { onclick: () => void; children: Snippet } = $props()
</script>

<button type="button" title="Show environment" {onclick}>
  <Icon name="sandbox" size={14} />{@render children()}
</button>

<style>
  button {
    display: flex;
    flex: none;
    align-items: center;
    gap: 6px;
    margin-left: auto;
    color: var(--muted);
    font-size: 12.5px;
  }

  button:hover {
    color: var(--text);
  }
</style>
