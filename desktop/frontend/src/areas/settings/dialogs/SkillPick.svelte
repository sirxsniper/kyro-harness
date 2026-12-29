<script lang="ts">
  // A pick list (kyro skill's ask.multi, SPEC 7.3): a collection's skills
  // to install, the imports with updates, another app's skills to import.
  // One row each with its line, "All", the yes (Install, Update, Import:
  // the list's own word) and Cancel. Above the rows, what the engine says
  // of them: where they are from and what ticking does (an update's
  // changes). The rows ticked go back as picks with the list's id
  // (picksFor), so they count only for this list; nothing ticked does
  // nothing.
  import type { SetupAsks } from "../ctx.svelte";
  import { pickWords } from "../sections/skills";
  import Check from "../ui/Check.svelte";
  import Modal from "../ui/Modal.svelte";
  import SetupLines from "../ui/SetupLines.svelte";

  let { setup }: { setup: SetupAsks } = $props();
  const q = $derived(setup.current?.ask.multi ? setup.current : undefined);
  // the rows ticked: a new list starts as the engine ticks it
  let own = $state<{ q: unknown; rows: boolean[] } | undefined>();
  const ticked = $derived(own && own.q === q ? own.rows : (q?.ask.items ?? []).map((it) => it.on));
  const set = (rows: boolean[]) => (own = { q, rows });
  const tick = (i: number, v: boolean) => set(ticked.map((t, j) => (j === i ? v : t)));
  const n = $derived(ticked.filter(Boolean).length);
  const all = $derived(ticked.length > 0 && n === ticked.length);
  const install = $derived(q?.ask.options[0] ?? "Install");
  const words = $derived(pickWords(install));
  const no = $derived(q && q.ask.options.length > 1 ? q.ask.options[q.ask.options.length - 1] : "Cancel");

  function done(ok: boolean) {
    if (!q) return;
    if (!ok || n === 0) return q.answer(-1);
    const rows = ticked.flatMap((t, i) => (t ? [i] : []));
    if (q.pick) q.pick(rows);
    else q.answer(-1);
  }
</script>

{#if q}
  <Modal title={q.ask.title} wide onclose={() => done(false)}>
    {#if q.note}<p class="step">{q.note}</p>{/if}
    {#if q.lines.length}<SetupLines lines={q.lines} />{/if}
    {#if q.ask.detail && q.ask.detail.includes("\n")}
      <div class="dlg-body detail">{q.ask.detail}</div>
    {:else if q.ask.detail}<p class="dlg-body">{q.ask.detail}</p>{/if}
    <div class="pick" role="group" aria-label={words.rows}>
      <div class="all">
        <Check bind:checked={() => all, (v) => set(ticked.map(() => v))}><span>All</span></Check>
        <span class="count" aria-live="polite">{n} of {ticked.length} ticked</span>
      </div>
      <ul class="rows">
        {#each q.ask.items ?? [] as it, i (i)}
          <li>
            <Check bind:checked={() => ticked[i], (v) => tick(i, v)}>
              <span class="lbl">{it.label}</span>
              {#if it.detail}<span class="det">{it.detail}</span>{/if}
            </Check>
          </li>
        {/each}
      </ul>
    </div>
    <p class="hint">{words.hint}</p>
    {#snippet buttons()}
      <button type="button" class="btn" onclick={() => done(false)}>{no === "No" ? "Cancel" : no}</button>
      <button type="button" class="btn primary" disabled={n === 0} onclick={() => done(true)}>{install}{n > 1 ? ` ${n}` : ""}</button>
    {/snippet}
  </Modal>
{/if}

<style>
  .detail {
    max-height: 30vh;
    overflow: auto;
    padding: 10px 14px;
    border-radius: 10px;
    border: 1px solid var(--k-line-soft);
    background: var(--k-bg);
    font-size: 13px;
    line-height: 20px;
    white-space: pre-wrap;
    overflow-wrap: anywhere;
  }
  .step {
    margin: -8px 0 0;
    font: 500 12.5px/18px var(--k-font);
    color: var(--k-text3);
  }
  .pick {
    border-radius: 10px;
    border: 1px solid var(--k-line-soft);
    background: var(--k-bg);
    display: flex;
    flex-direction: column;
    min-height: 0;
  }
  .all {
    display: flex;
    align-items: center;
    gap: 12px;
    padding: 10px 14px;
    border-bottom: 1px solid var(--k-line-soft);
  }
  .count {
    margin-left: auto;
    font: 400 12px/16px var(--k-font);
    color: var(--k-text3);
    font-variant-numeric: tabular-nums;
  }
  .rows {
    list-style: none;
    margin: 0;
    padding: 6px 0;
    max-height: min(46vh, 420px);
    overflow: auto;
  }
  .rows li {
    padding: 7px 14px;
  }
  .lbl {
    font: 600 13px/18px var(--k-mono);
    font-variant-ligatures: none;
    color: var(--k-text);
    overflow-wrap: anywhere;
  }
  .det {
    font: 400 12.5px/18px var(--k-font);
    color: var(--k-text2);
    overflow-wrap: anywhere;
  }
  .hint {
    margin: 0;
    font: 400 12.5px/18px var(--k-font);
    color: var(--k-text3);
  }
</style>
