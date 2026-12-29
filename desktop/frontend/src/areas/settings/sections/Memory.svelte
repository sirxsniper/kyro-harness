<script lang="ts">
  // Memory (SPEC 7.3): what Kyro remembers between conversations, the
  // machines it worked on, and its switches. It works with no session (the
  // backend's memory: kyro memory's own code), and reads again when it
  // opens, after its own changes, and when the window gets the focus back
  // and memory's stamp changed (a note the model saved meanwhile: the
  // stamp reads no note). It shows a page of notes and of machines, each
  // machine with its newest visits, and more on Show more: memory may hold
  // 2,000 notes and 200 machines. Memory is not part of the prompt: a
  // change needs no reload.
  import type { MemoryActivity, MemoryHost, MemoryNote, MemoryRequest, MemoryResult } from "../../../lib/contract";
  import { settings } from "../ctx.svelte";
  import Choice from "../ui/Choice.svelte";
  import Icon from "../ui/Icon.svelte";
  import Menu, { type MenuItem } from "../ui/Menu.svelte";
  import Segmented from "../ui/Segmented.svelte";
  import Toggle from "../ui/Toggle.svelte";
  import { seen } from "../ui/seen";
  import { count } from "../ui/words";
  import { day, hostAliases, hostLine, hostPage, kindOptions, kindWord, notePage, noteWhen, noteWhere, press, saidLine, scopeOf, unshareWords, type Chips } from "./memory";

  /** initial: what memory held when read before (a test's), shown until the section reads it itself. */
  let { initial }: { initial?: MemoryResult } = $props();
  const ctx = settings();
  const { backend } = ctx;
  let visible = $state(false);
  // svelte-ignore state_referenced_locally (the first answer only: the section reads its own from then on)
  let mem = $state<MemoryResult | undefined>(initial);
  let error = $state("");
  let busy = $state("");
  let said = $state<{ key: string; text: string; level: "ok" | "error" | "info" } | undefined>();
  let confirm = $state("");
  let query = $state("");
  let chips = $state<Chips>({ project: true, yours: true, all: false });
  let kind = $state("");
  let open = $state<Record<string, boolean>>({});
  // a note being changed, the add form
  let editing = $state("");
  let edit = $state({ text: "", subject: "", kind: "note" });
  let adding = $state(false);
  let fresh = $state({ text: "", subject: "", kind: "", where: "user" as "user" | "project" });

  const folder = $derived(ctx.folder || undefined);
  const project = $derived(folder?.split(/[\\/]/).pop() ?? "");
  const scope = $derived(scopeOf(chips, !!folder));
  const notes = $derived(mem?.notes ?? []);
  // the pages shown: a new choice of notes starts again at the first (newPage)
  let limit = $state(notePage);
  let hostLimit = $state(hostPage);
  /** Every visit of a machine opened (Show what was done): a list sends its newest few. */
  let visits = $state<Record<string, MemoryActivity[]>>({});
  const message = (e: unknown) => (e instanceof Error ? e.message : String(e));
  const installed = $derived(!ctx.app.isolated && !ctx.app.portable);
  const s = $derived(mem?.settings);

  let reading = 0;
  let focusedAt = 0;
  /** Reads the notes the search, chips and kind ask for (a page of them), the machines and the switches. */
  async function load() {
    const n = ++reading;
    const q = query.trim();
    const page = { kind: kind || undefined, limit, hostLimit };
    const req: MemoryRequest = q ? { action: "search", query: q, scope, folder, ...page } : { action: "list", scope, folder, ...page };
    try {
      const r = await backend.memory(req);
      if (n === reading) {
        mem = r;
        error = "";
        // a machine left open shows its visits as they are now
        visits = {};
        for (const h of r.hosts) if (open[h.key] && h.activities > h.activity.length) void readVisits(h);
      }
    } catch (e) {
      if (n === reading) error = message(e);
    }
  }

  /** A new choice of notes (a search, a chip, a kind): its first page. */
  function newPage() {
    limit = notePage;
    hostLimit = hostPage;
  }

  /** The window has the focus again: the list is read again only when memory changed meanwhile (its stamp). */
  async function freshen() {
    if (!mem?.stamp) return void load();
    const n = reading;
    try {
      const r = await backend.memory({ action: "stamp", scope, folder });
      if (n === reading && r.stamp !== mem?.stamp) await load();
    } catch {
      // the next change or focus reads it
    }
  }

  /** A machine opened: all its visits, when the list has only its newest few. */
  function openMachine(h: MemoryHost) {
    open[h.key] = !open[h.key];
    if (open[h.key] && !visits[h.key] && h.activities > h.activity.length) void readVisits(h);
  }
  async function readVisits(h: MemoryHost) {
    try {
      const r = await backend.memory({ action: "hosts", id: h.key, folder });
      const all = r.hosts.find((x) => x.key === h.key);
      if (all) visits[h.key] = all.activity;
    } catch (e) {
      say("h:" + h.key, message(e), "error");
    }
  }

  let typing: ReturnType<typeof setTimeout> | undefined;
  $effect(() => {
    if (!visible) return;
    void [scope, folder, kind, limit, hostLimit];
    // a search waits for a pause in the typing
    const q = query;
    clearTimeout(typing);
    typing = setTimeout(() => void load(), q.trim() ? 250 : 0);
    return () => clearTimeout(typing);
  });
  $effect(() => {
    if (!visible) return;
    // a note the model saved meanwhile; at most once every few seconds of focusing
    const f = () => {
      // a burst of focus changes (switching windows back and forth) asks once
      if (Date.now() - focusedAt < 3000) return;
      focusedAt = Date.now();
      void freshen();
    };
    window.addEventListener("focus", f);
    return () => window.removeEventListener("focus", f);
  });

  let sayTimer: ReturnType<typeof setTimeout> | undefined;
  /** What a change said, beside its caption; it goes after a while (an error stays longer). */
  function say(key: string, text: string, level: "ok" | "error" | "info" = "ok") {
    said = { key, text: saidLine(text, level), level };
    clearTimeout(sayTimer);
    sayTimer = setTimeout(() => (said = undefined), level === "error" ? 12_000 : 6_000);
  }

  /** One change, then the list again (with what the store says it did). */
  async function change(key: string, req: MemoryRequest, ok?: string): Promise<boolean> {
    busy = key;
    try {
      const r = await backend.memory({ ...req, folder });
      say(key, ok ?? r.line ?? "Saved");
      await load();
      return true;
    } catch (e) {
      say(key, message(e), "error");
      return false;
    } finally {
      busy = "";
    }
  }

  function setSwitch(key: "on" | "auto" | "shared", v: boolean) {
    void change("sw-" + key, { action: "set_settings", value: { [key]: v } });
  }

  function startEdit(n: MemoryNote) {
    editing = n.id;
    edit = { text: n.text, subject: n.subject, kind: n.kind || "note" };
  }
  async function saveEdit(n: MemoryNote, e: SubmitEvent) {
    e.preventDefault();
    if (!edit.text.trim()) return;
    if (await change("n:" + n.id, { action: "change", id: n.id, text: edit.text.trim(), subject: edit.subject.trim(), kind: edit.kind })) editing = "";
  }
  function noteMenu(n: MemoryNote): MenuItem[] {
    const items: MenuItem[] = [];
    if (n.scope === "project") items.push({ label: "Move to yours", desc: "every project", icon: "user", onselect: () => void change("n:" + n.id, { action: "move", id: n.id, scope: "user" }) });
    else if (folder) items.push({ label: "Move to this project", desc: project, icon: "folder", onselect: () => void change("n:" + n.id, { action: "move", id: n.id, scope: "project" }) });
    if (n.previous) items.push({ label: "Undo the last change", desc: n.previous.length > 60 ? n.previous.slice(0, 60) + "…" : n.previous, icon: "refresh", onselect: () => void change("n:" + n.id, { action: "undo", id: n.id }) });
    items.push({ label: "Delete…", icon: "trash", danger: true, sep: true, onselect: () => (confirm = "n:" + n.id) });
    return items;
  }
  async function addNote(e: SubmitEvent) {
    e.preventDefault();
    const text = fresh.text.trim();
    if (!text) return;
    const where = folder ? fresh.where : "user";
    if (await change("add", { action: "add", text, subject: fresh.subject.trim() || undefined, kind: fresh.kind || undefined, scope: where })) {
      fresh = { text: "", subject: "", kind: "", where };
      adding = false;
    }
  }
  const sharedWhy = $derived(!s?.sharedAvailable ? (installed ? "Kyro Code is not on this computer, so there is nothing to share yet." : "This copy keeps its own memory (a portable or separate home).") : "");
