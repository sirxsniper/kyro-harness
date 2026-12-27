<script lang="ts">
  // What the engine's setup said (kyro plugin, kyro mcp): its lines by
  // level, or why it was refused. What it printed (a plugin's manifest, a
  // server's settings as written) folds into one code block under "Show
  // what it wrote"; the command line's own hints (/reload, /plugins, the
  // next start) are left out once the window has loaded the change.
  import type { SetupLine } from "../../../lib/contract";
  import Icon from "./Icon.svelte";

  let { lines = [], error, loaded = false }: { lines?: SetupLine[]; error?: string; loaded?: boolean } = $props();

  /** A hint only the terminal needs, or one the window has done. */
  const cliHint = (t: string) => /\/(reload|plugins|mcp)\b|kyro (mcp|plugin) /i.test(t) || (loaded && /next start|when it next starts/i.test(t));
  /** A line without its hint sentences ("Updated kd-tools 1.0.0 → 1.1.0.
   * /reload or the next start loads it." keeps its first sentence). */
  function withoutHints(t: string): string {
    const kept = t.split(/(?<=[.;:!?])\s+/).filter((p) => !cliHint(p));
    return kept.join(" ").trim().replace(/[;:,]$/, ".");
  }
  const said = $derived(
    lines
      .filter((l) => l.level !== "text")
      .map((l) => (l.level === "error" || l.level === "warn" ? l : { ...l, text: withoutHints(l.text) }))
      .filter((l) => l.text),
  );
  const printed = $derived(
    lines
      .filter((l) => l.level === "text")
      .map((l) => l.text)
      .join("\n"),
  );
  let open = $state(false);
</script>

{#if error || said.length || printed}
<div class="lines kd-unfold" role="status">
  {#if error}
    <p class="ln error"><Icon name="warn" size={14} /><span>{error}</span></p>
  {/if}
  {#each said as l, i (i)}
    <p class={["ln", l.level]}>
      {#if l.level === "ok"}<Icon name="check" size={14} />{:else if l.level === "warn" || l.level === "error"}<Icon name="warn" size={14} />{:else if l.level !== "title"}<Icon
          name="info"
          size={14} />{/if}
      <span>{l.text}</span>
    </p>
  {/each}
  {#if printed}
    <button type="button" class="more" aria-expanded={open} onclick={() => (open = !open)}>
      <Icon name="chevron-down" size={14} />{open ? "Hide what it wrote" : "Show what it wrote"}
    </button>
    {#if open}<pre class="blk kd-unfold">{printed}</pre>{/if}
  {/if}
</div>
{/if}

<style>
  .lines {
    display: flex;
    flex-direction: column;
    gap: 4px;
    padding: 4px 16px 12px;
  }
  .ln {
    margin: 0;
    display: flex;
    gap: 8px;
    align-items: flex-start;
    font: 400 12.5px/18px var(--k-font);
    color: var(--k-text2);
    white-space: pre-wrap;
    overflow-wrap: anywhere;
  }
  .ln :global(svg) {
    margin-top: 2px;
    flex: none;
  }
  .ln.ok :global(svg) {
    color: var(--k-ok);
  }
  .ln.warn {
    color: var(--k-warn-text);
  }
  .ln.error {
    color: var(--k-bad);
  }
  .ln.dim {
    color: var(--k-text3);
  }
  .ln.title {
    font-weight: 600;
    color: var(--k-text);
  }
  /* the chevron in the lines' icon column, its words on their text */
  .more {
    align-self: flex-start;
    display: inline-flex;
    align-items: center;
    gap: 8px;
    padding: 0;
    border: 0;
    background: none;
    font: 500 12.5px/18px var(--k-font);
    color: var(--k-text2);
  }
  .more:hover {
    color: var(--k-text);
  }
  .more[aria-expanded="false"] :global(svg) {
    transform: rotate(-90deg);
  }
  .blk {
    margin: 2px 0 0 22px;
    padding: 8px 12px;
    border-radius: 8px;
    background: var(--k-code-bg);
    border: 1px solid var(--k-line-soft);
    font: 400 12px/18px var(--k-mono);
    font-variant-ligatures: none;
    color: var(--k-text2);
    white-space: pre-wrap;
    overflow-wrap: anywhere;
    max-height: 240px;
    overflow: auto;
  }
</style>
