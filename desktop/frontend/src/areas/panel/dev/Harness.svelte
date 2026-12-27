<script lang="ts">
  // The harness: a mock session with work in progress, the right panel on
  // the right and the chosen view beside it, as the shell lays them out.
  import { onMount } from "svelte";
  import { mockBackend } from "../../../lib/backend/mock";
  import { Sessions } from "../../../lib/session/store.svelte";
  import { ChangesView, PicturesView, RightPanel, SessionsView, setPanelHost, WorkView, type PanelTab, type PanelView } from "..";
  import { fillWork, panelPickerScenario } from "./fixture";

  const q = new URLSearchParams(location.search);
  if (q.get("theme")) document.documentElement.dataset.theme = q.get("theme")!;
  document.documentElement.dataset.motion = q.get("motion") ?? "full";
  const backend = mockBackend({ speed: 0 });
  // The first saved conversation is the one open in the harness's session.
  const listed = backend.conversations.bind(backend);
  backend.conversations = async (folder) => (await listed(folder)).map((c, i) => (i === 0 && sessions.activeId ? { ...c, session: sessions.activeId } : c));
  const sessions = new Sessions(backend);
  let view = $state<PanelView>((q.get("view") as PanelView) || "conversation");
  let tab = $state<PanelTab>((q.get("tab") as PanelTab) || "work");
  let nav = $state<{ item?: string; path?: string; scope?: "turn" | "earlier" | "session" | "uncommitted" }>({});
  let log = $state<string[]>([]);

  setPanelHost({
    backend,
    navigate: (v, opts) => {
      log = [...log.slice(-4), `navigate ${v} ${JSON.stringify(opts ?? {})}`];
      view = v;
      nav = opts ?? {};
    },
  });

  onMount(() => {
    sessions.listen();
    void backend.openSession({ folder: "D:\\Projects\\kyro-console" }).then((info) => {
      sessions.activeId = info.id;
      setTimeout(() => {
        const core = backend.cores.get(info.id);
        if (core) core.scenarios.unshift(panelPickerScenario);
        if (core && q.get("empty") === null) fillWork(core, q.get("idle") === null);
      }, 30);
    });
    return () => sessions.close();
  });

  const s = $derived(sessions.active);
</script>

<div class="h">
  <div class="bar">
    {#each ["conversation", "work", "changes", "sessions", "pictures"] as v (v)}
      <button type="button" aria-pressed={view === v} onclick={() => (view = v as PanelView)}>{v}</button>
    {/each}
    <span class="log">{log[log.length - 1] ?? ""}</span>
  </div>
  <div class="main">
    {#if s}
      <div class="view">
        {#if view === "work"}
          <WorkView session={s} select={nav.item} />
        {:else if view === "changes"}
          <ChangesView session={s} path={nav.path} scope={nav.scope} />
        {:else if view === "sessions"}
          <SessionsView session={s} {sessions} />
        {:else if view === "pictures"}
          <PicturesView session={s} />
        {:else}
          <div class="conv">The conversation (the shell's) goes here.</div>
        {/if}
      </div>
      {#if view === "conversation"}
        <div class="right"><RightPanel session={s} bind:tab /></div>
      {/if}
    {/if}
  </div>
</div>

<style>
  .h {
    height: 100vh;
    display: flex;
    flex-direction: column;
    background: var(--bg);
    color: var(--text);
  }
  .bar {
    height: 32px;
    display: flex;
    gap: 4px;
    align-items: center;
    padding: 0 8px;
    background: var(--chrome);
    border-bottom: 1px solid var(--line-soft);
    font-size: 12px;
  }
  .bar button {
    border: 0;
    background: transparent;
    color: var(--text-2);
    padding: 2px 8px;
    border-radius: 6px;
  }
  .bar button[aria-pressed="true"] {
    background: var(--surface-3);
    color: var(--text);
  }
  .log {
    margin-left: auto;
    color: var(--text-3);
    font-family: var(--mono);
  }
  .main {
    flex: 1;
    min-height: 0;
    display: flex;
  }
  .view {
    flex: 1;
    min-width: 0;
  }
  .conv {
    padding: 24px;
    color: var(--text-3);
  }
  .right {
    width: 360px;
    flex: none;
  }
</style>
