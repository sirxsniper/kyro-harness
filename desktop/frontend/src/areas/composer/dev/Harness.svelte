<script lang="ts">
  // The composer in a conversation column, its palette, the open prompt as
  // a plain card, and buttons that make the mock show each state.
  import { onMount } from "svelte";
  import { mockBackend } from "../../../lib/backend/mock";
  import type { Item } from "../../../lib/contract";
  import { App, setApp } from "../../shell/app.svelte";
  import { CommandPalette, Composer } from "..";

  const backend = mockBackend();
  const app = new App(backend);
  setApp(app);
  const s = $derived(app.active);

  onMount(() => {
    void app.start().then(() => {
      if (!app.active) void app.openFolder("D:\Projects\kyro-console");
    });
    return () => app.close();
  });

  function core() {
    return s ? backend.cores.get(s.id) : undefined;
  }

  function line(it: Item): string {
    const f = it.fields as Record<string, unknown>;
    const t = f.text ?? f.summary ?? f.title ?? f.label ?? "";
    return typeof t === "string" ? t.slice(0, 160) : "";
  }

  const states: [string, () => void][] = [
    ["working", () => core()?.setState({ live: { working: { text: "Running Shell · npm test", started_at: Date.now() - 72_000 } } }) ?? core()?.status({ state: "working" })],
    ["answer now", () => core()?.setState({ live: { working: { text: "Thinking", started_at: Date.now() - 18_000, answer_now: "offered" } } })],
    ["idle", () => (core()?.status({ state: "idle" }), core()?.setState({ live: {}, queue: [] }))],
    ["queue", () => core()?.setState({ queue: [{ id: "q1", text: "also check the page at 390 wide", when: "next_step" }, { id: "q2", text: "commit when the checks pass", when: "after_turn" }] })],
    ["compacting", () => core()?.setState({ live: { compaction: { phase: "thinking", tokens: 412_000, written: 0, summary: 0, expected: 4000 } } })],
    ["connecting", () => core()?.status({ state: "connecting" })],
    ["no model", () => core()?.status({ state: "no_model" })],
    ["limit", () => core()?.status({ week_used_percent: 100, week_state: "limit" })],
    ["bypass", () => core()?.setControl("mode", "bypass")],
    ["ultracode", () => {
      const c = core();
      if (!c) return;
      c.setControl("ultracode", !(c.state.controls.find((x) => x.name === "ultracode")?.value));
    }],
    ["filters off", () => core()?.setControl("filters", false)],
    ["suggestion", () => core()?.setState({ input: { suggestion: "commit the changes" } })],
  ];
</script>

<div class="page">
  <div class="bar">
    {#each states as [name, f] (name)}<button type="button" onclick={f}>{name}</button>{/each}
    <button type="button" onclick={() => (app.ui.palette = "palette")}>palette</button>
    <button type="button" onclick={() => (app.ui.popover = "context")}>context</button>
  </div>
  <main class="col">
    <div class="conv">
      {#if s}
        {#each s.t.items.slice(-30) as it (it.id)}
          <div class="it"><b>{it.kind}</b> {line(it)}</div>
        {/each}
      {/if}
    </div>
    {#if s?.prompt}
      {const p = $derived(s.prompt)}
      <div class="card">
        <b>{(p.fields as { title?: string; text?: string }).title ?? (p.fields as { text?: string }).text ?? p.kind}</b>
        {#each ((p.fields as { options?: { id: string; label: string }[] }).options ?? []) as o (o.id)}
          <button type="button" onclick={() => s.send({ type: "answer", request_id: p.id, option_id: o.id })}>{o.label}</button>
        {/each}
        <button type="button" onclick={() => s.send({ type: "answer", request_id: p.id, dismiss: true })}>Dismiss</button>
      </div>
    {/if}
    {#if s}<Composer session={s} />{/if}
  </main>
</div>
<CommandPalette />

<style>
  .page {
    height: 100%;
    display: flex;
    flex-direction: column;
  }
  .bar {
    display: flex;
    flex-wrap: wrap;
    gap: 4px;
    padding: 6px;
    background: var(--chrome);
  }
  .bar button,
  .card button {
    height: 24px;
    padding: 0 8px;
    border-radius: 6px;
    border: 1px solid var(--line);
    background: var(--surface-3);
    color: var(--text);
    font-size: 12px;
  }
  .col {
    flex: 1;
    min-height: 0;
    display: flex;
    flex-direction: column;
    max-width: 1000px;
    width: 100%;
    margin: 0 auto;
    background: var(--bg);
  }
  .conv {
    flex: 1;
    overflow: auto;
    padding: 12px 28px;
    display: flex;
    flex-direction: column;
    justify-content: flex-end;
    gap: 4px;
  }
  .it {
    color: var(--text-2);
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .it b {
    color: var(--text-3);
    font-weight: 500;
    margin-right: 6px;
  }
  .card {
    margin: 0 28px;
    padding: 12px;
    border: 1px solid var(--warn);
    border-radius: 14px;
    background: var(--surface-2);
    display: flex;
    flex-wrap: wrap;
    gap: 6px;
    align-items: center;
  }
</style>
