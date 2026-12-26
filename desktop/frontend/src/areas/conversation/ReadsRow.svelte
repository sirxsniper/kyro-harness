<script lang="ts">
  // Consecutive reads folded into one row (design spec 4): "Read 4 files"
  // with their names, opening to the rows themselves.
  import { Icon, duration } from "../../lib/ui";
  import type { Item, ToolCallFields } from "../../lib/contract";
  import ToolRow from "./ToolRow.svelte";

  let { items, session }: { items: Item[]; session: string } = $props();
  let open = $state(false);
  const fs = $derived(items.map((i) => i.fields as ToolCallFields));
  const names = $derived(fs.map((f) => (f.summary ?? "").split(/[\\/]/).pop()).filter(Boolean).join(", "));
  const took = $derived(fs.reduce((a, f) => a + (f.duration_ms ?? 0), 0));
  const label = $derived(fs.every((f) => (f.label ?? "") === (fs[0].label ?? "")) ? fs[0].label || "Read" : "Read");
</script>

<div class="reads">
  <button type="button" class="head" aria-expanded={open} onclick={() => (open = !open)}>
    <span class="flag"></span>
    <Icon name="read" size={16} style="color: var(--accent); flex: none" />
    <span class="label">{label}</span>
    <span class="n">{items.length} {label === "Read" ? "files" : "calls"}</span>
    <span class="names">{names}</span>
    <span class="time tnum">{duration(took)}</span>
    <Icon name={open ? "chevron-down" : "chevron-right"} size={14} style="color: var(--text-3); flex: none" />
  </button>
  {#if open}
    <div class="list kd-unfold">
      {#each items as it (it.id)}<ToolRow item={it} {session} />{/each}
    </div>
  {/if}
</div>

<style>
  .reads {
    display: flex;
    flex-direction: column;
    gap: 6px;
  }
  .head {
    display: flex;
    align-items: center;
    gap: 8px;
    min-height: 28px;
    padding: 0 8px;
    margin: 0 -8px;
    width: calc(100% + 16px);
    border: 0;
    border-radius: 8px;
    background: transparent;
    text-align: left;
    font: 400 13px/18px var(--font);
    color: var(--text-2);
    min-width: 0;
  }
  .head:hover {
    background: var(--surface-1);
  }
  .flag {
    width: 14px;
    flex: none;
  }
  .label {
    font-weight: 600;
    color: var(--text);
    min-width: 56px;
  }
  .n {
    color: var(--text);
    flex: none;
  }
  .names {
    font: 400 12.5px var(--mono);
    color: var(--text-3);
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .time {
    margin-left: auto;
    color: var(--text-3);
    font-size: 12px;
    flex: none;
    padding-left: 8px;
  }
  .list {
    padding-left: 22px;
    display: flex;
    flex-direction: column;
    gap: 4px;
  }
</style>
