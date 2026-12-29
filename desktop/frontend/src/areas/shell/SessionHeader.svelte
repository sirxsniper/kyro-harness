<script lang="ts">
  // The session header (design spec 5e): the title (renamed in place with
  // a double click or F2, as /name), branch, folder, the host and remote
  // chips, Undo and Redo, Changes and Work with their counts, the right
  // panel's toggle and the ⋯ menu.
  import { Button, Chip, Icon, Menu, tooltip, type MenuItem } from "../../lib/ui";
  import type { Session } from "../../lib/session/store.svelte";
  import { getApp } from "./app.svelte";
  import { openPalette, redo, toggleRight, undo } from "./actions";

  let { session }: { session: Session } = $props();
  const app = getApp();

  const st = $derived(session.status);
  const desk = $derived(session.t.state.desktop);
  const title = $derived(app.title(session));
  const branch = $derived(desk?.git?.branch || st?.branch || "");
  const folder = $derived(session.info.folder || st?.folder || "");
  const changed = $derived(desk?.changed?.length ?? 0);
  // what is at work, counted as the work view's "N running" counts it:
  // agents and jobs running, the workflow while it runs, the task list
  // while it has items to do, and a bench running beside the conversation
  const running = $derived.by(() => {
    let n = desk?.bench && !desk.bench.ended_at ? 1 : 0;
    let list = false;
    let flow = false;
    const items = session.t.items;
    for (let i = items.length - 1; i >= 0; i--) {
      const it = items[i];
      const f = it.fields as { state?: string; items?: { status?: string }[] };
      if ((it.kind === "agent" || it.kind === "job") && f.state === "running") n++;
      else if (it.kind === "todo" && !list) {
        list = true;
        if ((f.items ?? []).some((t) => t.status !== "completed" && t.status !== "cancelled")) n++;
      } else if (it.kind === "workflow" && !flow) {
        flow = true;
        if (f.state === "running") n++;
      }
    }
    return n;
  });
  const ended = $derived(session.info.state === "ended");
  const remote = $derived(desk?.remote && desk.remote.state !== "ended" ? desk.remote : undefined);
  let undone = $state(false);

  let editing = $state(false);
  let draft = $state("");
  let input = $state<HTMLInputElement>();
  let moreBtn = $state<HTMLButtonElement>();
  let more = $state(false);

  $effect(() => {
    if (app.ui.rename === session.id) {
      app.ui.rename = "";
      startRename();
    }
  });

  function startRename() {
    if (ended) return;
    draft = title === "New session" ? "" : title;
    editing = true;
    queueMicrotask(() => input?.select());
  }

  // Enter, then the blur of the field it takes away: one rename (the
  // second call found the old title still there and sent /name again); Esc
  // then the blur: none
  async function rename() {
    if (!editing) return;
    editing = false;
    const t = draft.trim();
    if (!t || t === title) return;
    await app.run("name", t, session);
  }

  function doUndo() {
    undone = true;
    undo();
  }

  const items = $derived<MenuItem[]>([
    { label: "Rename", icon: "pen", kbd: "F2", run: startRename },
    { label: "Fork…", icon: "fork", run: () => app.run("fork", "", session) },
    { label: "Rewind…", icon: "rewind", kbd: "Escape Escape", run: () => app.run("rewind", "", session) },
    { label: "Search in this conversation", icon: "search", kbd: "Ctrl+F", run: () => (app.ui.find = true) },
    { label: "Copy the last reply", icon: "copy", kbd: "Ctrl+Shift+C", run: () => app.copyFrom("", session) },
    { label: "Copy the code of the last reply", icon: "code", run: () => app.copyFrom("code", session) },
    { separator: true },
    { label: "Export as Markdown", icon: "export", hint: ".md", run: () => app.run("export", "md", session) },
    { label: "Export as a web page", icon: "export", hint: ".html", run: () => app.run("export", "html", session) },
    { separator: true },
    { label: "Share to your phone (remote control)…", icon: "qr", run: () => app.run("remote-control", "", session) },
    { label: "Run on another machine (host)…", icon: "host", run: () => openPalette("commands") },
    { label: "Move to a worktree…", icon: "worktree", run: () => app.run("worktree", "", session) },
    { label: "Save a bug report", icon: "bench", run: () => app.run("debug", "", session) },
    { separator: true },
    { label: "Close the session", icon: "close", run: () => app.closeSession(session.id) },
  ]);
</script>

