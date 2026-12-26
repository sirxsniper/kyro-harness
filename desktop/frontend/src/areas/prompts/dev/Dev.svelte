<script lang="ts">
  // The dev page: a session on the mock backend, a plain conversation that
  // draws the area's items, the prompt host where the message box is, the
  // dialog and toast hosts, and a button for every scenario (?run=<word>
  // sends one at start; ?theme=light, ?motion=reduced).
  import { onMount } from "svelte";
  import type { Item } from "../../../lib/contract";
  import { mockBackend } from "../../../lib/backend/mock";
  import { Sessions } from "../../../lib/session/store.svelte";
  import { configurePrompts } from "../app";
  import { addPromptScenarios } from "../mock";
  import { confirmDialog, openBackgroundTask, openCodeMap, askQuit } from "../dialogs.svelte";
  import { toast } from "../toasts.svelte";
  import PromptHost from "../PromptHost.svelte";
  import DialogHost from "../DialogHost.svelte";
  import ToastHost from "../ToastHost.svelte";
  import NoticeLine from "../items/NoticeLine.svelte";
  import DocumentCard from "../items/DocumentCard.svelte";
  import GoalMetCard from "../items/GoalMetCard.svelte";
  import GoalPanel from "../items/GoalPanel.svelte";
  import ResolvedPrompt from "../items/ResolvedPrompt.svelte";
  import TitleState from "../items/TitleState.svelte";
  import { docksCard } from "../index";
  import "../prompts.css";

  const params = new URLSearchParams(location.search);
  const backend = mockBackend({ speed: params.has("fast") ? 0 : 1 });
  const sessions = new Sessions(backend);
  configurePrompts({ backend, sessions });
  addPromptScenarios(backend);
  if (params.get("theme")) document.documentElement.dataset.theme = params.get("theme")!;
  if (params.get("motion")) document.documentElement.dataset.motion = params.get("motion")!;

  const s = $derived(sessions.active);
  const docked = $derived(docksCard(s));
  let text = $state("");

  const words = [
    "perm edit", "perm new", "perm shell", "perm rm", "perm checks", "perm mcp",
    "guard stop", "guard account", "guard runas", "guard desktop", "guard kyro",
    "ask", "ask text", "plan", "goal", "checks", "wfstop", "trust", "fork", "signin", "mcp signin", "pick", "pick long", "key", "notices", "goal state",
  ];

  onMount(() => {
    sessions.listen();
    void backend.openSession({ folder: "D:\\Projects\\kyro-console" }).then((info) => {
      sessions.activeId = info.id;
      const run = params.get("run");
      if (run) setTimeout(() => send(run), 150);
    });
    return () => sessions.close();
  });

  async function send(t: string) {
    if (!sessions.active || !t.trim()) return;
    await sessions.active.send({ type: "send_message", text: t });
  }

  function onkey(e: KeyboardEvent) {
    if (e.key === "Enter" && !e.shiftKey) {
      e.preventDefault();
      const t = text;
      text = "";
      void send(t);
    }
  }

  function line(it: Item): string {
    const f = it.fields as Record<string, unknown>;
    const t = f.text ?? f.summary ?? f.title ?? f.label ?? "";
    return typeof t === "string" ? t : JSON.stringify(t);
  }
</script>

