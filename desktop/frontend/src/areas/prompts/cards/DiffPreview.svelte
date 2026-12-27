<script lang="ts" module>
  /** The rows one page of "Show all lines" shows. */
  export const pageRows = 12;

  /** A page's first row, kept inside the rows (the last page is a full one). */
  export function pageStart(start: number, n: number): number {
    return Math.max(0, Math.min(start, n - pageRows));
  }
</script>

<script lang="ts">
  // A change as the permission card previews it (design spec 4, Diff lines;
  // 8g): numbered rows on their bands, changed words lit, the row that makes
  // it ask marked ▸, cut to about 12 rows with "… N lines" in the gaps; or,
  // with "Show all lines" (Ctrl O), every row paged in place twelve at a
  // time ("lines 13–24 of 40 · PgUp PgDn · Show fewer"), so the card's
  // answers stay in view and only one page of rows is ever drawn.
  import { cutRows, litPieces, plural, type DiffRow } from "../logic";

  let {
    rows,
    mark = -1,
    all = false,
    newFile = false,
    label,
    start = $bindable(0),
    onfewer,
  }: { rows: DiffRow[]; mark?: number; all?: boolean; newFile?: boolean; label: string; start?: number; onfewer?: () => void } = $props();

  const marked = $derived(rows.map((r, i) => (i === mark ? { ...r, marked: true } : r)));
  const top = $derived(pageStart(start, marked.length));
  const paged = $derived(all && marked.length > pageRows);
  const shown = $derived(all ? marked.slice(top, top + pageRows) : cutRows(marked, mark));

  // The wheel over the rows moves them three at a time; past either end it
  // scrolls what is behind, as a scroll box would.
  function onwheel(e: WheelEvent) {
    if (!paged || !e.deltaY) return;
    const next = pageStart(top + Math.sign(e.deltaY) * 3, marked.length);
    if (next === top) return;
    e.preventDefault();
    start = next;
  }
</script>


<div class={["diff", { "new-file": newFile }]} role="figure" aria-label={label} onwheel={paged ? onwheel : undefined}>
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
{#if paged}
  <div class="pager" aria-live="polite">
    <span class="tnum">lines {top + 1}–{Math.min(top + pageRows, marked.length)} of {marked.length}</span>
    <span aria-hidden="true">·</span>
    <button type="button" class="key" aria-label="Earlier lines (PgUp)" disabled={top === 0} onclick={() => (start = pageStart(top - pageRows, marked.length))}><kbd>PgUp</kbd></button>
    <button type="button" class="key" aria-label="Later lines (PgDn)" disabled={top + pageRows >= marked.length} onclick={() => (start = pageStart(top + pageRows, marked.length))}><kbd>PgDn</kbd></button>
    {#if onfewer}
      <span aria-hidden="true">·</span>
      <button type="button" class="fewer" onclick={onfewer}>Show fewer</button>
    {/if}
  </div>
{/if}

<style>
  .diff {
    font: 400 12.5px/20px var(--mono);
    background: var(--code-box);
    border: 1px solid var(--line-soft);
    border-radius: var(--r-card);
    overflow-x: auto;
    flex: none;
  }
  .pager {
    display: flex;
    align-items: center;
    gap: 6px;
    margin-top: -6px;
    font: 400 12px/18px var(--font);
    color: var(--text-3);
    flex: none;
  }
  .key {
    display: inline-flex;
    padding: 0;
    border: 0;
    border-radius: var(--r-chip);
    background: transparent;
  }
  .key:hover:not(:disabled) kbd {
    color: var(--text);
    border-color: var(--line-strong);
  }
  .key:disabled {
    opacity: 0.45;
  }
  .fewer {
    padding: 0;
    border: 0;
    border-radius: var(--r-chip);
    background: transparent;
    color: var(--text-2);
    font: 500 12px/18px var(--font);
  }
  .fewer:hover {
    color: var(--text);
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
