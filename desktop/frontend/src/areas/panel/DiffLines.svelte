<script lang="ts">
  // Diff lines (design spec 4, Diff lines): number, sign, text; removed and
  // added bands with the changed words marked. Code never wraps (the box
  // scrolls); prose files (.md, .txt) wrap.
  import type { DiffLine } from "./lib/diff";

  let { lines, prose = false, isNew = false }: { lines: DiffLine[]; prose?: boolean; isNew?: boolean } = $props();
</script>

{#each lines as l, i (i)}
  <div class={["dl", l.sign === "+" && !isNew && "add", l.sign === "-" && "rem", isNew && "new"]}>
    <span class="n">{l.n || ""}</span>
    <span class="s" aria-hidden="true">{l.sign === "-" ? "−" : l.sign === "+" ? "+" : ""}</span>
    <span class={["t", prose && "prose"]}>
      {#if l.sign === "+"}<span class="kdp-sr">added: </span>{:else if l.sign === "-"}<span class="kdp-sr">removed: </span>{/if}
      {#if l.segs}
        {#each l.segs as s, j (j)}{#if s.hl}<mark>{s.text}</mark>{:else}{s.text}{/if}{/each}
      {:else}{l.text}{/if}
    </span>
  </div>
{/each}

<style>
  .dl {
    display: grid;
    grid-template-columns: 48px 18px minmax(0, 1fr);
    min-width: max-content;
    font: 400 12.5px/20px var(--p-mono);
    color: var(--p-text);
  }
  .n {
    text-align: right;
    padding-right: 8px;
    color: var(--p-text-3);
    user-select: none;
    font-variant-numeric: tabular-nums;
  }
  .s {
    user-select: none;
    color: var(--p-text-3);
  }
  .t {
    white-space: pre;
    padding-right: 16px;
  }
  .t.prose {
    white-space: pre-wrap;
    overflow-wrap: anywhere;
  }
  .dl:not(.add):not(.rem) .t {
    color: var(--p-light);
  }
  .add {
    background: var(--p-diff-add);
  }
  .add .n,
  .add .s {
    color: var(--p-ok);
  }
  .rem {
    background: var(--p-diff-remove);
  }
  .rem .n,
  .rem .s {
    color: var(--p-bad);
  }
  .new .s {
    box-shadow: inset 2px 0 0 var(--p-ok);
  }
  mark {
    color: inherit;
    border-radius: 2px;
  }
  .add mark {
    background: var(--p-diff-add-word);
  }
  .rem mark {
    background: var(--p-diff-remove-word);
  }
</style>