<div class="page">
  <nav class="side" aria-label="Scenarios">
    <h1>Prompts</h1>
    <div class="title">Kyro Desktop <TitleState session={s} /></div>
    {#each words as w (w)}<button type="button" class="kdp-btn small" onclick={() => send(w)}>{w}</button>{/each}
    <hr />
    <button type="button" class="kdp-btn small" onclick={() => confirmDialog({ title: "Replace the goal?", body: "A goal is set already: “Dark mode for the settings page with tests passing”. Replace it with this one? The current goal and its workflow stop.", buttons: [{ label: "Keep the current goal", value: "keep" }, { label: "Replace it", value: "replace", style: "primary" }], cancel: "keep" }).then((v) => toast({ level: "info", title: "Answered " + v }))}>confirm</button>
    <button type="button" class="kdp-btn small" onclick={() => openBackgroundTask("D:\\Projects\\kyro-console", "Check every dependency for updates and open one pull request with the safe ones.")}>background task</button>
    <button type="button" class="kdp-btn small" onclick={() => s && openCodeMap(s.id)}>code map</button>
    <button type="button" class="kdp-btn small" onclick={() => s && askQuit([s.info])}>quit</button>
    <button type="button" class="kdp-btn small" onclick={() => toast({ level: "ok", title: "Restored 3 files", body: "The last turn's changes are undone.", actions: [{ label: "Redo", run: () => {} }] })}>toast ok</button>
    <button type="button" class="kdp-btn small" onclick={() => toast({ level: "info", title: "Kyro Desktop v0.1.1 is out", actions: [{ label: "Restart to use it", primary: true, run: () => {} }, { label: "Release notes", run: () => {} }] })}>toast update</button>
    <button type="button" class="kdp-btn small" onclick={() => toast({ level: "warn", title: "Retrying in 3s", body: "The server dropped the connection." })}>toast warn</button>
    <button type="button" class="kdp-btn small" onclick={() => toast({ level: "error", title: "Kyro could not reach Kyro console", body: "Send a message to try again.", actions: [{ label: "Change the server", run: () => {} }] })}>toast error</button>
  </nav>
  <main class="main">
    <div class="conv" data-scroll="conversation">
      <div class="col">
        {#each s?.t.items ?? [] as it (it.id)}
          {#if it.kind === "notice"}
            <NoticeLine item={it as Item<"notice">} />
          {:else if it.kind === "document"}
            <DocumentCard item={it as Item<"document">} session={s} />
          {:else if it.kind === "goal"}
            <GoalMetCard item={it as Item<"goal">} session={s} />
          {:else if (it.kind === "permission" || it.kind === "question" || it.kind === "field" || it.kind === "picker") && (it.fields as { resolved?: unknown }).resolved}
            <ResolvedPrompt item={it} />
          {:else if it.kind === "command_output"}
            <pre class="out">{line(it)}</pre>
          {:else if it.kind === "user_message"}
            <div class="you">{line(it)}</div>
          {:else if it.kind !== "permission" && it.kind !== "question" && it.kind !== "field" && it.kind !== "picker"}
            <div class="other">{it.kind} · {line(it).slice(0, 120)}</div>
          {/if}
        {/each}
      </div>
    </div>
    {#if s}<PromptHost session={s} />{/if}
    {#if !docked}
      <div class="composer" data-testid="composer">
        <textarea aria-label="Message" rows="2" bind:value={text} onkeydown={onkey} placeholder="Ask Kyro to do something · try a scenario word"></textarea>
      </div>
    {/if}
  </main>
  <aside class="panel" aria-label="Goal">{#if s}<GoalPanel session={s} />{/if}</aside>
</div>
<DialogHost />
<ToastHost />

<style>
  .page {
    height: 100vh;
    display: grid;
    grid-template-columns: 200px minmax(0, 1fr) 320px;
    background: var(--bg);
    color: var(--text);
  }
  .side {
    display: flex;
    flex-direction: column;
    gap: 4px;
    padding: 12px;
    background: var(--surface-1);
    border-right: 1px solid var(--line-soft);
    overflow-y: auto;
  }
  .side .kdp-btn {
    justify-content: flex-start;
  }
  h1 {
    font: 600 16px var(--display);
  }
  .title {
    font-size: 12px;
    color: var(--text-2);
    margin-bottom: 8px;
  }
  hr {
    width: 100%;
    border: 0;
    border-top: 1px solid var(--line-soft);
  }
  .main {
    display: flex;
    flex-direction: column;
    min-height: 0;
  }
  .conv {
    flex: 1;
    min-height: 0;
    overflow-y: auto;
    padding: 16px 28px;
  }
  .col {
    max-width: 760px;
    margin: 0 auto;
    display: flex;
    flex-direction: column;
    gap: 12px;
  }
  .you {
    align-self: flex-end;
    background: var(--user);
    border: 1px solid var(--user-line);
    border-radius: 14px 14px 4px 14px;
    padding: 10px 14px;
  }
  .other {
    font-size: 12px;
    color: var(--text-3);
  }
  .out {
    font: 12px/18px var(--mono);
    color: var(--text-2);
    white-space: pre-wrap;
  }
  .composer {
    padding: 8px 28px 12px;
  }
  .composer textarea {
    display: block;
    width: 100%;
    max-width: 760px;
    margin: 0 auto;
    border-radius: 14px;
    background: var(--surface-2);
    border: 1px solid var(--line);
    padding: 12px 14px;
    color: var(--text);
    font: 14px/22px var(--font);
    resize: none;
  }
  .panel {
    border-left: 1px solid var(--line-soft);
    background: var(--surface-1);
    padding: 16px;
    overflow-y: auto;
  }
</style>
