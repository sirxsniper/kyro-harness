<script lang="ts">
  // The Sessions view (design spec 8e; Sessions board): every saved
  // conversation of this project or all of them, newest first by day, with
  // search, rename (F2) and delete (Del); the chosen one's messages with
  // Rewind to before / Fork from here (for a conversation open now), Open,
  // Fork, Export, Delete, Undo last turn and Redo.
  import "../panel.css";
  import Icon from "../Icon.svelte";
  import ToastStack from "../ToastStack.svelte";
  import RewindDialog from "./RewindDialog.svelte";
  import { runCommand } from "../lib/commands";
  import { baseName, clockTime, dayGroup, dayTime, firstLine, plural } from "../lib/format";
  import { getBackend, navigate, openFile, Toasts } from "../lib/host.svelte";
  import { useHidden } from "../lib/live.svelte";
  import { needsYou } from "../../shell/session";
  import type { Backend, Conversation, ConversationTurn, Item, Project, TurnMedia } from "../../../lib/contract";
  import type { Session, Sessions } from "../../../lib/session/store.svelte";

  let {
    session,
    sessions,
    select,
  }: {
    /** The session on screen (its folder is "This project"). */
    session?: Session;
    /** The window's sessions: a conversation open in one shows its messages, and opening switches to it. */
    sessions?: Sessions;
    /** A session id to select first. */
    select?: string;
  } = $props();

  type Row = Conversation & { folder: string; project: string };

  const toasts = new Toasts();
  const vis = useHidden();
  let backend: Backend | undefined;
  let projects = $state<Project[]>([]);
  let all = $state<Row[]>([]);
  let found = $state<Row[] | undefined>();
  let query = $state("");
  let scope = $state<"project" | "all">("project");
  let chosen = $state<string | undefined>();
  let renaming = $state<string | undefined>();
  let newName = $state("");
  let confirmDelete = $state<Row | undefined>();
  let dialog = $state<{ kind: "rewind" | "fork"; message?: string; turn?: number; session: Session } | undefined>();
  let loading = $state(true);
  let listEl: HTMLElement | undefined = $state();
  let delDlg: HTMLDialogElement | undefined = $state();

  const folder = $derived(session?.info?.folder || session?.t.state.status?.folder || projects[0]?.folder || "");
  const folders = $derived(scope === "all" ? projects.map((p) => p.folder) : folder ? [folder] : []);

  async function load() {
    const b = (backend ??= await getBackend());
    loading = true;
    try {
      projects = await b.projects();
      const lists = await Promise.all(
        (scope === "all" ? projects.map((p) => p.folder) : folder ? [folder] : []).map(async (f) => {
          const name = projects.find((p) => p.folder === f)?.name ?? baseName(f);
          return (await b.conversations(f)).map((c) => ({ ...c, folder: f, project: name }));
        }),
      );
      all = lists.flat().sort((a, b) => b.updated - a.updated);
    } catch (e) {
      toasts.show({ title: "Could not read the sessions", body: String(e), level: "error" });
    } finally {
      loading = false;
    }
  }

  $effect(() => {
    void scope;
    void folder;
    void load();
  });

  // A conversation started, ended or renamed elsewhere: read the list again.
  $effect(() => {
    let off: (() => void) | undefined;
    void getBackend().then((b) => (off = b.on("kd:projects", () => void load())));
    return () => off?.();
  });

  // Search: every word, in the titles and anything said (the engine's search).
  let searchTimer: ReturnType<typeof setTimeout> | undefined;
  $effect(() => {
    const q = query.trim();
    const fs = folders;
    clearTimeout(searchTimer);
    if (!q) {
      found = undefined;
      return;
    }
    searchTimer = setTimeout(async () => {
      const b = (backend ??= await getBackend());
      try {
        const lists = await Promise.all(
          fs.map(async (f) => {
            const name = projects.find((p) => p.folder === f)?.name ?? baseName(f);
            return (await b.searchConversations(f, q)).map((c) => ({ ...c, folder: f, project: name }));
          }),
        );
        if (query.trim() === q) found = lists.flat().sort((a, b) => b.updated - a.updated);
      } catch (e) {
        toasts.show({ title: "Search failed", body: String(e), level: "error" });
      }
    }, 220);
  });

  const rows = $derived(found ?? all);
  const groups = $derived.by(() => {
    const out: { day: string; rows: Row[] }[] = [];
    for (const r of rows) {
      const day = dayGroup(r.updated || r.started);
      const last = out[out.length - 1];
      if (last?.day === day) last.rows.push(r);
      else out.push({ day, rows: [r] });
    }
    return out;
  });

  $effect(() => {
    if (select && !chosen) chosen = all.find((r) => r.session === select)?.path;
  });
  const current = $derived(rows.find((r) => r.path === chosen) ?? rows[0]);
  /** The session of this window a conversation is open in (the backend's mark, or the session's own log). */
  function liveFor(r: Row | undefined): Session | undefined {
    if (!r) return undefined;
    if (r.session) return sessions?.get(r.session) ?? (session?.id === r.session ? session : undefined);
    const all = sessions?.list ?? (session ? [session] : []);
    return all.find((s) => s.info?.state !== "ended" && (s.info?.conversation === r.path || s.t.state.desktop?.conversation === r.path));
  }
  const live = $derived(liveFor(current));
  const isActive = $derived(!!live && live.id === session?.id);
  const liveWorking = $derived(live?.status?.state === "working");

  // The open conversation's messages: what the session's transcript holds.
  interface Msg {
    text: string;
    /** When it was sent (unix ms), when the log or the session says. */
    at?: number;
    turn?: number;
    earlier?: boolean;
    reply?: string;
    tools?: number;
    /** The turns before it were compacted. */
    summary?: boolean;
    /** The files its calls made (Kyro Cloud's pictures and songs). */
    media?: TurnMedia[];
  }

  /** A song's length as m:ss, rounded to the second first (119.6 s is 2:00, never 1:60). */
  function minSec(seconds: number): string {
    const t = Math.round(seconds);
    return `${Math.floor(t / 60)}:${String(t % 60).padStart(2, "0")}`;
  }

  // A conversation not open in a session: its exchanges as its log holds them.
  let turns = $state<ConversationTurn[] | undefined>();
  let turnsFor = "";
  $effect(() => {
    const r = current;
    if (!r || live) {
      turnsFor = "";
      turns = undefined;
      return;
    }
    if (turnsFor === r.path) return;
    turnsFor = r.path;
    turns = undefined;
    void (async () => {
      try {
        const b = (backend ??= await getBackend());
        const t = await b.conversationTurns(r.path);
        if (turnsFor === r.path) turns = t;
      } catch {
        if (turnsFor === r.path) turns = [];
      }
    })();
  });

  // Oldest first, as the board has it ("Your messages · 6 · oldest first").
  const messages = $derived.by(() => {
    if (!live) {
      return (turns ?? []).map(
        (t) => ({ text: t.user, turn: t.index >= 0 ? t.index + 1 : undefined, earlier: t.index < 0, reply: t.replies[t.replies.length - 1], tools: t.tools, summary: t.summary, at: t.at, media: t.media }) as Msg,
      );
    }
    const out: Msg[] = [];
    for (const it of live.t.items) {
      if (it.kind === "history") {
        for (const t of (it as Item<"history">).fields.turns ?? []) out.push({ text: t.user, earlier: true, at: t.at });
      } else if (it.kind === "user_message") {
        const f = (it as Item<"user_message">).fields;
        if (!f.shell && !f.private) out.push({ text: f.text, turn: f.turn, at: f.at });
      }
    }
    return out;
  });
  // The messages it holds now (a rewind took some away): the count the head
  // says once the timeline is read, so the two agree.
  const sent = $derived(messages.filter((m) => m.text && !m.summary).length);
  const timelineRead = $derived(!!live || turns !== undefined);

  /** An open session's turns as its rows count them: your messages, the earlier ones in brief too. */
  function userTurns(x: Session): number {
    let n = 0;
    for (const it of x.t.items) {
      if (it.kind === "history") n += ((it as Item<"history">).fields.turns ?? []).length;
      else if (it.kind === "user_message" && !it.parent) {
        const f = (it as Item<"user_message">).fields;
        if (!f.shell && !f.private) n++;
      }
    }
    return n;
  }


  const words = $derived(
    query
      .trim()
      .toLowerCase()
      .split(/\s+/)
      .filter((w) => w.length > 1),
  );
  function marked(text: string): { t: string; hl: boolean }[] {
    if (!words.length) return [{ t: text, hl: false }];
    const re = new RegExp("(" + words.map((w) => w.replace(/[.*+?^${}()|[\]\\]/g, "\\$&")).join("|") + ")", "gi");
    return text.split(re).map((t) => ({ t, hl: words.includes(t.toLowerCase()) }));
  }

  async function open(r: Row | undefined = current) {
    if (!r) return;
    const open = liveFor(r);
    if (open && sessions?.get(open.id)) {
      sessions.activeId = open.id;
      navigate("conversation", { session: open.id });
      return;
    }
    try {
      const b = (backend ??= await getBackend());
      const info = await b.openSession({ folder: r.folder, conversation: r.path });
      if (sessions) sessions.activeId = info.id;
      navigate("conversation", { session: info.id });
    } catch (e) {
      toasts.show({ title: "Could not open it", body: String(e), level: "error" });
    }
  }

  async function newSession() {
    if (!folder) return;
    try {
      const b = (backend ??= await getBackend());
      const info = await b.openSession({ folder });
      if (sessions) sessions.activeId = info.id;
      navigate("conversation", { session: info.id });
    } catch (e) {
      toasts.show({ title: "Could not start a session", body: String(e), level: "error" });
    }
  }

  function startRename(r: Row) {
    renaming = r.path;
    newName = r.title;
  }

  async function saveRename(r: Row) {
    // Enter saves, and the field it unmounts then blurs: only the first
    // call names it (and Esc, which ends the rename first, saves nothing).
    if (renaming !== r.path) return;
    const title = newName.trim();
    renaming = undefined;
    if (!title || title === r.title) return;
    try {
      const b = (backend ??= await getBackend());
      await b.renameConversation(r.path, title);
      toasts.show({ title: `Named it “${firstLine(title, 60)}”`, level: "ok" });
      await load();
    } catch (e) {
      toasts.show({ title: "Could not rename it", body: String(e), level: "error" });
    }
  }

  function askDelete(r: Row) {
    if (r.session || liveFor(r)) {
      toasts.show({ title: "It is open in a session", body: "Close that session first; the open session cannot be deleted.", level: "warn" });
      return;
    }
    confirmDelete = r;
    queueMicrotask(() => delDlg?.showModal());
  }

  async function doDelete() {
    const r = confirmDelete;
    delDlg?.close();
    confirmDelete = undefined;
    if (!r) return;
    try {
      const b = (backend ??= await getBackend());
      await b.deleteConversation(r.path);
      if (chosen === r.path) chosen = undefined;
      toasts.show({ title: `Deleted “${firstLine(r.title, 60)}”`, level: "ok" });
      await load();
    } catch (e) {
      toasts.show({ title: "Could not delete it", body: String(e), level: "error" });
    }
  }

  async function forkOrRewind(kind: "rewind" | "fork", message?: string, turn?: number) {
    if (!current) return;
    if (live) {
      dialog = { kind, message, turn, session: live };
      return;
    }
    // Not open: open it, and once it is ready rewind or fork it there.
    const r = current;
    try {
      const b = (backend ??= await getBackend());
      const info = await b.openSession({ folder: r.folder, conversation: r.path });
      if (sessions) sessions.activeId = info.id;
      const s = await ready(info.id);
      if (s && !s.prompt) {
        dialog = { kind, message, turn, session: s };
        return;
      }
      navigate("conversation", { session: info.id });
      toasts.show({ title: s?.prompt ? "The session asks something first" : "Opened it", body: `Then ${kind === "fork" ? "fork" : "rewind"} it from the session's ⋯ menu.` });
    } catch (e) {
      toasts.show({ title: "Could not open it", body: String(e), level: "error" });
    }
  }

  /** The session once it is up and idle (or asks something), within 15 s. */
  async function ready(id: string): Promise<Session | undefined> {
    for (let i = 0; i < 150; i++) {
      const s = sessions?.get(id);
      if (s?.prompt || (s?.status && s.status.state === "idle")) return s;
      await new Promise((r) => setTimeout(r, 100));
    }
    return sessions?.get(id);
  }

  async function exportAs(how: "md" | "html") {
    exportPop?.hidePopover();
    if (!live) return;
    const ack = await runCommand(live, "export", how, toasts);
    if (ack) toasts.show({ title: how === "md" ? "Saved as Markdown in the project's folder" : "Saved as a web page in the project's folder", level: "ok" });
  }
  let exportPop: HTMLElement | undefined = $state();

  function move(d: number) {
    if (!rows.length) return;
    const i = Math.max(0, rows.findIndex((r) => r.path === current?.path));
    chosen = rows[(i + d + rows.length) % rows.length].path;
    queueMicrotask(() => listEl?.querySelector<HTMLElement>('[aria-selected="true"]')?.scrollIntoView({ block: "nearest" }));
  }

  function keys(e: KeyboardEvent) {
    const t = e.target as HTMLElement;
    if (e.ctrlKey || e.altKey || e.metaKey) return;
    if (t.closest("input, textarea, dialog")) {
      if (e.key === "Escape" && t.closest(".search") && query) {
        query = "";
        e.preventDefault();
      }
      return;
    }
    switch (e.key) {
      case "ArrowDown":
        move(1);
        break;
      case "ArrowUp":
        move(-1);
        break;
      case "Enter":
        if (t.closest("button, a")) return;
        void open();
        break;
      case "F2":
        if (current) startRename(current);
        break;
      case "Delete":
        if (current) askDelete(current);
        break;
      case "Escape":
        navigate("conversation");
        break;
      default:
        return;
    }
    e.preventDefault();
  }

  function focusOnMount(el: HTMLInputElement) {
    el.focus();
    el.select();
  }
