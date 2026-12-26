<script lang="ts">
  // What the engine's setup said (kyro plugin, kyro mcp): its lines by
  // level, the blocks it printed in monospace, or why it was refused.
  import type { SetupLine } from "../../../lib/contract";
  import Icon from "./Icon.svelte";

  let { lines = [], error }: { lines?: SetupLine[]; error?: string } = $props();
</script>

<div class="lines kd-unfold" role="status">
  {#if error}
    <p class="ln error"><Icon name="warn" size={14} /><span>{error}</span></p>
  {/if}
  {#each lines as l, i (i)}
    {#if l.level === "text"}
      <pre class="blk">{l.text}</pre>
    {:else}
      <p class={["ln", l.level]}>
        {#if l.level === "ok"}<Icon name="check" size={14} />{:else if l.level === "warn" || l.level === "error"}<Icon name="warn" size={14} />{:else if l.level !== "title"}<Icon
            name="info"
            size={14} />{/if}
        <span>{l.text}</span>
      </p>
    {/if}
  {/each}
</div>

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
  .blk {
    margin: 0;
    padding: 2px 0 2px 22px;
    font: 400 12px/18px var(--k-mono);
    color: var(--k-text2);
    white-space: pre-wrap;
    overflow-wrap: anywhere;
  }
</style>
