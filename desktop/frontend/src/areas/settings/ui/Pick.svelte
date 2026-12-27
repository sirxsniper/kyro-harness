<script lang="ts">
  // A select-looking button (spec 4, Select) for one of Kyro's own rows: it
  // opens the engine's picker for that row (its choices are the engine's).
  import Icon from "./Icon.svelte";
  import { settings } from "../ctx.svelte";
  import type { Step } from "../engine.svelte";

  let {
    key,
    label,
    value,
    steps = [],
    affects,
    loaded,
  }: { key: string; label: string; value: string; steps?: Step[]; affects?: string[]; loaded?: boolean } = $props();

  const { engine } = settings();
  const busy = $derived(engine.busy === key);
</script>

<button
  type="button"
  class="sel"
  aria-haspopup="dialog"
  aria-label="{label}: {value}"
  aria-busy={busy ? "true" : undefined}
  disabled={!engine.usable || (engine.busy !== "" && !busy)}
  onclick={() => engine.change(key, steps, { affects })}>
  <span class="v" title={value && value.length > 32 ? value : undefined}>
    {#if loaded}<span class="dot ok" aria-hidden="true"></span>{/if}
    <span class="t">{value || "…"}</span>
  </span>
  <Icon name={busy ? "spinner" : "chevron-down"} spin={busy} />
</button>

<style>
  .sel {
    height: 32px;
    min-width: 180px;
    max-width: 360px;
    padding: 0 10px 0 12px;
    border-radius: 8px;
    border: 1px solid var(--k-line-strong);
    background: var(--k-bg);
    color: var(--k-text);
    font: 400 13px/1 var(--k-font);
    display: inline-flex;
    align-items: center;
    justify-content: space-between;
    gap: 10px;
  }
  .sel:hover:not(:disabled) {
    border-color: var(--k-text3);
  }
  .sel:disabled {
    opacity: 0.55;
    cursor: default;
  }
  .sel :global(svg) {
    color: var(--k-text3);
  }
  .v {
    display: inline-flex;
    align-items: center;
    gap: 8px;
    min-width: 0;
  }
  .t {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
</style>