</script>

<div class="group" {@attach seen(() => (visible = true))}>
  <div class="caption-row">
    <h3 class="caption">Switches</h3>
    {#if said?.key.startsWith("sw-")}<span class={["saved", said.level]} role="status">{said.text}</span>{/if}
  </div>
  <div class="card">
    {#if !mem}
      {#if error}
        <div class="empty-line bad" role="alert">Kyro could not read its memory: {error}</div>
        <div class="foot plain"><button type="button" class="btn small" onclick={() => load()}><Icon name="refresh" size={14} />Try again</button></div>
      {:else}
        <div class="skeleton" aria-busy="true"></div>
      {/if}
    {:else}
      <div class="row">
        <div class="row-text">
          <span class="row-label">Memory</span>
          <span class="row-desc">Kyro keeps facts between conversations and reads one only when your message names what it is about (an address, a container, a saved subject) or when it searches. Off: nothing is saved or read; the notes stay.</span>
        </div>
        <div class="row-ctl"><Toggle label="Memory" checked={!!s?.on} busy={busy === "sw-on"} disabled={busy !== "" && busy !== "sw-on"} onchange={(v) => setSwitch("on", v)} /></div>
      </div>
      <div class="row">
        <div class="row-text">
          <span class="row-label">Automatic saving</span>
          <span class="row-desc">Kyro saves by itself what it should keep, updates a subject instead of saving it twice, and records the machines it works on. Never passwords or keys.</span>
        </div>
        <div class="row-ctl"><Toggle label="Automatic saving" checked={!!s?.on && !!s?.auto} busy={busy === "sw-auto"} disabled={!s?.on || (busy !== "" && busy !== "sw-auto")} onchange={(v) => setSwitch("auto", v)} /></div>
      </div>
      {#if installed || s?.sharedAvailable}
        <div class="row">
          <div class="row-text">
            <span class="row-label">Share with Kyro Code</span>
            <span class="row-desc">Kyro Desktop and Kyro Code keep one memory and the same skills added from links. Each keeps its own switches. Off: Kyro Desktop uses its own.</span>
            {#if sharedWhy}<span class="row-note quiet"><Icon name="info" size={12} />{sharedWhy}</span>{/if}
          </div>
          <div class="row-ctl">
            <!-- off is asked first: what stays with Kyro Code -->
            <Toggle
              label="Share with Kyro Code"
              checked={!!s?.shared}
              busy={busy === "sw-shared"}
              disabled={!s?.sharedAvailable || confirm === "sw-shared" || (busy !== "" && busy !== "sw-shared")}
              onchange={(v) => (v || !s?.shared ? setSwitch("shared", v) : (confirm = "sw-shared"))} />
          </div>
          {#if confirm === "sw-shared"}
            <div class="unshare kd-unfold" role="group" aria-label="Stop sharing with Kyro Code?">
              <p class="row-desc">{unshareWords(s?.codeNotes, s?.codeImports)}</p>
              <div class="row-btns">
                <button type="button" class="btn small" onclick={() => (confirm = "")}>Keep sharing</button>
                <button
                  type="button"
                  class="btn primary small"
                  onclick={() => {
                    confirm = "";
                    setSwitch("shared", false);
                  }}>Stop sharing</button>
              </div>
            </div>
          {/if}
        </div>
      {/if}
      <div class="info-line where">
        <Icon name="folder" size={14} />
        <span>Kept in <span class="mono" title={s?.where}>{s?.where}</span>, on this computer only.</span>
        <!-- the engine's own path to it: made first when there is no note yet (a fresh home) -->
        {#if s?.where}<button type="button" class="btn ghost small" onclick={() => backend.openEngineFile({ which: "memory", folder }).catch((e) => say("sw-where", message(e), "error"))}>Show folder</button>{/if}
      </div>
    {/if}
  </div>
</div>

<div class="group">
  <div class="caption-row">
    <h3 class="caption">Notes</h3>
    {#if said && (said.key.startsWith("n:") || (said.key === "add" && said.level !== "error"))}<span class={["saved", said.level]} role="status">{said.text}</span>{/if}
    <span class="meta">{mem ? `${mem.counts.yours} yours` + (folder ? ` · ${mem.counts.project} this project` : "") : ""}</span>
  </div>
  <div class="card">
    {#if mem || !error}
      <div class="find">
        <label class="search">
          <Icon name="search" size={14} />
          <span class="sr">Search memory</span>
          <input type="search" class="input" placeholder="Search memory…" title="An address, a container (CT 132), a subject or any words" bind:value={query} oninput={newPage} />
        </label>
        <div class="chips" role="group" aria-label="Whose notes">
          {#if folder}<button type="button" class="fchip" aria-pressed={chips.project} onclick={() => ((chips = press(chips, "project")), newPage())}>This project</button>{/if}
          <button type="button" class="fchip" aria-pressed={chips.yours || (!folder && !chips.all)} onclick={() => ((chips = press(chips, "yours")), newPage())}>Yours</button>
          <button type="button" class="fchip" aria-pressed={chips.all} onclick={() => ((chips = press(chips, "all")), newPage())}>All projects</button>
          <Choice label="Kind" options={kindOptions} value={kind} onchange={(v) => ((kind = v), newPage())} />
        </div>
      </div>
    {/if}
    {#if !mem}
      {#if error}<div class="empty-line">The notes show once Kyro can read its memory.</div>{:else}<div class="skeleton" aria-busy="true"></div>{/if}
    {:else}
      {#if !s?.on}<div class="info-line"><Icon name="info" size={14} /><span>Memory is off: Kyro neither saves nor reads these notes until it is on again.</span></div>{/if}
      {#each notes as n (n.id)}
        <div class="item note" data-note={n.id}>
          <span class={["chip", "kind", "k-" + n.kind]}>{kindWord(n.kind)}</span>
          <div class="item-main">
            {#if editing === n.id}
              <form class="edit" aria-label="Change this note" onsubmit={(e) => saveEdit(n, e)}>
                <div class="grid2">
                  <label class="field-label">Subject<input class="input" bind:value={edit.subject} placeholder="ct132 charades" /></label>
                  <div class="field-label"><span>Kind</span><Choice label="Kind of note" options={kindOptions.slice(1)} value={edit.kind} onchange={(v) => (edit.kind = v)} /></div>
                </div>
                <label class="field-label">The note<textarea class="input area" rows="3" bind:value={edit.text}></textarea></label>
                <div class="row-btns">
                  <button type="button" class="btn small" onclick={() => (editing = "")}>Cancel</button>
                  <button type="submit" class="btn primary small" disabled={!edit.text.trim() || busy !== ""}>Save</button>
                </div>
              </form>
            {:else}
              {#if n.subject}<span class="subj">{n.subject}</span>{/if}
              <span class="ntext">{n.text}</span>
              <span class="item-sub">
                <span class="num">{noteWhen(n)}</span>
                <span class="src">{noteWhere(n)}</span>
                {#each n.hosts.slice(0, 4) as h (h)}<span class="host mono">{h}</span>{/each}
              </span>
            {/if}
          </div>
          {#if confirm === "n:" + n.id}
            <div class="item-acts kd-unfold" role="group" aria-label="Delete this memory?">
              <span class="ask">Delete this memory?</span>
              <button
                type="button"
                class="btn danger-solid small"
                onclick={() => {
                  confirm = "";
                  void change("n:" + n.id, { action: "delete", id: n.id });
                }}>Delete it</button>
              <button type="button" class="btn small" onclick={() => (confirm = "")}>Keep it</button>
            </div>
          {:else if editing !== n.id && !n.readOnly}
            <div class="item-acts">
              <button type="button" class="btn ghost small" disabled={busy !== ""} onclick={() => startEdit(n)}>Change</button>
              <Menu label="More for this note" items={noteMenu(n)} />
            </div>
          {/if}
        </div>
      {:else}
        <div class="empty-line">
          {#if query.trim()}Nothing in memory matches “{query.trim()}”.{:else if chips.all}Kyro remembers nothing yet.{:else}Kyro remembers nothing here yet. It saves what it should keep as you work, or add a note below.{/if}
        </div>
      {/each}
      {#if mem.moreNotes}
        <div class="foot more">
          <button type="button" class="btn small" onclick={() => (limit += notePage)}>Show {Math.min(notePage, mem.moreNotes)} more</button>
          <span class="hint">{count(mem.moreNotes, "more note")} not shown yet</span>
        </div>
      {/if}
    {/if}
    {#if adding}
      <form class="add kd-unfold" aria-label="Add a memory" onsubmit={addNote}>
        <label class="field-label"
          >The note<textarea
            class="input area"
            rows="2"
            bind:value={fresh.text}
            oninput={() => {
              // the refusal was for the text before: it goes once the text changes
              if (said?.key === "add" && said.level === "error") said = undefined;
            }}
            placeholder="One fact Kyro should keep: the page runs in CT 132 on 192.0.2.4"></textarea></label>
        <div class="grid2">
          <label class="field-label">Subject (optional)<input class="input" bind:value={fresh.subject} placeholder="ct132 charades" /></label>
          <div class="field-label"><span>Kind</span><Choice label="Kind of the new note" options={[{ value: "", label: "Kyro decides" }, ...kindOptions.slice(1)]} value={fresh.kind} onchange={(v) => (fresh.kind = v)} /></div>
        </div>
        {#if folder}
          <div class="where-row">
            <span class="field-label">For</span>
            <Segmented
              label="Whose note"
              options={[
                { value: "user", label: "You, every project" },
                { value: "project", label: "This project" },
              ]}
              value={fresh.where}
              onchange={(v) => (fresh.where = v)} />
          </div>
        {/if}
        <p class="row-desc">How Kyro should work ("always use pnpm") belongs in your instructions, which it reads every time; memory is read only when a message is about it.</p>
        {#if said?.key === "add" && said.level === "error"}<p class="row-note bad" role="alert"><Icon name="warn" size={12} />{said.text}</p>{/if}
        <div class="dlg-buttons">
          <button type="button" class="btn" onclick={() => (adding = false)}>Cancel</button>
          <button type="submit" class="btn primary" disabled={!fresh.text.trim() || busy !== ""}>{#if busy === "add"}<Icon name="spinner" spin size={14} />{/if}Save the note</button>
        </div>
      </form>
    {:else}
      <div class="foot">
        <button type="button" class="btn primary small" disabled={!mem} onclick={() => (adding = true)}><Icon name="plus" size={14} />Add a memory</button>
        <span class="hint">Yours go to every project and both apps; a project's stay with it.</span>
      </div>
    {/if}
  </div>
</div>

<div class="group">
  <div class="caption-row">
    <h3 class="caption">Machines</h3>
    {#if said?.key.startsWith("h:")}<span class={["saved", said.level]} role="status">{said.text}</span>{/if}
    <span class="meta">{mem ? count(mem.hosts.length + (mem.moreHosts ?? 0), "machine") : ""}</span>
  </div>
  <div class="card">
    {#if !mem}
      {#if error}<div class="empty-line">The machines show once Kyro can read its memory.</div>{:else}<div class="skeleton" aria-busy="true"></div>{/if}
    {:else}
      {#each mem.hosts as h (h.key)}
        {@render machine(h)}
      {:else}
        <div class="empty-line">{query.trim() ? `No machine matches “${query.trim()}”.` : "No machines yet. Kyro records the ones it works on over ssh, scp and pct, and what it ran there."}</div>
      {/each}
      {#if mem.moreHosts}
        <div class="foot more">
          <button type="button" class="btn small" onclick={() => (hostLimit += hostPage)}>Show {Math.min(hostPage, mem.moreHosts)} more</button>
          <span class="hint">{count(mem.moreHosts, "more machine")} not shown yet</span>
        </div>
      {/if}
    {/if}
  </div>
</div>

{#snippet machine(h: MemoryHost)}
  <div class="item host-row" data-host={h.key}>
    <span class="item-icon" aria-hidden="true"><Icon name="host" /></span>
    <div class="item-main">
      <span class="item-name mono">{h.label || h.address}</span>
      <span class="item-sub">{hostLine(h)}</span>
      {#if hostAliases(h).length}<span class="item-sub">also {hostAliases(h).join(", ")}</span>{/if}
    </div>
    {#if confirm === "h:" + h.key}
      <div class="item-acts kd-unfold" role="group" aria-label="Forget {h.label}?">
        <span class="ask">Forget this machine?</span>
        <button
          type="button"
          class="btn danger-solid small"
          onclick={() => {
            confirm = "";
            void change("h:" + h.key, { action: "host_forget", id: h.key });
          }}>Forget it</button>
        <button type="button" class="btn small" onclick={() => (confirm = "")}>Keep it</button>
      </div>
    {:else}
      <div class="item-acts">
        <button type="button" class="btn ghost small" aria-expanded={!!open[h.key]} onclick={() => openMachine(h)}
          ><Icon name={open[h.key] ? "chevron-down" : "chevron-right"} size={14} />{open[h.key] ? "Hide" : "Show"} what was done</button>
        <button type="button" class="btn icon small" aria-label="Forget the machine {h.label}" disabled={busy !== ""} onclick={() => (confirm = "h:" + h.key)}><Icon name="trash" /></button>
      </div>
    {/if}
    {#if open[h.key]}
      <ol class="acts kd-unfold" aria-label="What was done on {h.label}" aria-busy={!visits[h.key] && h.activities > h.activity.length}>
        {#each visits[h.key] ?? h.activity as a, i (i)}
          <li>
            <span class="a-head"
              ><span class="num">{day(a.at)}</span>{#if a.project}<span class="src">{a.project.split(/[\\/]/).pop()}</span>{/if}<span class={["chip", a.ok ? "ok" : "warn"]}>{a.ok ? "worked" : "failed"}</span></span>
            {#each a.commands as c, j (j)}<code class="cmd" title={c}>{c}</code>{/each}
          </li>
        {:else}
          <li class="none">Nothing recorded yet.</li>
        {/each}
        {#if !visits[h.key] && h.activities > h.activity.length}<li class="none">Reading the {h.activities - h.activity.length} earlier visits…</li>{/if}
      </ol>
    {/if}
  </div>
{/snippet}

<style>
  .empty-line.bad {
    color: var(--k-bad);
  }
  .where {
    flex-wrap: wrap;
    align-items: center;
  }
  .unshare {
    flex-basis: 100%;
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: space-between;
    gap: 8px 16px;
    padding: 10px 12px;
    border-radius: 8px;
    background: var(--k-s1);
  }
  .unshare p {
    margin: 0;
    flex: 1 1 280px;
  }
  .where .mono {
    overflow-wrap: anywhere;
    color: var(--k-text);
  }
  .where .btn {
    margin-left: auto;
  }
  .find {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 8px 12px;
    padding: 12px 16px;
  }
  .search {
    flex: 1 1 240px;
    min-width: 0;
    position: relative;
    display: flex;
    align-items: center;
  }
  .search > :global(svg) {
    position: absolute;
    left: 10px;
    color: var(--k-text3);
    pointer-events: none;
  }
  .search .input {
    width: 100%;
    padding-left: 32px;
  }
  .chips {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 6px;
  }
  .fchip {
    height: 28px;
    padding: 0 10px;
    border-radius: 14px;
    border: 1px solid var(--k-line);
    background: transparent;
    font: 500 12.5px/1 var(--k-font);
    color: var(--k-text2);
  }
  .fchip:hover {
    background: var(--k-s3);
    color: var(--k-text);
  }
  .fchip[aria-pressed="true"] {
    background: var(--k-info-bg);
    border-color: transparent;
    color: var(--k-light);
  }
  .note {
    flex-wrap: nowrap;
    align-items: flex-start;
  }
  .kind {
    flex: none;
    margin-top: 1px;
    min-width: 72px;
    justify-content: center;
  }
  .k-host {
    background: var(--k-code-bg);
    color: var(--k-cyan-text);
  }
  .k-user {
    background: var(--k-info-bg);
    color: var(--k-light);
  }
  .k-decision {
    background: var(--k-ok-bg);
    color: var(--k-ok-text);
  }
  .k-command {
    background: var(--k-warn-bg);
    color: var(--k-warn-text);
  }
  .subj {
    font: 600 13.5px/20px var(--k-font);
    color: var(--k-text);
    overflow-wrap: anywhere;
  }
  .ntext {
    font: 400 13.5px/20px var(--k-font);
    color: var(--k-text);
    overflow-wrap: anywhere;
  }
  .subj + .ntext {
    color: var(--k-text2);
  }
  .host {
    font-size: 11.5px;
    color: var(--k-text3);
  }
  .ask {
    font: 500 12.5px/1 var(--k-font);
    color: var(--k-text2);
    margin-right: 4px;
  }
  .edit,
  .add {
    display: flex;
    flex-direction: column;
    gap: 10px;
  }
  .add {
    padding: 16px;
    background: var(--k-s1);
    border-radius: 0 0 12px 12px;
  }
  .grid2 {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(180px, 1fr));
    gap: 8px 12px;
  }
  .grid2 label {
    display: flex;
    flex-direction: column;
  }
  .area {
    height: auto;
    padding: 6px 10px;
    line-height: 20px;
    resize: vertical;
    width: 100%;
  }
  .row-btns,
  .add .dlg-buttons {
    display: flex;
    flex-wrap: wrap;
    gap: 6px;
    justify-content: flex-end;
  }
  .where-row {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 8px 12px;
  }
  .acts {
    flex-basis: 100%;
    list-style: none;
    margin: 0 0 0 48px;
    padding: 0;
    display: flex;
    flex-direction: column;
    gap: 8px;
    min-width: 0;
  }
  .acts li {
    display: flex;
    flex-direction: column;
    gap: 4px;
    min-width: 0;
  }
  .a-head {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 6px 8px;
    font: 400 12px/16px var(--k-font);
    color: var(--k-text3);
  }
  .cmd {
    display: block;
    max-width: 100%;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
    font-size: 12px;
  }
  .none {
    font: 400 12.5px/18px var(--k-font);
    color: var(--k-text3);
  }
  @media (max-width: 520px) {
    .note {
      flex-wrap: wrap;
    }
    .acts {
      margin-left: 0;
    }
  }
</style>
