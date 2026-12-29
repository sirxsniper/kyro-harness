<script lang="ts">
  // The rail (design spec 5d): the wordmark, New session, the sessions
  // search, the projects with their sessions (the live ones first, then
  // the saved), "All sessions", and the server row with Settings. Below
  // 1100 px it is a 56 px icon rail.
  import { Button, Icon, Kbd, Menu, Spinner, Tile, Wordmark, ago, tooltip, type MenuItem } from "../../lib/ui";
  import type { Conversation, Project } from "../../lib/contract";
  import type { Session } from "../../lib/session/store.svelte";
  import { openBackgroundTask } from "../prompts";
  import { getApp } from "./app.svelte";
  import { toggleSidebar } from "./actions";
  import { crashWords, mark, sameFolder, sessionName, working } from "./session";
  import { focusBox } from "../composer/draft.svelte";

  let { compact = false }: { compact?: boolean } = $props();
  const app = getApp();

  let query = $state("");
  let open = $state<Record<string, boolean>>({});
  let menu = $state<{ items: MenuItem[]; anchor: HTMLElement | null; label: string } | undefined>();
  let menuOpen = $state(false);
  let splitBtn = $state<HTMLButtonElement>();

  const active = $derived(app.active);
  const shownWorking = $derived(working(active));
  let play = $state<"" | "open" | "wave">("");
  let wasWorking = false;

  // The opening plays once when the window starts; the wave when the shown
  // session's turn ends.
  $effect(() => {
    if (!app.ui.opened && app.booted) play = "open";
  });
  $effect(() => {
    const w = shownWorking;
    if (wasWorking && !w && !play) play = "wave";
    wasWorking = w;
  });

  interface Row {
    key: string;
    title: string;
    session?: Session;
    conversation?: Conversation;
    when?: number;
  }

  interface Group {
    project: Project;
    rows: Row[];
    working: number;
  }

  const groups = $derived.by((): Group[] => {
    const q = query.trim().toLowerCase();
    const list: Group[] = [];
    const seen = new Set<string>();
    const projects = [...app.projects].sort((a, b) => Number(b.pinned) - Number(a.pinned) || b.lastOpened - a.lastOpened);
    // A running session of a folder the list does not have yet still shows
    // (an ended one of a folder taken off the list does not bring it back).
    for (const s of app.sessions.list) {
      const f = s.info.folder || s.hello?.root || "";
      if (f && !ended(s) && !projects.some((p) => sameFolder(p.folder, f))) {
        projects.unshift({ folder: f, name: app.projectName(s), pinned: false, lastOpened: s.info.started, missing: false, trusted: true, recent: [], live: [s.id] });
      }
    }
    for (const p of projects) {
      const rows: Row[] = [];
      for (const s of app.sessions.list) {
        if (!sameFolder(s.info.folder || s.hello?.root, p.folder)) continue;
        seen.add(s.id);
        for (const c of [s.info.conversation, s.t.state.desktop?.conversation, app.openedFrom[s.id]]) if (c) seen.add(c.toLowerCase());
        // a fork says so, as its saved conversation does ("… (fork)"), so it
        // is not a second row of the same words as the session it came from
        const conv = s.t.state.desktop?.conversation || s.info.conversation;
        const saved = conv ? (p.recent ?? []).find((c) => c.path.toLowerCase() === conv.toLowerCase()) : undefined;
        const title = app.title(s);
        rows.push({ key: s.id, title: saved?.fork && !saved.named && !/\(fork\)$/.test(title) ? title + " (fork)" : title, session: s, when: s.info.started });
      }
      for (const c of p.recent ?? []) {
        if (c.session && app.sessions.get(c.session)) continue;
        if (seen.has(c.path.toLowerCase()) || seen.has(c.id.toLowerCase())) continue;
        rows.push({ key: c.path, title: sessionName(c.title) || "New session", conversation: c, when: c.updated });
      }
      const filtered = q ? rows.filter((r) => r.title.toLowerCase().includes(q)) : rows;
      if (q && !filtered.length && !p.name.toLowerCase().includes(q)) continue;
      list.push({ project: p, rows: filtered, working: rows.filter((r) => working(r.session)).length });
    }
    return list;
  });

  function expanded(g: Group): boolean {
    if (query) return true;
    const v = open[g.project.folder];
    if (v !== undefined) return v;
    return g.rows.some((r) => r.session && r.session.id === app.sessions.activeId) || g === groups[0];
  }

  function ended(s: Session): boolean {
    return s.info.state === "ended" || !!s.bye;
  }

  /** A row's click: a running session is shown; one that ended as it was
   * asked to (idle, its trust question's no) opens again with its
   * conversation (ARCHITECTURE 2: "reopened on a click"); a crash is shown
   * first, with why in its bar and "Open it again". The chat's keys go to
   * the chat picked (Page Up, Home, Ctrl ↑): the row lets the focus go and
   * the message box takes it (an ended one's cannot; the keys work from
   * nowhere too), also when the row was the one on screen already. */
  function pick(r: Row, g: Group, e?: MouseEvent) {
    const s = r.session;
    if (s && ended(s) && !crashWords(s.info.why)) void app.reopen(s);
    else if (s) app.show(s.id);
    else if (r.conversation) void app.openConversation(g.project.folder, r.conversation.path, r.conversation.session);
    (e?.currentTarget as HTMLElement | null | undefined)?.blur();
    focusBox.n += 1;
  }

  function showMenu(e: MouseEvent, label: string, items: MenuItem[]) {
    e.stopPropagation();
    menu = { items, anchor: e.currentTarget as HTMLElement, label };
    menuOpen = true;
  }

  /** A right-click on a row: its ⋯ menu, under the row (the window has no menu of its own there). */
  function context(e: MouseEvent, label: string, items: MenuItem[]) {
    e.preventDefault();
    showMenu(e, label, items);
  }

  function rowMenu(r: Row, g: Group): MenuItem[] {
    const s = r.session;
    const items: MenuItem[] = [];
    if (s && ended(s)) {
      // its core is gone: what it can do is open again or leave the list
      items.push(
        { label: "Open it again", icon: "chevron-right", run: () => app.reopen(s) },
        { separator: true },
        { label: "Remove from the list", icon: "close", run: () => app.closeSession(s.id) },
      );
    } else if (s) {
      items.push(
        { label: "Rename", icon: "pen", kbd: "F2", run: () => { app.show(s.id); app.ui.rename = s.id; } },
        { label: "Fork…", icon: "fork", run: () => { app.show(s.id); void app.run("fork"); } },
        { label: "Export as Markdown", icon: "export", hint: ".md", run: () => app.run("export", "md", s) },
        { label: "Export as a web page", icon: "export", hint: ".html", run: () => app.run("export", "html", s) },
        { label: "Move to a worktree…", icon: "worktree", run: () => { app.show(s.id); void app.run("worktree"); } },
        { separator: true },
        { label: "Close the session", icon: "close", run: () => app.closeSession(s.id) },
      );
    } else if (r.conversation) {
      const c = r.conversation;
      items.push(
        { label: "Open", icon: "chevron-right", run: () => pick(r, g) },
        { label: "Rename…", icon: "pen", run: () => app.openView("sessions", { session: c.path }) },
        { separator: true },
        {
          label: "Delete…",
          icon: "trash",
          danger: true,
          run: async () => {
            const a = await app.ask({
              title: `Delete “${c.title}”?`,
              body: "It cannot be opened again.",
              buttons: [
                { id: "keep", label: "Keep it", variant: "secondary" },
                { id: "delete", label: "Delete it", variant: "danger-solid" },
              ],
              cancel: "keep",
            });
            if (a !== "delete") return;
            try {
              await app.backend.deleteConversation(c.path);
              void app.loadProjects();
            } catch (err) {
              app.toast({ level: "error", title: "It was not deleted", body: String(err) });
            }
          },
        },
      );
    }
    return items;
  }

  function projectMenu(g: Group): MenuItem[] {
    const p = g.project;
    return [
      { label: "New session here", icon: "plus", run: () => app.newSession(p.folder) },
      { label: "Open the folder", icon: "folder", run: () => app.openPath(p.folder, "default") },
      { label: "Write KYRO.md (/init)", icon: "book", run: async () => { await app.newSession(p.folder); void app.run("init"); } },
      { label: p.pinned ? "Unpin" : "Pin to the top", icon: "flag", run: () => app.backend.pinProject(p.folder, !p.pinned).then(() => app.loadProjects()) },
      { separator: true },
      { label: "Remove from the list", icon: "close", run: () => app.backend.forgetProject(p.folder).then(() => app.loadProjects()) },
    ];
  }

  const newItems: MenuItem[] = [
    { label: "New session", icon: "plus", kbd: "Ctrl+N", run: () => app.newSession() },
    { label: "New session in a worktree…", icon: "worktree", run: () => app.backend.openSession({ folder: app.folder, worktree: "auto" }).then((i) => app.show(i.id)) },
    { label: "Run a task in the background…", icon: "agent", run: () => openBackgroundTask(app.folder) },
    { label: "Open a folder…", icon: "folder", kbd: app.keys("openFolder"), run: () => app.openFolder() },
    { label: "New window", icon: "window", kbd: "Ctrl+Shift+N", run: () => app.backend.window("new") },
  ];

  const server = $derived(active?.status);
  // a session on screen whose core has not said its state yet is starting
  const starting = $derived(!!active && !server && active.info.state !== "ended");
  const serverName = $derived(
    server?.provider || (server?.state === "no_model" ? "No model chosen" : server ? "Model server" : starting ? "Starting…" : "No session"),
  );
  const serverLine = $derived(
    !server
      ? starting
        ? "the session is starting"
        : "Open a folder to start"
      : server.state === "connecting"
        ? "connecting…"
        : server.state === "no_model"
          ? "choose a model in Options"
          : [server.model_name, "connected"].filter(Boolean).join(" · "),
  );
  // the avatar's letters are the server's own name's; the placeholders
  // ("No model chosen", "Starting…", "No session") get the tile instead
  const initials = $derived(
    server?.provider
      ? server.provider
          .split(/[\s._-]+/)
          .filter(Boolean)
          .map((w) => w[0])
          .join("")
          .slice(0, 2)
          .toUpperCase()
      : "",
  );
