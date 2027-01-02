<script lang="ts">
  // A line from Kyro (design spec 4 Notice line, 7 Notices): its level's
  // icon and colour, a second line for the hint; quiet lines (Bypass on and
  // off, carrying on) small and without an icon; goal lines with the goal's
  // mark. The conversation draws `notice` items with it.
  import type { Item } from "../../../lib/contract";
  import Icon from "../Icon.svelte";
  import { noticeLook } from "../logic";

  let { item }: { item: Item<"notice"> } = $props();
  const f = $derived(item.fields);
  const look = $derived(noticeLook(f.level, f.tag, f.text));
  // The checklist's block: its first line, then each further line as drawn.
  const lines = $derived(look.lines ? f.text.split(/\r?\n/).filter((l) => l.trim()) : [f.text]);
</script>

{#if look.quiet}
  <div class="quiet" data-kdp="notice">{#if f.sub}<span class="kdp-role">{f.sub}</span>{/if}<span>· {f.text}</span></div>
{:else if look.tone === "goal"}
  <div class="quiet goal" data-kdp="notice"><Icon name="target" size={12} /><span>{f.text}</span></div>
{:else}
  <div class={["notice", look.tone]} data-kdp="notice" role={f.level === "error" ? "alert" : undefined}>
    {#if look.icon}<span class="icon"><Icon name={look.icon} size={16} /></span>{/if}
    <div class="text">
      <div>{#if f.sub}<span class="kdp-role">{f.sub}</span>{" "}{/if}{lines[0]}</div>
      {#each lines.slice(1) as l, i (i)}<div class="more">{l}</div>{/each}
      {#if f.hint}<div class="hint">{f.hint}</div>{/if}
    </div>
  </div>
{/if}

<style>
  .notice {
    display: flex;
    gap: 8px;
    align-items: flex-start;
    font: 400 13px/20px var(--font);
    color: var(--text-2);
    overflow-wrap: anywhere;
  }
  .icon {
    display: flex;
    padding-top: 2px;
  }
  .info .icon {
    color: var(--text-2);
  }
  .ok .icon {
    color: var(--ok);
  }
  .warn .icon {
    color: var(--warn);
  }
  .bad .icon {
    color: var(--bad);
  }
  .limit .icon {
    color: var(--light);
  }
  .text {
    min-width: 0;
  }
  .hint {
    font-size: 12px;
    color: var(--text-3);
  }
  .more {
    font-size: 12.5px;
    color: var(--text-3);
  }
  .quiet {
    display: flex;
    align-items: center;
    gap: 6px;
    font: 400 12.5px/18px var(--font);
    color: var(--text-3);
    overflow-wrap: anywhere;
  }
</style>