<div class="header">
  <div class="who">
    {#if editing}
      <label class="rename">
        <span class="sr-only">Session name</span>
        <input
          bind:this={input}
          bind:value={draft}
          maxlength="120"
          onkeydown={(e) => {
            if (e.key === "Enter") rename();
            else if (e.key === "Escape") {
              e.stopPropagation();
              editing = false;
            }
          }}
          onblur={rename} />
      </label>
    {:else}
      <!-- a right-click: the session's ⋯ menu -->
      <h1 ondblclick={startRename} oncontextmenu={(e) => { e.preventDefault(); more = true; }} title={title}>{title}</h1>
    {/if}
    <div class="meta">
      {#if branch}<span class="branch"><Icon name="branch" size={12} />{branch}</span>{/if}
      {#if folder}
        <button type="button" class="folder" {@attach tooltip("Open the folder")} onclick={() => app.openPath(folder, "default")}>{folder}</button>
      {/if}
      {#if st?.host}<Chip kind="warn" icon="host">{st.host}</Chip>{/if}
      {#if remote}
        <Chip kind={remote.state === "connected" ? "info" : "warn"} icon="remote" onclick={() => app.run("remote-control", "status", session)}>
          {remote.state === "connected" ? `${remote.viewers ?? 0} watching` : remote.state === "retrying" ? "not connected" : "connecting…"}
        </Chip>
      {/if}
      {#if ended}<Chip kind="muted">ended</Chip>{/if}
    </div>
  </div>
  <div class="right">
    <Button variant="icon" icon="undo" label="Undo last turn" disabled={ended} onclick={doUndo} />
    <Button variant="icon" icon="redo" label="Redo" disabled={ended || !undone} onclick={redo} />
    <span class="vsep"></span>
    <Button size="sm" icon="changes" count={changed || undefined} pressed={app.ui.view === "changes"} onclick={() => app.openView("changes")}>Changes</Button>
    <Button size="sm" icon="workflow" count={running || undefined} pressed={app.ui.view === "work"} onclick={() => app.openView("work")}>Work</Button>
    <Button
      variant="icon"
      icon="sidebar-right"
      label={app.prefs.rightPanel ? "Hide the right panel" : "Show the right panel"}
      pressed={app.width < 1280 ? app.ui.drawer : app.prefs.rightPanel}
      onclick={() => toggleRight()} />
    <button type="button" class="more" aria-label="More" aria-haspopup="menu" aria-expanded={more} bind:this={moreBtn} onclick={() => (more = !more)}>
      <Icon name="more" size={18} />
    </button>
  </div>
</div>
<Menu bind:open={more} anchor={moreBtn} {items} label="More for this session" placement="bottom-end" width="300px" />

<style>
  .header {
    height: 48px;
    flex: none;
    display: flex;
    align-items: center;
    gap: 10px;
    padding: 0 12px 0 24px;
    border-bottom: 1px solid var(--line-soft);
    min-width: 0;
  }
  .who {
    flex: 1 1 auto;
    min-width: 0;
    display: flex;
    flex-direction: column;
    justify-content: center;
    gap: 1px;
  }
  h1 {
    font: 600 15px/20px var(--font);
    color: var(--text);
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
    min-width: 0;
    cursor: default;
  }
  .rename input {
    width: min(420px, 100%);
    height: 24px;
    padding: 0 6px;
    border-radius: 6px;
    border: 1px solid var(--cyan);
    background: var(--bg);
    color: var(--text);
    font: 600 15px var(--font);
    outline: 0;
  }
  .meta {
    display: flex;
    align-items: center;
    gap: 8px;
    min-width: 0;
    height: 16px;
    /* a narrow window: the line gives way, never over Undo and Redo */
    overflow: hidden;
  }
  .meta :global(.kd-chip) {
    height: 16px;
    line-height: 16px;
    font-size: 10.5px;
  }
  .branch {
    display: inline-flex;
    align-items: center;
    gap: 4px;
    font: 400 12px/16px var(--mono);
    color: var(--text-2);
    white-space: nowrap;
    flex: 0 1 auto;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .folder {
    font: 400 12px/16px var(--mono);
    color: var(--text-3);
    border: 0;
    background: transparent;
    padding: 0;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
    min-width: 0;
    flex: 0 1 auto;
  }
  .folder:hover {
    color: var(--text-2);
    text-decoration: underline;
  }
  .right {
    margin-left: auto;
    display: flex;
    align-items: center;
    gap: 4px;
    flex: none;
  }
  .vsep {
    width: 1px;
    height: 20px;
    background: var(--line-soft);
    margin: 0 4px;
  }
  .more {
    width: 32px;
    height: 32px;
    border: 0;
    border-radius: 8px;
    background: transparent;
    color: var(--text-2);
    display: inline-flex;
    align-items: center;
    justify-content: center;
  }
  .more:hover,
  .more[aria-expanded="true"] {
    background: var(--surface-3);
    color: var(--text);
  }
</style>