</script>

{#if compact}
  <nav class="rail compact" aria-label="Projects and sessions">
    <div class="ctop"><Tile size={28} label="Kyro Desktop" /></div>
    <Button variant="icon" icon="plus" label="New session" onclick={() => app.newSession()} />
    <Button variant="icon" icon="search" label="All sessions" onclick={() => app.openView("sessions")} />
    <div class="dots">
      {#each groups as g (g.project.folder)}
        <button type="button" class="pdot" aria-label={g.project.name} {@attach tooltip(g.project.name)} onclick={(e) => (g.rows[0] ? pick(g.rows[0], g, e) : app.newSession(g.project.folder))}>
          {g.project.name.slice(0, 1).toUpperCase()}
          {#if g.working}<span class="wdot" aria-label="working"></span>{/if}
        </button>
      {/each}
    </div>
    <Button variant="icon" icon="settings" label="Settings" onclick={() => app.openView("settings")} />
  </nav>
{:else}
  <nav class="rail" aria-label="Projects and sessions">
    <div class="head">
      <Wordmark height={16} {play} working={shownWorking && !play} onplayed={() => { play = ""; app.ui.opened = true; }} />
      <span class="ver">{app.info?.version ? "v" + app.info.version.replace(/^v/, "") : ""}</span>
      <Button variant="icon" size="sm" icon="sidebar-left" iconSize={16} label="Hide the sessions" class="hide" onclick={toggleSidebar} />
    </div>
    <div class="tools">
      <div class="split">
        <button type="button" class="main" onclick={() => app.newSession()}>
          <Icon name="plus" size={16} /><span>New session</span><Kbd keys={app.keys("newSession")} />
        </button>
        <button type="button" class="more" aria-label="More ways to start" aria-haspopup="menu" bind:this={splitBtn} onclick={(e) => showMenu(e, "New session", newItems)}>
          <Icon name="chevron-down" size={14} />
        </button>
      </div>
      <label class="search">
        <Icon name="search" size={14} />
        <span class="sr-only">Search sessions</span>
        <input type="search" placeholder="Search sessions" bind:value={query} onkeydown={(e) => e.key === "Escape" && (query = "")} />
        <Kbd keys={app.keys("sessions")} />
      </label>
    </div>
    <div class="list">
      <div class="sh">
        <h3 class="caption">Projects</h3>
        <Button variant="icon" size="sm" icon="plus" iconSize={14} label="Open a folder" onclick={() => app.openFolder()} />
      </div>
      {#each groups as g (g.project.folder)}
        {@render project(g)}
      {/each}
      {#if !groups.length}
        <p class="empty">{query ? "No session matches." : "No project yet. Open a folder to start."}</p>
      {/if}
      <button type="button" class="all" onclick={() => app.openView("sessions")}>
        <Icon name="history" size={14} /><span>All sessions</span><Kbd keys={app.keys("sessions")} />
      </button>
    </div>
    <div class="account">
      {#if initials}<span class="avatar" aria-hidden="true">{initials}</span>{:else}<span class="avatar tile" aria-hidden="true"><Tile size={28} /></span>{/if}
      <div class="who">
        <div class="n" title={serverName}>{serverName}</div>
        <div class="l" title={serverLine}>
          <span class={["sdot", server?.state === "no_model" ? "warn" : server?.state === "connecting" || starting ? "muted" : server ? "ok" : "muted"]}></span><span class="txt">{serverLine}</span>
        </div>
      </div>
      <button type="button" class="gear" aria-label={app.update?.available ? "Settings · an update is ready" : "Settings"} onclick={() => app.openView("settings")}>
        <Icon name="settings" size={18} />
        {#if app.update?.available}<span class="udot"></span>{/if}
      </button>
    </div>
  </nav>
{/if}
{#if menu}
  <Menu bind:open={menuOpen} anchor={menu.anchor} items={menu.items} label={menu.label} placement="bottom-start" />
{/if}

{#snippet project(g: Group)}
  {const isOpen = $derived(expanded(g))}
  <div class="prow">
    <!-- a right-click opens the row's ⋯ menu where the row is -->
    <button type="button" class="project" aria-expanded={isOpen} onclick={() => (open[g.project.folder] = !isOpen)} oncontextmenu={(e) => context(e, g.project.name, projectMenu(g))}>
      <Icon name={isOpen ? "chevron-down" : "chevron-right"} size={12} />
      <Icon name="folder" size={14} />
      <span class="pname" title={g.project.folder}>{g.project.name}</span>
      {#if g.working && !isOpen}<span class="wdot" aria-label="{g.working} working"></span>{/if}
      <span class="count tnum">{g.rows.length || ""}</span>
    </button>
    <button type="button" class="rmore" aria-label="More for {g.project.name}" onclick={(e) => showMenu(e, g.project.name, projectMenu(g))}><Icon name="more" size={14} /></button>
  </div>
  {#if isOpen}
    {#each g.rows as r (r.key)}
      {const m = $derived(mark(r.session))}
      {const sel = $derived(!!r.session && r.session.id === app.sessions.activeId)}
      <div class={["srow", { sel }]}>
        <button type="button" class="session" aria-current={sel ? "page" : undefined} onclick={(e) => pick(r, g, e)} ondblclick={() => r.session && (app.ui.rename = r.session.id)} oncontextmenu={(e) => context(e, r.title, rowMenu(r, g))}>
          {#if sel}<span class="pill" aria-hidden="true"></span>{/if}
          <span class="stitle">{r.title}</span>
          <span class="smark">
            {#if m === "working"}<Spinner size={12} label="working" />
            {:else if m === "needs"}<span class="ndot" aria-label="needs you"></span>
            {:else if m === "done"}<span class="ok" aria-label="done, not seen yet"><Icon name="check" size={12} /></span>
            {:else if m === "ended"}<span class="when">ended</span>
            {:else}<span class="when tnum">{sel ? "now" : ago(r.when)}</span>{/if}
          </span>
        </button>
        <button type="button" class="rmore" aria-label="More for {r.title}" onclick={(e) => showMenu(e, r.title, rowMenu(r, g))}><Icon name="more" size={14} /></button>
      </div>
    {/each}
  {/if}
{/snippet}

<style>
  .rail {
    height: 100%;
    min-width: 0;
    overflow: hidden;
    background: var(--surface-1);
    border-right: 1px solid var(--line-soft);
    display: flex;
    flex-direction: column;
  }
  .head {
    height: 52px;
    flex: none;
    display: flex;
    align-items: center;
    gap: 8px;
    padding: 0 10px 0 16px;
  }
  .ver {
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
    min-width: 0;
    font: 400 11px var(--font);
    color: var(--text-3);
    margin-left: 2px;
    align-self: center;
    padding-top: 3px;
  }
  .head :global(.hide) {
    margin-left: auto;
  }
  .tools {
    padding: 0 12px;
    display: flex;
    flex-direction: column;
    gap: 8px;
  }
  .split {
    display: flex;
    height: 36px;
  }
  .split button {
    border: 1px solid var(--line);
    background: var(--surface-3);
    color: var(--text);
    display: flex;
    align-items: center;
  }
  .split button:hover {
    background: var(--surface-3-hover);
  }
  .main {
    flex: 1;
    min-width: 0;
    gap: 8px;
    padding: 0 8px 0 12px;
    border-radius: 8px 0 0 8px;
    font: 600 13px var(--font);
  }
  .main span {
    flex: 1;
    text-align: left;
  }
  .more {
    width: 28px;
    justify-content: center;
    border-left: 0 !important;
    border-radius: 0 8px 8px 0;
    box-shadow: inset 1px 0 0 var(--line);
  }
  .search {
    display: flex;
    align-items: center;
    gap: 8px;
    height: 32px;
    padding: 0 6px 0 10px;
    border-radius: 8px;
    background: var(--bg);
    border: 1px solid var(--line-soft);
    color: var(--text-3);
  }
  .search:focus-within {
    border-color: var(--cyan);
  }
  .search input {
    flex: 1;
    min-width: 0;
    border: 0;
    outline: 0;
    background: transparent;
    color: var(--text);
    font: 400 13px var(--font);
  }
  .search input::-webkit-search-cancel-button {
    display: none;
  }
  .list {
    flex: 1;
    min-height: 0;
    overflow: auto;
    padding: 14px 8px 8px;
    display: flex;
    flex-direction: column;
    gap: 2px;
  }
  .sh {
    display: flex;
    align-items: center;
    gap: 8px;
    padding: 0 0 6px 8px;
  }
  .sh :global(button) {
    margin-left: auto;
  }
  .prow,
  .srow {
    position: relative;
    display: flex;
    align-items: center;
  }
  .project {
    flex: 1;
    min-width: 0;
    display: flex;
    align-items: center;
    gap: 8px;
    height: 30px;
    padding: 0 8px;
    border: 0;
    border-radius: 7px;
    background: transparent;
    color: var(--text);
    font: 600 13px var(--font);
    text-align: left;
  }
  .project :global(svg) {
    color: var(--text-3);
    flex: none;
  }
  .pname {
    flex: 1;
    min-width: 0;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .count {
    font: 400 12px var(--font);
    color: var(--text-3);
    min-width: 12px;
    text-align: right;
  }
  .project:hover,
  .session:hover {
    background: var(--surface-2);
  }
  .session {
    position: relative;
    flex: 1;
    min-width: 0;
    display: flex;
    align-items: center;
    gap: 8px;
    min-height: 32px;
    padding: 0 8px 0 30px;
    border: 0;
    border-radius: 7px;
    background: transparent;
    color: var(--text-2);
    font: 400 13px var(--font);
    text-align: left;
  }
  .sel .session {
    background: var(--selection);
    color: var(--text);
    font-weight: 500;
  }
  .pill {
    position: absolute;
    left: 14px;
    top: 8px;
    width: 3px;
    height: 16px;
    border-radius: 2px;
    background: var(--cyan);
  }
  .stitle {
    flex: 1;
    min-width: 0;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .smark {
    flex: none;
    display: inline-flex;
    align-items: center;
    font-size: 12px;
  }
  .when {
    color: var(--text-3);
    font-weight: 400;
  }
  .ndot {
    width: 8px;
    height: 8px;
    border-radius: 50%;
    background: var(--warn);
  }
  .wdot {
    width: 7px;
    height: 7px;
    border-radius: 50%;
    background: var(--cyan);
    flex: none;
  }
  .ok {
    color: var(--ok);
    display: inline-flex;
  }
  .rmore {
    position: absolute;
    right: 4px;
    width: 24px;
    height: 24px;
    border: 0;
    border-radius: 6px;
    background: var(--surface-3);
    color: var(--text-2);
    display: flex;
    align-items: center;
    justify-content: center;
    opacity: 0;
    transition: opacity 120ms;
  }
  .prow:hover .rmore,
  .srow:hover .rmore,
  .rmore:focus-visible {
    opacity: 1;
  }
  .prow:hover .count,
  .srow:hover .smark {
    visibility: hidden;
  }
  .empty {
    color: var(--text-3);
    font-size: 12.5px;
    padding: 8px;
  }
  .all {
    display: flex;
    align-items: center;
    gap: 8px;
    height: 32px;
    margin-top: 4px;
    padding: 0 8px;
    border: 0;
    border-radius: 7px;
    background: transparent;
    color: var(--text-2);
    font: 500 13px var(--font);
    text-align: left;
  }
  .all span {
    flex: 1;
  }
  .all:hover {
    background: var(--surface-2);
    color: var(--text);
  }
  .account {
    flex: none;
    display: flex;
    align-items: center;
    gap: 10px;
    padding: 10px 12px;
    border-top: 1px solid var(--line-soft);
  }
  .avatar {
    width: 28px;
    height: 28px;
    border-radius: 50%;
    background: var(--surface-3);
    color: var(--light);
    font: 600 11px/28px var(--font);
    text-align: center;
    flex: none;
  }
  .who {
    flex: 1;
    min-width: 0;
  }
  .n {
    font: 600 13px/18px var(--font);
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .avatar.tile {
    background: none;
    display: flex;
  }
  .l {
    font: 400 12px/16px var(--font);
    color: var(--text-3);
    display: flex;
    align-items: center;
    gap: 6px;
    white-space: nowrap;
    overflow: hidden;
  }
  /* the text is its own box: a long line ends in "…", never cut mid-letter */
  .l .txt {
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .sdot {
    width: 7px;
    height: 7px;
    border-radius: 50%;
    flex: none;
  }
  .sdot.ok {
    background: var(--ok);
  }
  .sdot.warn {
    background: var(--warn);
  }
  .sdot.muted {
    background: var(--text-3);
  }
  .gear {
    width: 32px;
    height: 32px;
    border: 0;
    border-radius: 8px;
    background: transparent;
    color: var(--text-2);
    display: flex;
    align-items: center;
    justify-content: center;
    position: relative;
    flex: none;
  }
  .gear:hover {
    background: var(--surface-3);
    color: var(--text);
  }
  .udot {
    position: absolute;
    top: 6px;
    right: 6px;
    width: 7px;
    height: 7px;
    border-radius: 50%;
    background: var(--cyan);
  }
  .compact {
    align-items: center;
    gap: 6px;
    padding: 10px 0;
  }
  .ctop {
    height: 40px;
    display: flex;
    align-items: center;
  }
  .dots {
    flex: 1;
    display: flex;
    flex-direction: column;
    gap: 6px;
    padding-top: 8px;
    overflow: auto;
  }
  .pdot {
    position: relative;
    width: 32px;
    height: 32px;
    border-radius: 8px;
    border: 1px solid var(--line-soft);
    background: var(--surface-2);
    color: var(--text);
    font: 600 13px var(--font);
  }
  .pdot .wdot {
    position: absolute;
    top: -2px;
    right: -2px;
  }
</style>
