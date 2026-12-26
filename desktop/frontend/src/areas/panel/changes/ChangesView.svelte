<script lang="ts">
  // The Changes view (design spec 8d, Changes board): what /diff reads, file
  // by file (desktop.changes), for this turn, an earlier turn, this session
  // or what is not committed; hunks with word highlights, previous / next
  // change, Copy as patch, Undo this turn, Ask for a review. Keys: ← → file ·
  // N P change · T E S U scopes · R read again · Esc back.
  import "../panel.css";
  import DiffLines from "../DiffLines.svelte";
  import Icon from "../Icon.svelte";
  import ToastStack from "../ToastStack.svelte";
  import { desktop, runCommand } from "../lib/commands";
  import { buildPatch, parseNumbered, type Hunk } from "../lib/diff";
  import { ago, clockTime, firstLine, plural } from "../lib/format";
  import { copyText, navigate, openFile, Toasts } from "../lib/host.svelte";
  import { letterOf, rememberLetters } from "../lib/letters";
  import { useHidden } from "../lib/live.svelte";
  import type { DesktopResults, TextOrBlob } from "../../../lib/contract";
  import type { Session } from "../../../lib/session/store.svelte";

  type Scope = "turn" | "earlier" | "session" | "uncommitted";
  type Result = DesktopResults["desktop.changes"];
  type File = Result["files"][number];

  let { session, path, scope: startScope = "turn" }: { session: Session; /** The file to show first. */ path?: string; scope?: Scope } = $props();

  const toasts = new Toasts();
  const vis = useHidden();
  // svelte-ignore state_referenced_locally
  let scope = $state<Scope>(startScope);
  let turn = $state<number | undefined>();
  let result = $state<Result | undefined>();
  let loading = $state(false);
  let error = $state("");
  let chosen = $state<string | undefined>();
  let hunkAt = $state(0);
  let texts = $state<Record<string, string>>({});
  let paneEl: HTMLElement | undefined = $state();
  let turnsPop: HTMLElement | undefined = $state();
  let reads = 0;
  const fetching = new Set<string>();

  $effect(() => {
    if (path) chosen = path;
  });

  async function read(s: Scope = scope, t: number | undefined = turn) {
    const mine = ++reads;
    loading = true;
    error = "";
    try {
      const r = await desktop(session, { type: "desktop.changes", args: s, value: s === "earlier" ? { turn: t ?? 0 } : undefined });
      if (mine !== reads) return;
      if (!r) {
        error = "Kyro could not read the changes.";
        return;
      }
      result = r;
      rememberLetters(r.files);
      if (!chosen || !r.files.some((f) => f.path === chosen)) chosen = r.files[0]?.path;
      hunkAt = 0;
    } catch (e) {
      if (mine === reads) error = String(e);
    } finally {
      if (mine === reads) loading = false;
    }
  }

  // Read when the view opens and when the scope or turn changes.
  $effect(() => {
    void read(scope, turn);
  });

  function setScope(s: Scope, t?: number) {
    scope = s;
    turn = s === "earlier" ? (t ?? Math.max(0, (result?.turns.length ?? 1) - 2)) : undefined;
  }

  const files = $derived(result?.files ?? []);
  const file = $derived(files.find((f) => f.path === chosen));
  const turns = $derived(result?.turns ?? []);
  const shownTurn = $derived(result?.turn !== undefined ? turns.find((t) => t.index === result!.turn) : undefined);
  // /redo takes back the newest undo: that is this turn's while no earlier turn is undone too.
  const redoable = $derived(!!shownTurn && turns.every((t) => t.index === shownTurn.index || !t.undone));

  function diffText(d: TextOrBlob, key: string): string {
    if (typeof d === "string") return d;
    if (texts[key] !== undefined) return texts[key];
    if (fetching.has(key)) return d.preview ?? "";
    fetching.add(key);
    void fetch("/kd/blob/" + d.blob)
      .then((r) => (r.ok ? r.text() : Promise.reject(new Error(r.statusText))))
      .then((t) => (texts[key] = t))
      .catch(() => (texts[key] = d.preview ?? ""));
    return d.preview ?? "";
  }

  const hunks = $derived<Hunk[]>(file ? parseNumbered(diffText(file.diff, file.path)) : []);
  // Where the editor opens for a change: its first new line, not the
  // context above it.
  const changeLine = (h: Hunk | undefined) => h && (h.lines.find((l) => l.sign === "+" && l.n)?.n ?? h.line);
  const prose = $derived(!!file && /\.(md|markdown|txt|rst)$/i.test(file.path));

  function pickFile(d: number) {
    if (!files.length) return;
    const i = Math.max(0, files.findIndex((f) => f.path === chosen));
    chosen = files[(i + d + files.length) % files.length].path;
    hunkAt = 0;
    paneEl?.scrollTo({ top: 0 });
  }

  function pickHunk(d: number) {
    if (!hunks.length) return;
    const next = hunkAt + d;
    if (next < 0 || next >= hunks.length) {
      // Past the last change of a file: on to the next file's first.
      if (files.length > 1) {
        pickFile(d);
        if (d < 0) queueMicrotask(() => (hunkAt = Math.max(0, hunks.length - 1)));
      }
      return;
    }
    hunkAt = next;
    queueMicrotask(() => paneEl?.querySelector(`#kdp-hunk-${hunkAt}`)?.scrollIntoView({ block: "start" }));
  }

  async function allTexts(): Promise<string[]> {
    return Promise.all(
      files.map(async (f) => {
        if (typeof f.diff === "string") return f.diff;
        try {
          const r = await fetch("/kd/blob/" + f.diff.blob);
          return r.ok ? await r.text() : (f.diff.preview ?? "");
        } catch {
          return f.diff.preview ?? "";
        }
      }),
    );
  }

  async function copyPatch() {
    const diffs = await allTexts();
    const patch = buildPatch(files.map((f, i) => ({ path: f.path, old: f.old, new: f.new, deleted: f.deleted, binary: f.binary, diff: diffs[i] })));
    await copyText(patch, "the patch", toasts);
    if (files.some((f) => f.cut) || result?.more) toasts.show({ title: "Part of it is left out", body: "Some changes were too long to send; the patch has what is shown.", level: "warn" });
  }

  async function undo() {
    const ack = await runCommand(session, "undo", undefined, toasts);
    if (!ack) return;
    toasts.show({ title: "Restored the last turn's files", level: "ok", action: { label: "Redo", run: () => void redo() } });
    void read();
  }

  async function redo() {
    const ack = await runCommand(session, "redo", undefined, toasts);
    if (!ack) return;
    toasts.show({ title: "Put back the turn's files", level: "ok" });
    void read();
  }

  async function review() {
    const args = scope === "uncommitted" ? "" : files.map((f) => (/\s/.test(f.path) ? `"${f.path}"` : f.path)).join(" ");
    const ack = await runCommand(session, "review", args, toasts);
    if (ack) navigate("conversation");
  }

  function keys(e: KeyboardEvent) {
    const t = e.target as HTMLElement;
    if (t.closest("input, textarea, [contenteditable], [popover]") || e.ctrlKey || e.altKey || e.metaKey) return;
    const k = e.key.length === 1 ? e.key.toLowerCase() : e.key;
    switch (k) {
      case "ArrowLeft":
        pickFile(-1);
        break;
      case "ArrowRight":
        pickFile(1);
        break;
      case "n":
        pickHunk(1);
        break;
      case "p":
        pickHunk(-1);
        break;
      case "t":
        setScope("turn");
        break;
      case "e":
        setScope("earlier");
        break;
      case "s":
        setScope("session");
        break;
      case "u":
        setScope("uncommitted");
        break;
      case "r":
        void read();
        break;
      case "Escape":
        navigate("conversation");
        break;
      default:
        return;
    }
    e.preventDefault();
  }

  // The view takes the keys when it opens.
  let rootEl: HTMLElement | undefined = $state();
  $effect(() => {
    rootEl?.focus({ preventScroll: true });
  });

  const working = $derived(session.status?.state === "working");
  const git = $derived(session.t.state.desktop?.git);
  const empty: Record<Scope, string> = {
    turn: "This turn changed no files.",
    earlier: "That turn changed no files.",
    session: "This session changed no files.",
    uncommitted: "Nothing is waiting to be committed.",
  };
  // The result on screen is for another scope (or turn) than the one chosen,
  // while that one is read. An earlier turn that is the newest comes back
  // as the engine's "turn": it answers. Once a read is done what came is
  // shown, so the view never waits for good.
  const answers = (r: NonNullable<typeof result>, s: Scope, t: number | undefined) =>
    s === "earlier" ? r.turn === t && (r.scope === "earlier" || r.scope === "turn") : r.scope === s;
  const stale = $derived(!!result && loading && !answers(result, scope, turn));
  const counted = $derived(!!result && ((result.added ?? 0) > 0 || (result.removed ?? 0) > 0));
  // The engine's caveat that the snapshots cannot tell the user's own edits
  // from Kyro's: said once, on the turn line, not over every file.
  const caveat = $derived((result?.notes ?? []).find((n) => /snapshots cannot tell them apart/.test(n)));
  const notes = $derived((result?.notes ?? []).filter((n) => n !== caveat));
  // Nothing changed: the design's one line (8d); the engine's notes saying
  // the same again ("Nothing is waiting to be committed: …") are left out.
  // While another scope is read, the dimmed pane keeps saying what the
  // result on it is for (its line and its notes together, never one tab's
  // line with another's note).
  const shownScope = $derived<Scope>(stale && result ? (result.scope as Scope) : scope);
  const emptyLine = $derived(empty[shownScope] ?? empty[scope]);
  const emptyNotes = $derived([...new Set([result?.note, ...notes])].filter((n): n is string => !!n && !n.startsWith(emptyLine.replace(/\.$/, ""))));
