<script lang="ts">
  // A diff (design spec 4, diff lines): line numbers, − / + bands, changed
  // words marked, syntax colours by the file's language (loaded on first
  // use). After `fold` changed lines (20; 8 for a new file) the rest folds
  // into "… N more lines · Show all lines".
  import { Button } from "../../lib/ui";
  import type { TextOrBlob } from "../../lib/contract";
  import { changedCount, parseDiff, type DiffLine } from "./diff";
  import { highlightLine, langOf } from "./markdown";
  import { shown } from "./text";

  let {
    diff,
    path = "",
    newFile = false,
    fold,
    more = 0,
    onshowall,
  }: {
    diff: TextOrBlob | undefined;
    path?: string;
    newFile?: boolean;
    /** Changed lines shown before the fold (0: all). */
    fold?: number;
    /** Changed lines the engine left out (diff_more). */
    more?: number;
    onshowall?: () => void;
  } = $props();

  const lines = $derived(parseDiff(shown(diff)));
  const limit = $derived(fold ?? (newFile ? 8 : 20));
  const cut = $derived.by(() => {
    if (!limit) return lines.length;
    let n = 0;
    for (let i = 0; i < lines.length; i++) {
      if (lines[i].kind === "add" || lines[i].kind === "del") n++;
      if (n > limit) return i;
    }
    return lines.length;
  });
  const visible = $derived(lines.slice(0, cut));
  const hidden = $derived(changedCount(lines.slice(cut)) + more);
  const prose = $derived(/\.(md|txt|markdown|rst)$/i.test(path));
  const lang = $derived(langOf(path));
  let colored = $state<Record<number, string>>({});

  $effect(() => {
    const l = lang;
    const want = visible;
    if (!l) return;
    let live = true;
    void (async () => {
      const out: Record<number, string> = {};
      for (let i = 0; i < want.length; i++) {
        const d = want[i];
        if (d.marks || d.kind === "gap" || d.kind === "more" || !d.text) continue;
        const html = await highlightLine(d.text, l);
        if (!live || html === undefined) return;
        out[i] = html;
      }
      if (live) colored = out;
    })();
    return () => {
      live = false;
    };
  });

  function pieces(d: DiffLine): { text: string; mark: boolean }[] {
    if (!d.marks?.length) return [{ text: d.text, mark: false }];
    const out: { text: string; mark: boolean }[] = [];
    let pos = 0;
    for (const [a, b] of d.marks) {
      if (a > pos) out.push({ text: d.text.slice(pos, a), mark: false });
      out.push({ text: d.text.slice(a, b), mark: true });
      pos = b;
    }
    if (pos < d.text.length) out.push({ text: d.text.slice(pos), mark: false });
    return out;
  }
</script>

<div class={["diff", { prose, nf: newFile }]} role="table" aria-label={path ? `Changes to ${path}` : "Changes"}>
  {#each visible as d, i (i)}
    {#if d.kind === "gap" || d.kind === "more"}
      <div class="row gap" role="row"><span></span><span></span><span class="t">{d.text}</span></div>
    {:else}
      <div class={["row", d.kind]} role="row">
        <span class="n tnum">{d.num ?? ""}</span>
        <span class="s" aria-label={d.kind === "add" ? "added" : d.kind === "del" ? "removed" : undefined}>{d.kind === "add" ? "+" : d.kind === "del" ? "−" : ""}</span>
        <span class="t">{#if colored[i] !== undefined}{@html colored[i]}{:else}{#each pieces(d) as p, k (k)}{#if p.mark}<mark>{p.text}</mark>{:else}{p.text}{/if}{/each}{/if}</span>
      </div>
    {/if}
  {/each}
</div>
{#if hidden > 0}
  <div class="fold">
    <span>… {hidden} more line{hidden === 1 ? "" : "s"}</span>
    {#if onshowall}<Button variant="ghost" size="sm" kbd="Ctrl+O" onclick={onshowall}>Show all lines</Button>{/if}
  </div>
{/if}

<style>
  .diff {
    font: 400 12.5px/20px var(--mono);
    background: var(--code-box);
    border: 1px solid var(--line-soft);
    border-radius: var(--r-card);
    overflow-x: auto;
    padding: 4px 0;
  }
  .row {
    display: grid;
    grid-template-columns: 48px 18px minmax(0, 1fr);
    color: var(--text-3);
    min-width: max-content;
  }
  .n {
    text-align: right;
    padding-right: 8px;
  }
  .t {
    white-space: pre;
    color: var(--syn-plain);
    padding-right: 12px;
  }
  .prose .t {
    white-space: pre-wrap;
  }
  .prose .row {
    min-width: 0;
  }
  .del {
    background: var(--diff-remove);
  }
  .del .n,
  .del .s {
    color: var(--bad);
  }
  .add {
    background: var(--diff-add);
  }
  .add .n,
  .add .s {
    color: var(--ok);
  }
  .add .t,
  .del .t {
    color: var(--text);
  }
  .nf .add {
    background: transparent;
  }
  .nf .add .s {
    box-shadow: inset 2px 0 0 var(--ok);
    color: transparent;
  }
  .nf .add .t {
    color: var(--syn-plain);
  }
  mark {
    color: inherit;
    border-radius: 2px;
  }
  .del mark {
    background: var(--diff-remove-word);
  }
  .add mark {
    background: var(--diff-add-word);
  }
  .gap {
    color: var(--text-3);
  }
  .gap .t {
    color: var(--text-3);
  }
  .fold {
    display: flex;
    align-items: center;
    gap: 8px;
    font: 400 12.5px var(--font);
    color: var(--text-3);
    padding-top: 4px;
  }
</style>
