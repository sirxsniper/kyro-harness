<script lang="ts">
  // The scaffold's shell: enough to see a session live (its items, its
  // prompt, its state) and to talk to it. The frontend phase replaces it
  // with the design (docs/desktop/PLAN.md, F1-F5); the contract, the
  // backends and the session store under src/lib stay.
  import { onMount } from "svelte";
  import { backend, useMock } from "./lib/backend";
  import type { BootInfo, Item } from "./lib/contract";
  import { Sessions } from "./lib/session/store.svelte";

  const sessions = new Sessions(backend);
  let boot = $state<BootInfo | undefined>();
  let error = $state("");
  let text = $state("");
  let frames = $state(0);
  const active = $derived(sessions.active);
  const prompt = $derived(active?.prompt);
  const pf = $derived(
    prompt?.fields as
      | { title?: string; text?: string; label?: string; options?: { id: string; label: string }[]; required?: boolean }
      | undefined,
  );

  onMount(() => {
    sessions.listen();
    const off = backend.on("kd:frame", () => (frames += 1));
    backend
      .boot()
      .then((b) => {
        boot = b;
        if (b.prefs.theme !== "system") document.documentElement.dataset.theme = b.prefs.theme;
        if (b.open.folder) open(b.open.folder);
      })
      .catch((e) => (error = String(e)));
    return () => {
      off();
      sessions.close();
    };
  });

  async function open(folder?: string) {
    error = "";
    try {
      const f = folder || (await backend.pickFolder({ title: "Open a folder" }));
      if (!f) return;
      const info = await backend.openSession({ folder: f });
      sessions.activeId = info.id;
    } catch (e) {
      error = String(e);
    }
  }

  async function send() {
    const s = sessions.active;
    if (!s || !text.trim()) return;
    const msg = text;
    text = "";
    const ack = await s.send({ type: "send_message", text: msg });
    if (ack.status === "refused") error = ack.message || "refused";
  }

  function answer(p: Item, option?: string, dismiss = false) {
    sessions.active?.send({ type: "answer", request_id: p.id, option_id: option, dismiss });
  }

  function line(it: Item): string {
    const f = it.fields as Record<string, unknown>;
    const t = f.text ?? f.summary ?? f.title ?? f.label ?? f.refusal ?? "";
    return typeof t === "string" ? t : JSON.stringify(t);
  }
</script>

<div class="shell">
  <header class="titlebar" style="--wails-draggable: drag">
    <span class="mark">K</span>
    <span class="name">Kyro Desktop</span>
    <span class="dim">{boot ? boot.app.version : ""}{useMock() ? " · mock" : ""}</span>
    <span class="grow"></span>
    <span class="dim">{frames} frames</span>
    <div class="winbtns" style="--wails-draggable: no-drag">
      <button aria-label="Minimise" onclick={() => backend.window("minimise")}>&#x2013;</button>
      <button aria-label="Maximise" onclick={() => backend.window("toggle")}>&#x25A1;</button>
      <button aria-label="Close" class="close" onclick={() => backend.quit(false)}>&#x2715;</button>
    </div>
  </header>
  <aside class="side">
    <button class="primary" onclick={() => open()}>Open a folder</button>
    {#each sessions.list as s (s.id)}
      <button class={["sess", { active: s.id === sessions.activeId }]} onclick={() => (sessions.activeId = s.id)}>
        <b>{s.info.folder.split(/[\\/]/).pop()}</b>
        <span class="dim">{s.status?.state ?? s.info.state}</span>
      </button>
    {/each}
    {#if error}<p class="err">{error}</p>{/if}
  </aside>
  <main class="main">
    {#if active}
      <div class="items" data-testid="items">
        {#each active.t.items as it (it.id)}
          <div class="item {it.kind}" data-kind={it.kind}>
            <span class="kind">{it.kind}</span>
            <span class="text">{line(it)}</span>
          </div>
        {/each}
      </div>
      {#if prompt && pf}
        <div class="prompt" data-testid="prompt">
          <div>{pf.title ?? pf.text ?? pf.label}</div>
          {#each pf.options ?? [] as o (o.id)}
            <button onclick={() => answer(prompt, o.id)}>{o.label}</button>
          {/each}
          {#if !pf.required}<button onclick={() => answer(prompt, undefined, true)}>Dismiss</button>{/if}
        </div>
      {/if}
      <form class="composer" onsubmit={(e) => { e.preventDefault(); send(); }}>
        <input bind:value={text} placeholder="Message Kyro" aria-label="Message" />
        <span class="dim">{active.status?.mode ?? ""} · {active.status?.model_name ?? "no model"}</span>
      </form>
    {:else}
      <div class="empty">
        <h1>Kyro Desktop</h1>
        <p class="dim">Open a folder to start a session.</p>
      </div>
    {/if}
  </main>
</div>

<style>
  .shell {
    display: grid;
    grid-template-columns: 240px 1fr;
    grid-template-rows: 36px 1fr;
    height: 100%;
  }
  .titlebar {
    grid-column: 1 / -1;
    display: flex;
    align-items: center;
    gap: 8px;
    padding-left: 12px;
    border-bottom: 1px solid var(--line);
    background: var(--surface);
    user-select: none;
  }
  .mark {
    display: inline-grid;
    place-items: center;
    width: 20px;
    height: 20px;
    border-radius: 6px;
    background: linear-gradient(135deg, var(--accent), var(--accent-2));
    color: #07101b;
    font-weight: 700;
    font-size: 12px;
  }
  .name {
    font-weight: 600;
  }
  .grow {
    flex: 1;
  }
  .dim {
    color: var(--dim);
    font-size: 12px;
  }
  .winbtns {
    display: flex;
    height: 100%;
  }
  .winbtns button {
    width: 46px;
    border: 0;
    background: transparent;
  }
  .winbtns button:hover {
    background: var(--surface-2);
  }
  .winbtns .close:hover {
    background: #c42b1c;
    color: #fff;
  }
  .side {
    display: flex;
    flex-direction: column;
    gap: 6px;
    padding: 10px;
    border-right: 1px solid var(--line);
    overflow: auto;
  }
  .primary,
  .sess,
  .prompt button {
    text-align: left;
    padding: 6px 10px;
    border: 1px solid var(--line);
    border-radius: var(--radius);
    background: var(--surface-2);
  }
  .sess {
    display: flex;
    justify-content: space-between;
  }
  .sess.active {
    border-color: var(--accent);
  }
  .err {
    color: var(--bad);
    font-size: 12px;
  }
  .main {
    display: flex;
    flex-direction: column;
    min-height: 0;
  }
  .items {
    flex: 1;
    overflow: auto;
    padding: 12px 16px;
  }
  .item {
    display: flex;
    gap: 10px;
    padding: 3px 0;
    white-space: pre-wrap;
  }
  .kind {
    flex: 0 0 120px;
    color: var(--dim);
    font: 12px var(--mono);
  }
  .prompt {
    display: flex;
    flex-wrap: wrap;
    gap: 6px;
    align-items: center;
    padding: 10px 16px;
    border-top: 1px solid var(--line);
    background: var(--surface);
  }
  .prompt > div {
    flex-basis: 100%;
    white-space: pre-wrap;
  }
  .composer {
    display: flex;
    gap: 10px;
    align-items: center;
    padding: 10px 16px;
    border-top: 1px solid var(--line);
  }
  .composer input {
    flex: 1;
    padding: 8px 10px;
    border-radius: var(--radius);
    border: 1px solid var(--line);
    background: var(--surface);
    color: var(--text);
  }
  .empty {
    margin: auto;
    text-align: center;
  }
</style>