</script>

<!-- svelte-ignore a11y_no_noninteractive_element_interactions -->
<div class={["kdp", "sv", vis.hidden && "kdp-paused"]} role="region" aria-label="Sessions" onkeydown={keys}>
  <header class="head">
    <button type="button" class="back" onclick={() => navigate("conversation")}><Icon name="chevron-left" size={16} />Conversation<kbd>Esc</kbd></button>
    <span class="sep" aria-hidden="true"></span>
    <h1 class="title">Sessions</h1>
    <label class="search">
      <Icon name="search" size={14} />
      <span class="kdp-sr">Search sessions</span>
      <input type="search" placeholder="Search sessions by name or words" bind:value={query} {@attach (el: HTMLInputElement) => el.focus({ preventScroll: true })} />
      {#if query}<button type="button" class="clear" aria-label="Clear the search" onclick={() => (query = "")}><Icon name="close" size={14} /></button>{/if}
    </label>
    <div class="kdp-seg" role="radiogroup" aria-label="Which sessions">
      <button type="button" role="radio" aria-checked={scope === "project"} onclick={() => (scope = "project")}>This project</button>
      <button type="button" role="radio" aria-checked={scope === "all"} onclick={() => (scope = "all")}>All projects</button>
    </div>
    <span class="grow"></span>
    <button type="button" class="kdp-btn primary" onclick={newSession} disabled={!folder}><Icon name="plus" size={16} />New session</button>
  </header>

  <div class="body">
    <nav class="list kdp-scroll" aria-label="Saved sessions" bind:this={listEl}>
      <p class="count" aria-live="polite">
        {#if loading && !rows.length}Reading the sessions…{:else if query.trim()}{plural(rows.length, "session")}{scope === "project" && folder ? " in " + baseName(folder) : ""} {rows.length === 1 ? "matches" : "match"} “{query.trim()}”{:else}{plural(rows.length, "session")}{scope === "project" && folder ? " in " + baseName(folder) : ""}{/if}
      </p>
      {#each groups as g (g.day)}
        <h2 class="kdp-caps day">{g.day}</h2>
        <div role="listbox" aria-label={g.day} tabindex="-1">
          {#each g.rows as r (r.path)}
            {const sel = $derived(r.path === current?.path)}
            {const rs = $derived(liveFor(r))}
            <div class={["row", sel && "sel"]}>
              {#if renaming === r.path}
                <form
                  class="rename"
                  onsubmit={(e) => {
                    e.preventDefault();
                    void saveRename(r);
                  }}
                >
                  <label class="kdp-sr" for="kdp-rename">Name</label>
                  <input
                    id="kdp-rename"
                    bind:value={newName}
                    {@attach focusOnMount}
                    maxlength="120"
                    onkeydown={(e) => {
                      if (e.key === "Escape") {
                        e.stopPropagation();
                        renaming = undefined;
                      }
                    }}
                    onblur={() => void saveRename(r)}
                  />
                </form>
              {:else}
                <button type="button" role="option" aria-selected={sel} class="pick" onclick={() => (chosen = r.path)} ondblclick={() => open(r)}>
                  {#if sel}<span class="kdp-pill" aria-hidden="true"></span>{/if}
                  <span class="rt">
                    <span class="rtitle">{#each marked(r.title) as m, i (i)}{#if m.hl}<mark>{m.t}</mark>{:else}{m.t}{/if}{/each}</span>
                    {#if rs?.status?.state === "working"}<Icon name="spinner" size={12} spin label="working" />{:else if needsYou(rs)}<span class="needs" role="img" aria-label="needs you"></span>{:else if rs || r.session}<span class="open">open</span>{/if}
                  </span>
                  <span class="rmeta kdp-num">{clockTime(r.updated || r.started)} · {plural(sel && timelineRead ? sent : rs ? userTurns(rs) : r.turns, "turn")}{r.files ? " · " + plural(r.files, "file") : ""}{r.fork ? " · fork" : ""}{scope === "all" ? " · " + r.project : ""}</span>
                  {#if r.match}<span class="rmatch">{#each marked(firstLine(r.match, 120)) as m, i (i)}{#if m.hl}<mark>{m.t}</mark>{:else}{m.t}{/if}{/each}</span>{/if}
                </button>
                <span class="acts">
                  <button type="button" class="kdp-btn icon small" aria-label={`Rename “${r.title}”`} title="Rename (F2)" onclick={() => startRename(r)}><Icon name="pen" size={14} /></button>
                  <button
                    type="button"
                    class="kdp-btn icon small"
                    aria-label={`Delete “${r.title}”`}
                    title={rs || r.session ? "It is open in a session: close it first" : "Delete (Del)"}
                    aria-disabled={rs || r.session ? "true" : undefined}
                    onclick={() => askDelete(r)}><Icon name="trash" size={14} /></button
                  >
                </span>
              {/if}
            </div>
          {/each}
        </div>
      {:else}
        {#if !loading}
          <p class="empty">{query.trim() ? "No session matches. The search looks at names and at everything said." : "No saved sessions here yet."}</p>
        {/if}
      {/each}
    </nav>

    <main class="detail kdp-scroll" aria-label="The session">
      {#if current}
        <div class="dhead">
          <h2 class="dtitle">{current.title}</h2>
          <p class="dmeta kdp-num">
            Started {dayTime(current.started)} · {plural(timelineRead ? sent : current.turns, "turn")}{current.files ? " · " + plural(current.files, "file") : ""}{current.fork ? " · a fork" : ""}{scope === "all" ? " · " + current.project : ""}{live ? " · open now" : ""}
          </p>
          <div class="dacts">
            <button type="button" class="kdp-btn primary" onclick={() => open()}><Icon name="external" size={14} />Open</button>
            <button type="button" class="kdp-btn" onclick={() => forkOrRewind("fork")} disabled={liveWorking}><Icon name="fork" size={14} />Fork…</button>
            <button type="button" class="kdp-btn exp" popovertarget="kdp-export" disabled={!live} title={live ? undefined : "Open it first"}><Icon name="export" size={14} />Export<Icon name="chevron-down" size={14} /></button>
            <div id="kdp-export" popover="auto" class="menu kdp-pop" role="menu" aria-label="Export" bind:this={exportPop}>
              <div class="kdp-caps mh">Export</div>
              <button type="button" role="menuitem" class="mi" onclick={() => exportAs("md")}><Icon name="file" size={16} /><span>As Markdown</span><span class="dim">.md</span></button>
              <button type="button" role="menuitem" class="mi" onclick={() => exportAs("html")}><Icon name="globe" size={16} /><span>As a web page</span><span class="dim">.html</span></button>
            </div>
            <button type="button" class="kdp-btn danger" onclick={() => askDelete(current)} aria-disabled={live || current.session ? "true" : undefined} title={live || current.session ? "It is open in a session: close it first" : undefined}><Icon name="trash" size={14} />Delete</button>
            {#if isActive && live}
              <span class="vsep" aria-hidden="true"></span>
              <button type="button" class="kdp-btn ghost" disabled={liveWorking} onclick={() => runCommand(live, "undo", undefined, toasts)}><Icon name="undo" size={14} />Undo last turn</button>
              <button type="button" class="kdp-btn ghost" disabled={liveWorking} onclick={() => runCommand(live, "redo", undefined, toasts)}><Icon name="redo" size={14} />Redo</button>
            {/if}
          </div>
        </div>

        {#if messages.length}
          <div class="mhead">
            <h3 class="kdp-caps" id="kdp-sv-msgs">Your messages</h3>
            <span class="kdp-meta">{sent} · oldest first</span>
          </div>
          <ol class="timeline" aria-labelledby="kdp-sv-msgs">
            {#each messages as m, i (i)}
              <li class={[m.summary && "after-summary"]}>
                <span class="when kdp-num" title={m.at ? dayTime(m.at) : undefined}>{m.at ? clockTime(m.at) : m.earlier ? "earlier" : m.turn ? "turn " + m.turn : ""}</span>
                <span class="mbody">
                  <span class="mtext">{m.text}</span>
                  {#if m.reply}<span class="mreply">{firstLine(m.reply, 160)}</span>{/if}
                  {#if m.summary}<span class="mmark">the turns before it were compacted into a summary</span>{/if}
                  {#each m.media ?? [] as md, k (k)}
                    <span class="mmedia">
                      <Icon name={md.kind === "song" ? "music" : "image"} size={12} />
                      <span class="mname" title={md.path}>{md.title || md.name}{md.kind === "song" && md.seconds ? " · " + minSec(md.seconds) : ""}</span>
                      <button type="button" class="kdp-btn ghost small" onclick={() => openFile(md.path, "default")}>Open</button>
                      <button type="button" class="kdp-btn ghost small" onclick={() => openFile(md.path, "reveal")}>Show in folder</button>
                    </span>
                  {/each}
                </span>
                <span class="macts">
                  <button type="button" class="kdp-btn ghost small" disabled={liveWorking || m.earlier} onclick={() => forkOrRewind("rewind", m.text, m.turn)}><Icon name="rewind" size={14} />Rewind to before</button>
                  <button type="button" class="kdp-btn ghost small" disabled={liveWorking || m.earlier} onclick={() => forkOrRewind("fork", m.text, m.turn)}><Icon name="fork" size={14} />Fork from here</button>
                </span>
              </li>
            {/each}
          </ol>
          {#if liveWorking}<p class="note">Kyro is working in it: rewind and fork wait until it stops.</p>{:else if !live}<p class="note">Rewinding or forking opens it in a session first.</p>{/if}
        {:else if live || turns}
          <p class="note">No messages in it yet.</p>
        {:else}
          <p class="note"><Icon name="spinner" size={14} spin /> Reading its messages…</p>
        {/if}
      {:else if !loading}
        <p class="note">Choose a session.</p>
      {/if}
    </main>
  </div>

  <footer class="keys" aria-label="Keys">
    <span><kbd>↑↓</kbd> choose</span>
    <span><kbd>Enter</kbd> opens</span>
    <span><kbd>F2</kbd> rename</span>
    <span><kbd>Del</kbd> delete</span>
    <span><kbd>Esc</kbd> back</span>
  </footer>

  {#if confirmDelete}
    <dialog bind:this={delDlg} class="confirm kdp-dialog-in" aria-labelledby="kdp-del-t" onclose={() => (confirmDelete = undefined)}>
      <h2 id="kdp-del-t">Delete “{firstLine(confirmDelete.title, 80)}”?</h2>
      <p>It cannot be opened again.</p>
      <div class="cacts">
        <button type="button" class="kdp-btn" onclick={() => delDlg?.close()}>Keep it</button>
        <button type="button" class="kdp-btn danger-solid" onclick={doDelete}>Delete it</button>
      </div>
    </dialog>
  {/if}

  {#if dialog}
    <RewindDialog
      session={dialog.session}
      kind={dialog.kind}
      message={dialog.message}
      turn={dialog.turn}
      {toasts}
      onclose={(ok) => {
        const id = dialog?.session.id;
        dialog = undefined;
        if (!ok) return;
        if (sessions && id) sessions.activeId = id;
        navigate("conversation", { session: id });
      }}
    />
  {/if}
  <ToastStack {toasts} />
</div>

<style>
  .sv {
    container-type: inline-size;
    position: relative;
    height: 100%;
    min-height: 0;
    display: flex;
    flex-direction: column;
    background: var(--p-bg);
  }
  .head {
    height: 56px;
    flex: none;
    display: flex;
    align-items: center;
    gap: 12px;
    padding: 0 16px 0 12px;
    border-bottom: 1px solid var(--p-line-soft);
    min-width: 0;
  }
  .back {
    height: 32px;
    padding: 0 8px;
    border: 0;
    border-radius: 8px;
    background: transparent;
    color: var(--p-text);
    font: 500 13px/1 var(--p-ui);
    display: inline-flex;
    align-items: center;
    gap: 6px;
    white-space: nowrap;
  }
  .back:hover {
    background: var(--p-s3);
  }
  .sep {
    width: 1px;
    height: 20px;
    background: var(--p-line-soft);
  }
  .title {
    margin: 0;
    font: 600 20px/26px var(--p-display);
  }
  .search {
    flex: 0 1 360px;
    min-width: 140px;
    height: 32px;
    display: flex;
    align-items: center;
    gap: 8px;
    padding: 0 6px 0 10px;
    border-radius: 8px;
    border: 1px solid var(--p-line-strong);
    background: var(--p-bg);
    color: var(--p-text-3);
  }
  .search:focus-within {
    border-color: var(--p-cyan);
  }
  .search input {
    flex: 1;
    min-width: 0;
    border: 0;
    outline: 0;
    background: transparent;
    color: var(--p-text);
    font: 400 13px var(--p-ui);
  }
  .search input::placeholder {
    color: var(--p-text-3);
  }
  .search input::-webkit-search-cancel-button {
    display: none;
  }
  .clear {
    border: 0;
    background: transparent;
    color: var(--p-text-3);
    width: 22px;
    height: 22px;
    border-radius: 6px;
    display: inline-flex;
    align-items: center;
    justify-content: center;
  }
  .clear:hover {
    background: var(--p-s3);
    color: var(--p-text);
  }
  .grow {
    flex: 1;
  }
  .body {
    flex: 1;
    min-height: 0;
    display: flex;
  }
  .list {
    width: 380px;
    flex: none;
    background: var(--p-s1);
    border-right: 1px solid var(--p-line-soft);
    padding: 12px 8px;
  }
  .count {
    margin: 0 8px 8px;
    font: 400 12.5px/18px var(--p-ui);
    color: var(--p-text-2);
  }
  .day {
    padding: 10px 8px 6px;
  }
  [role="listbox"] {
    display: flex;
    flex-direction: column;
    gap: 2px;
  }
  .row {
    position: relative;
    border-radius: 8px;
    content-visibility: auto;
    contain-intrinsic-size: auto 60px;
  }
  .row:hover {
    background: var(--p-s3);
  }
  .row.sel {
    background: var(--p-sel);
  }
  .pick {
    position: relative;
    width: 100%;
    display: flex;
    flex-direction: column;
    gap: 2px;
    padding: 8px 72px 8px 14px;
    border: 0;
    border-radius: 8px;
    background: transparent;
    text-align: left;
    color: var(--p-text);
  }
  .rt {
    display: flex;
    align-items: center;
    gap: 8px;
    min-width: 0;
  }
  .rtitle {
    font: 600 13px/18px var(--p-ui);
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
    min-width: 0;
  }
  .needs {
    width: 8px;
    height: 8px;
    border-radius: 50%;
    background: var(--p-warn);
    flex: none;
  }
  .open {
    font: 500 11px/16px var(--p-ui);
    color: var(--p-ok);
  }
  .rmeta {
    font: 400 12px/16px var(--p-ui);
    color: var(--p-text-3);
  }
  .rmatch {
    font: 400 12px/16px var(--p-ui);
    color: var(--p-text-2);
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  /* The find bar's highlight (an amber wash), which reads on the selected
     row's fill in both themes; the info fill was the selection's colour in
     the light theme. */
  mark {
    background: color-mix(in srgb, var(--warn, #f5b547) 45%, transparent);
    color: var(--p-text);
    font-weight: 600;
    border-radius: 2px;
  }
  .acts {
    position: absolute;
    right: 6px;
    top: 8px;
    display: flex;
    gap: 2px;
    opacity: 0;
    transition: opacity 120ms;
  }
  .row:hover .acts,
  .row.sel .acts,
  .row:focus-within .acts {
    opacity: 1;
  }
  .rename {
    padding: 6px 8px;
  }
  .rename input {
    width: 100%;
    height: 32px;
    padding: 0 10px;
    border-radius: 8px;
    border: 1px solid var(--p-cyan);
    background: var(--p-bg);
    color: var(--p-text);
    font: 600 13px var(--p-ui);
  }
  .empty,
  .note {
    margin: 8px;
    font: 400 13px/20px var(--p-ui);
    color: var(--p-text-3);
  }
  .detail {
    flex: 1;
    min-width: 0;
    padding: 24px 32px 32px;
    display: flex;
    flex-direction: column;
    gap: 16px;
  }
  .dhead {
    display: flex;
    flex-direction: column;
    gap: 6px;
  }
  .dtitle {
    margin: 0;
    font: 600 20px/26px var(--p-display);
    color: var(--p-text);
  }
  .dmeta {
    margin: 0;
    font: 400 13px/18px var(--p-ui);
    color: var(--p-text-2);
  }
  .dacts {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 8px;
    margin-top: 8px;
  }
  .vsep {
    width: 1px;
    height: 20px;
    background: var(--p-line-soft);
    margin: 0 4px;
  }
  .exp {
    anchor-name: --kdp-export;
  }
  .menu {
    position: fixed;
    position-anchor: --kdp-export;
    inset: auto;
    top: anchor(bottom);
    left: anchor(left);
    margin: 4px 0 0;
    min-width: 220px;
    background: var(--p-s2);
    color: var(--p-text);
    border: 1px solid var(--p-line);
    border-radius: 12px;
    box-shadow: var(--p-shadow-pop);
    padding: 6px;
    flex-direction: column;
    gap: 1px;
  }
  .menu:popover-open {
    display: flex;
  }
  .mh {
    padding: 8px 10px 4px;
  }
  .mi {
    display: flex;
    align-items: center;
    gap: 10px;
    height: 32px;
    padding: 0 10px;
    border: 0;
    border-radius: 7px;
    background: transparent;
    color: var(--p-text);
    font: 400 13px/1 var(--p-ui);
    text-align: left;
  }
  .mi span:nth-child(2) {
    flex: 1;
  }
  .mi:hover {
    background: var(--p-s3);
  }
  .dim {
    color: var(--p-text-3);
    font-size: 12px;
  }
  .mhead {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 4px 10px;
    margin-bottom: -8px;
  }
  .timeline {
    list-style: none;
    margin: 0;
    padding: 0;
    border: 1px solid var(--p-line-soft);
    border-radius: 10px;
    background: var(--p-s2);
    overflow: hidden;
    max-width: 920px;
    /* its full height: the detail column scrolls, never a list cut off at its foot */
    flex-shrink: 0;
  }
  .timeline li {
    display: grid;
    grid-template-columns: 48px minmax(0, 1fr) auto;
    gap: 14px;
    align-items: start;
    padding: 12px 12px 12px 16px;
    content-visibility: auto;
    contain-intrinsic-size: auto 64px;
  }
  .timeline li + li {
    border-top: 1px solid var(--p-line-soft);
  }
  .when {
    font: 400 12px/20px var(--p-mono);
    color: var(--p-text-3);
    font-variant-numeric: tabular-nums;
    white-space: nowrap;
  }
  .mbody {
    display: flex;
    flex-direction: column;
    gap: 2px;
    min-width: 0;
  }
  .mreply,
  .mmark {
    font: 400 12.5px/18px var(--p-ui);
    color: var(--p-text-3);
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .mmedia {
    display: flex;
    align-items: center;
    gap: 6px;
    min-width: 0;
    font: 400 12.5px/18px var(--p-ui);
    color: var(--p-text-2);
  }
  .mname {
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .note :global(.kdp-icon) {
    display: inline-block;
    vertical-align: -2px;
  }
  .mtext {
    font: 400 13.5px/20px var(--p-ui);
    color: var(--p-text);
    display: -webkit-box;
    -webkit-line-clamp: 2;
    line-clamp: 2;
    -webkit-box-orient: vertical;
    overflow: hidden;
  }
  .macts {
    display: flex;
    gap: 2px;
  }
  .keys {
    height: 28px;
    flex: none;
    display: flex;
    align-items: center;
    gap: 16px;
    padding: 0 16px;
    border-top: 1px solid var(--p-line-soft);
    font: 400 12px/1 var(--p-ui);
    color: var(--p-text-3);
    overflow: hidden;
    white-space: nowrap;
  }
  .keys span {
    display: inline-flex;
    align-items: center;
    gap: 6px;
  }
  .confirm {
    width: min(480px, calc(100vw - 32px));
    padding: 24px;
    border: 1px solid var(--p-line);
    border-radius: 16px;
    background: var(--p-s2);
    color: var(--p-text);
    box-shadow: var(--p-shadow-dialog);
    margin-top: 120px;
  }
  .confirm::backdrop {
    background: var(--p-scrim, rgba(3, 7, 16, 0.62));
  }
  .confirm h2 {
    margin: 0 0 8px;
    font: 600 17px/22px var(--p-ui);
  }
  .confirm p {
    margin: 0 0 16px;
    font: 400 14px/22px var(--p-ui);
    color: var(--p-text-2);
  }
  .cacts {
    display: flex;
    justify-content: flex-end;
    gap: 8px;
  }
  @container (max-width: 1000px) {
    .list {
      width: 300px;
    }
    .timeline li {
      grid-template-columns: minmax(0, 1fr);
      gap: 6px;
    }
    .when {
      display: none;
    }
  }
  @container (max-width: 760px) {
    .head {
      flex-wrap: wrap;
      height: auto;
      padding: 8px 12px;
    }
    .body {
      flex-direction: column;
    }
    .list {
      width: auto;
      max-height: 45%;
      border-right: 0;
      border-bottom: 1px solid var(--p-line-soft);
    }
  }
</style>
