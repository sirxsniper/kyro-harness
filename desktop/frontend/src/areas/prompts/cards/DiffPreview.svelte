<script lang="ts">
  // A change as the permission card previews it (design spec 4, Diff lines;
  // 8g): numbered rows on their bands, changed words lit, the row that makes
  // it ask marked ▸, cut to about 12 rows with "… N lines" in the gaps, or
  // every row in a scroll box ("Show all lines", Ctrl O).
  import { cutRows, litPieces, plural, type DiffRow } from "../logic";

  let {
    rows,
    mark = -1,
    all = false,
    newFile = false,
    label,
  }: { rows: DiffRow[]; mark?: number; all?: boolean; newFile?: boolean; label: string } = $props();

  const marked = $derived(rows.map((r, i) => (i === mark ? { ...r, marked: true } : r)));
  const shown = $derived(all ? marked : cutRows(marked, mark));
</script>

<div class={["diff", { all, "new-file": newFile }]} role="figure" aria-label={label}>
  {#each shown as r, i (i)}
    {#if r.kind === "gap"}
      <div class="row gap"><span></span><span></span><span></span><span class="gap-text">… {r.hidden ? plural(r.hidden, "line", "lines") : "more lines"}</span></div>
    {:else}
      <div class={["row", r.kind]}>
        <span class="mark" aria-label={r.marked ? "the row that makes it ask" : undefined}>{r.marked ? "▸" : ""}</span>
        <span class="n">{r.n ?? ""}</span>
        <span class="sign">{r.kind === "add" ? "+" : r.kind === "remove" ? "−" : ""}</span>
        <span class="text">{#each litPieces(r.text, r.words) as p, j (j)}{#if p.lit}<span class="lit">{p.text}</span>{:else}{p.text}{/if}{/each}</span>
      </div>
    {/if}
  {/each}
</div>

<style>
  .diff {
    font: 400 12.5px/20px var(--mono);
    background: var(--code-box);
    border: 1px solid var(--line-soft);
    border-radius: var(--r-card);
    overflow-x: auto;
    flex: none;
  }
  .diff.all {
    max-height: min(420px, 45vh);
    overflow-y: auto;
    overscroll-behavior: contain;
  }
  .row {
    display: grid;
    grid-template-columns: 16px 40px 18px minmax(0, 1fr);
    color: var(--text-3);
    min-width: max-content;
  }
  .n {
    text-align: right;
    padding-right: 8px;
    font-variant-numeric: tabular-nums;
  }
  .mark {
    color: var(--warn);
    text-align: center;
  }
  .text {
    white-space: pre;
    color: var(--syn-plain);
    padding-right: 12px;
  }
  .row.add {
    background: var(--diff-add);
  }
  .row.remove {
    background: var(--diff-remove);
  }
  .row.add .n,
  .row.add .sign {
    color: var(--ok);
  }
  .row.remove .n,
  .row.remove .sign {
    color: var(--bad);
  }
  .row.add .text,
  .row.remove .text {
    color: var(--text);
  }
  .row.add .lit {
    background: var(--diff-add-word);
    border-radius: 2px;
  }
  .row.remove .lit {
    background: var(--diff-remove-word);
    border-radius: 2px;
  }
  .new-file .row.add {
    background: transparent;
  }
  .new-file .row.add .sign {
    box-shadow: inset 2px 0 0 var(--ok);
  }
  .new-file .row.add .text {
    color: var(--syn-plain);
  }
  .row.gap {
    background: var(--surface-1);
  }
  .gap-text {
    font: 400 12px/20px var(--font);
    color: var(--text-3);
  }
</style>