</script>

<!-- svelte-ignore a11y_no_noninteractive_element_interactions -->
<div class={["kdp", "cv", vis.hidden && "kdp-paused"]} role="region" aria-label="Changes" tabindex="-1" bind:this={rootEl} onkeydown={keys}>
  <header class="head">
    <button type="button" class="back" onclick={() => navigate("conversation")}><Icon name="chevron-left" size={16} />Conversation<kbd>Esc</kbd></button>
    <span class="sep" aria-hidden="true"></span>
    <h1 class="title">Changes</h1>
    {#if result && !stale}
      <span class="summary kdp-num">
        {#if files.length + (result.more ?? 0)}{plural(files.length + (result.more ?? 0), "file")}{#if counted}{" · "}<span class="add">+{result.added ?? 0}</span>{" "}<span class="rem">−{result.removed ?? 0}</span>{/if}{:else}no files{/if}
      </span>
    {/if}
    <span class="grow"></span>
    <button type="button" class="kdp-btn ghost" onclick={() => read()} disabled={loading}><Icon name="refresh" size={16} />Read again</button>
    <button type="button" class="kdp-btn" onclick={review} disabled={working || !files.length}><Icon name="agent" size={16} />Ask for a review</button>
    <button type="button" class="kdp-btn ghost" onclick={copyPatch} disabled={!files.length}><Icon name="copy" size={16} />Copy as patch</button>
    {#if scope === "turn" && shownTurn?.undone}
      <!-- Undone already: another undo would take back the turn before it, so the button puts this one back instead. -->
      <button
        type="button"
        class="kdp-btn"
        onclick={redo}
        disabled={working || stale || !redoable}
        title={working ? "Kyro is working; stop it first (Esc)" : !redoable ? "An earlier turn was undone after this one: /redo puts that one back first" : undefined}><Icon name="redo" size={16} />Redo this turn</button
      >
    {:else if scope === "turn"}
      <button type="button" class="kdp-btn" onclick={undo} disabled={working || stale || loading || !files.length} title={working ? "Kyro is working; stop it first (Esc)" : undefined}><Icon name="undo" size={16} />Undo this turn</button>
    {/if}
  </header>

  <div class="scopes" role="tablist" aria-label="Which changes">
    <button type="button" role="tab" class="kdp-tab" aria-selected={scope === "turn"} onclick={() => setScope("turn")}>This turn</button>
    <button type="button" role="tab" class="kdp-tab turns-btn" aria-selected={scope === "earlier"} popovertarget="kdp-turns" disabled={turns.length < 2 && scope !== "earlier"}>
      Earlier turn<Icon name="chevron-down" size={14} />
    </button>
    <button type="button" role="tab" class="kdp-tab" aria-selected={scope === "session"} onclick={() => setScope("session")}>This session</button>
    <button type="button" role="tab" class="kdp-tab" aria-selected={scope === "uncommitted"} onclick={() => setScope("uncommitted")}>Not committed</button>
  </div>
  <div id="kdp-turns" popover="auto" class="menu kdp-pop" bind:this={turnsPop} role="menu" aria-label="Which turn's changes?">
    <div class="kdp-caps mh">Which turn's changes?</div>
    {#each [...turns].reverse() as t (t.index)}
      <button
        type="button"
        role="menuitem"
        class={["mi", scope === "earlier" && result?.turn === t.index && "cur"]}
        onclick={() => {
          // the newest turn is This turn's (with its Undo)
          if (t.index === turns[turns.length - 1]?.index) setScope("turn");
          else setScope("earlier", t.index);
          turnsPop?.hidePopover();
          // the keys go back to the view, not to the tab the menu came from
          rootEl?.focus({ preventScroll: true, focusVisible: false } as FocusOptions);
        }}
      >
        <span class="mt">“{firstLine(t.text, 60)}”</span>
        <span class="mm">{t.files ? plural(t.files, "file") : "no files"} · {ago(t.when)}{t.undone ? " · undone" : ""}</span>
      </button>
    {:else}
      <p class="mi dim">No earlier turns yet.</p>
    {/each}
  </div>

  <!-- The turn line: the turn's message and when (a session: since its first
       turn); while another scope is read, saying so. -->
  {#if stale}
    <p class="turnline" role="status"><Icon name="spinner" size={14} spin />Reading the changes…</p>
  {:else if shownTurn || (scope === "session" && turns.length) || caveat}
    <p class="turnline">
      {#if shownTurn}<span class="tl">“{firstLine(shownTurn.text, 160)}” · {ago(shownTurn.when)}{shownTurn.undone ? " · undone" : ""}</span>
      {:else if scope === "session" && turns.length}<span class="tl">Every turn of this session · since {clockTime(turns[0].when)}</span>{/if}
      {#if caveat && files.length}<span class="caveat" title={caveat}><Icon name="info" size={14} /><span class="tl">{caveat}</span></span>{/if}
    </p>
  {/if}

  <div class={["body", stale && "stale"]}>
    <nav class="files kdp-scroll" aria-label="Changed files">
      <div class="fhead">
        <span class="kdp-caps">{plural(files.length, "file")}</span>
        {#if result && counted && !stale}<span class="kdp-num"><span class="add">+{result.added ?? 0}</span> <span class="rem">−{result.removed ?? 0}</span></span>{/if}
      </div>
      <div role="listbox" aria-label="Files" class="flist">
        {#each files as f (f.path)}
          {const L = $derived(letterOf(f.status ?? (f.new ? "A" : f.deleted ? "D" : "M")))}
          {const sel = $derived(f.path === chosen)}
          <button
            type="button"
            role="option"
            aria-selected={sel}
            class={["frow", sel && "sel"]}
            title={f.old ? `${f.old} → ${f.path}` : f.path}
            onclick={() => {
              chosen = f.path;
              hunkAt = 0;
            }}
          >
            {#if sel}<span class="kdp-pill" aria-hidden="true"></span>{/if}
            <span class={["letter", L.tone]} title={L.word}>{L.letter}</span>
            <span class="fpath"><bdi>{f.path}</bdi></span>
            {#if f.binary}<span class="dim">binary</span>{:else}
              {#if f.added}<span class="add">+{f.added}</span>{/if}
              {#if f.removed}<span class="rem">−{f.removed}</span>{/if}
            {/if}
          </button>
        {/each}
        {#if result?.more}<p class="more dim">and {plural(result.more, "more file")}</p>{/if}
      </div>
      {#if git}
        <div class="gitline">
          <Icon name="branch" size={14} /><span class="kdp-mono">{git.branch}</span>
          {#if git.dirty > 0}<span class="warn">· {plural(git.dirty, "file")} not committed</span>{:else if git.dirty === 0}<span class="ok">· clean</span>{/if}
        </div>
      {/if}
    </nav>

    <main class="pane kdp-scroll" bind:this={paneEl} aria-label="The change" aria-busy={loading}>
      {#if loading && !result}
        <p class="state"><Icon name="spinner" spin />Reading the changes…</p>
      {:else if error}
        <div class="kdp-note error" role="alert"><Icon name="close" /><span>{error}</span></div>
      {:else if result && !files.length}
        <p class="state">{emptyLine}</p>
        {#each emptyNotes as n (n)}<p class="note">{n}</p>{/each}
      {:else if file}
        <div class="fh">
          <Icon name="file" size={16} />
          <span class="fname kdp-mono">{file.old ? `${file.old} → ` : ""}{file.path}</span>
          {#if !file.binary}<span class="add">+{file.added}</span><span class="rem">−{file.removed}</span>{/if}
          <span class="dim">{hunks.length ? plural(hunks.length, "change") : ""}</span>
          <span class="fh-acts">
          <!-- reading again on the same scope (Read again, a turn that ended);
               another scope's read says so on the turn line, once -->
          {#if loading && !stale}<Icon name="spinner" size={14} spin />{/if}
          <button type="button" class="kdp-btn small" onclick={() => pickHunk(-1)} disabled={hunks.length < 2 && files.length < 2}><Icon name="chevron-up" size={14} />Previous change<kbd>P</kbd></button>
          <button type="button" class="kdp-btn small cur" onclick={() => pickHunk(1)} disabled={hunks.length < 2 && files.length < 2}><Icon name="chevron-down" size={14} />Next change<kbd>N</kbd></button>
          {#if !file.deleted}
            <button type="button" class="kdp-btn ghost small" onclick={() => openFile(file.path, "editor", session.info?.folder, changeLine(hunks[hunkAt]), toasts)}><Icon name="external" size={14} />Open in editor</button>
          {/if}
          </span>
        </div>
        {#each [...new Set([...notes, ...(file.notes ?? [])])] as n (n)}<p class="note">{n}</p>{/each}
        {#if file.outside}<p class="note">Someone else changed this file too, between Kyro's turns.</p>{/if}
        {#if file.binary}
          <p class="state">A binary file: its change is not shown.</p>
        {:else}
          <div class="diff">
            {#each hunks as h, i (i)}
              <section class="hunk" id={"kdp-hunk-" + i}>
                <button type="button" class={["hh", i === hunkAt && "cur"]} onclick={() => (hunkAt = i)} aria-current={i === hunkAt ? "true" : undefined}>
                  {#if i === hunkAt}<Icon name="chevron-right" size={12} />{/if}change {i + 1} of {hunks.length}{h.line ? ` · line ${h.line.toLocaleString("en-GB")}` : ""}
                </button>
                <DiffLines lines={h.lines} {prose} isNew={!!file.new} />
              </section>
            {/each}
            {#if file.cut}<p class="note">{plural(file.cut, "more changed line")} left out: open the file to see them.</p>{/if}
          </div>
        {/if}
      {/if}
    </main>
  </div>

  <footer class="keys" aria-label="Keys">
    <span><kbd>← →</kbd> file</span>
    <span><kbd>N</kbd><kbd>P</kbd> change</span>
    <span><kbd>T</kbd> this turn</span>
    <span><kbd>E</kbd> earlier</span>
    <span><kbd>S</kbd> session</span>
    <span><kbd>U</kbd> not committed</span>
    <span><kbd>R</kbd> read again</span>
    <span><kbd>Esc</kbd> back</span>
  </footer>
  <ToastStack {toasts} />
</div>

<style>
  .cv {
    container-type: inline-size;
    position: relative;
    height: 100%;
    min-height: 0;
    display: flex;
    flex-direction: column;
    background: var(--p-bg);
  }
  .cv:focus {
    outline: none;
  }
  .head {
    min-height: 56px;
    flex: none;
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 8px 10px;
    padding: 8px 16px 8px 12px;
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
  .summary {
    font: 400 13px/18px var(--p-ui);
    color: var(--p-text-2);
    white-space: nowrap;
  }
  .grow {
    flex: 1;
  }
  .add {
    color: var(--p-ok);
  }
  .rem {
    color: var(--p-bad);
  }
  .dim {
    color: var(--p-text-3);
  }
  .warn {
    color: var(--p-warn);
  }
  .ok {
    color: var(--p-ok);
  }
  .scopes {
    flex: none;
    display: flex;
    gap: 4px;
    padding: 0 16px;
    border-bottom: 1px solid var(--p-line-soft);
    overflow-x: auto;
  }
  .turns-btn {
    anchor-name: --kdp-turns;
  }
  .menu {
    position: fixed;
    position-anchor: --kdp-turns;
    inset: auto;
    top: anchor(bottom);
    left: anchor(left);
    margin: 4px 0 0;
    min-width: 300px;
    max-width: min(520px, calc(100vw - 32px));
    max-height: 60vh;
    overflow: auto;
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
    flex-direction: column;
    gap: 2px;
    padding: 7px 10px;
    border: 0;
    border-radius: 7px;
    background: transparent;
    text-align: left;
    margin: 0;
  }
  .mi:hover,
  .mi.cur {
    background: var(--p-s3);
  }
  .mt {
    font: 400 13px/18px var(--p-ui);
    color: var(--p-text);
  }
  .mm {
    font: 400 12px/16px var(--p-ui);
    color: var(--p-text-3);
  }
  .turnline {
    flex: none;
    margin: 0;
    padding: 8px 24px;
    display: flex;
    align-items: center;
    gap: 12px;
    min-width: 0;
    font: 400 12.5px/18px var(--p-ui);
    color: var(--p-text-2);
    border-bottom: 1px solid var(--p-line-soft);
    white-space: nowrap;
  }
  .tl {
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .caveat {
    margin-left: auto;
    flex: 0 1 auto;
    min-width: 0;
    display: inline-flex;
    align-items: center;
    gap: 5px;
    color: var(--p-text-3);
  }
  .body {
    flex: 1;
    min-height: 0;
    display: flex;
  }
  /* another scope is being read: what shows is the last one's */
  .body.stale {
    opacity: 0.5;
  }
  .files {
    width: 280px;
    flex: none;
    background: var(--p-s1);
    border-right: 1px solid var(--p-line-soft);
    padding: 12px 8px;
    display: flex;
    flex-direction: column;
    gap: 4px;
  }
  .fhead {
    display: flex;
    justify-content: space-between;
    align-items: center;
    padding: 0 8px 4px;
    font: 500 12px/16px var(--p-ui);
  }
  .flist {
    display: flex;
    flex-direction: column;
    gap: 2px;
    flex: 1;
  }
  .frow {
    position: relative;
    display: flex;
    align-items: center;
    gap: 8px;
    height: 34px;
    padding: 0 10px 0 14px;
    border: 0;
    border-radius: 8px;
    background: transparent;
    color: var(--p-text);
    text-align: left;
    font: 400 12.5px/1 var(--p-mono);
    min-width: 0;
  }
  .frow:hover {
    background: var(--p-s3);
  }
  .frow.sel {
    background: var(--p-sel);
  }
  .letter {
    width: 18px;
    height: 18px;
    flex: none;
    border-radius: 4px;
    background: var(--p-s3);
    color: var(--p-text-3);
    font: 700 12px/18px var(--p-mono);
    text-align: center;
  }
  .letter.add {
    background: var(--p-ok-bg);
    color: var(--p-ok);
  }
  .letter.del {
    background: var(--p-bad-bg);
    color: var(--p-bad);
  }
  .letter.move {
    color: var(--p-accent);
  }
  .letter.warn {
    color: var(--p-warn);
  }
  .fpath {
    flex: 1;
    min-width: 0;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
    direction: rtl;
    text-align: left;
  }
  .more {
    margin: 4px 10px;
    font: 400 12px/16px var(--p-ui);
  }
  .gitline {
    margin-top: auto;
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 6px;
    padding: 10px 8px 2px;
    border-top: 1px solid var(--p-line-soft);
    font: 400 12px/16px var(--p-ui);
    color: var(--p-text-2);
  }
  .gitline .kdp-mono {
    font-size: 12px;
  }
  .pane {
    flex: 1;
    min-width: 0;
    padding: 16px 24px 24px;
    display: flex;
    flex-direction: column;
    gap: 10px;
  }
  .state {
    margin: 0;
    display: flex;
    align-items: center;
    gap: 8px;
    font: 400 13px/20px var(--p-ui);
    color: var(--p-text-2);
  }
  .note {
    margin: 0;
    font: 400 12.5px/18px var(--p-ui);
    color: var(--p-text-2);
  }
  .fh {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 8px 10px;
    font: 400 13px/18px var(--p-ui);
    color: var(--p-text-2);
  }
  .fname {
    font-size: 13px;
    font-weight: 600;
    color: var(--p-text);
    overflow-wrap: anywhere;
  }
  .fh-acts {
    margin-left: auto;
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 8px;
  }
  /* the way on (Next change) is marked while it can be taken */
  .fh .cur:not(:disabled) {
    border-color: var(--p-cyan);
  }
  .diff {
    background: var(--p-code-box);
    border: 1px solid var(--p-line-soft);
    border-radius: 10px;
    overflow-x: auto;
  }
  .hunk {
    content-visibility: auto;
    contain-intrinsic-size: auto 300px;
  }
  .hh {
    display: flex;
    align-items: center;
    gap: 4px;
    width: 100%;
    min-width: max-content;
    padding: 6px 12px;
    border: 0;
    border-top: 1px solid var(--p-line-soft);
    background: var(--p-s1);
    color: var(--p-text-3);
    font: 500 12px/16px var(--p-mono);
    text-align: left;
  }
  .hunk:first-child .hh {
    border-top: 0;
  }
  .hh.cur {
    color: var(--p-cyan-text);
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
    gap: 4px;
  }
  @container (max-width: 1100px) {
    .head .kdp-btn {
      padding: 0 8px;
    }
  }
  @container (max-width: 860px) {
    .body {
      flex-direction: column;
    }
    .files {
      width: auto;
      max-height: 36%;
      border-right: 0;
      border-bottom: 1px solid var(--p-line-soft);
    }
  }
</style>
