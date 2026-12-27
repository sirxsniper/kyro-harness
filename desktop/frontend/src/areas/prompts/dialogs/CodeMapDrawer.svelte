<script lang="ts">
  // The code map (/repomap; Dialogs board): a drawer over the right panel
  // with the project's most used files and what they define, or the map
  // round a path, a word or a symbol. The engine makes the map
  // (run_command repomap); it arrives as a command_output item. Kyro gives
  // the model this map; the model does not see this view. A file or a
  // definition opens in the editor at its line.
  import { onMount } from "svelte";
  import type { Item, TextOrBlob } from "../../../lib/contract";
  import Icon from "../Icon.svelte";
  import { findSession, promptsBackend } from "../app";
  import { baseName } from "../logic";
  import { claimPrompt } from "../held.svelte";

  let { id, session: sid, focus: startFocus, onclose }: { id: number; session: string; focus: string; onclose: () => void } = $props();

  const s = $derived(findSession(sid));
  // svelte-ignore state_referenced_locally
  let focus = $state(startFocus);
  let asked = $state<Set<string> | undefined>();
  let error = $state("");
  let full = $state("");
  let input = $state<HTMLInputElement>();
  let aside = $state<HTMLElement>();

  // The map: the first command_output (or a warning) added since it was asked for.
  const answer = $derived.by(() => {
    const known = asked;
    if (!known || !s) return undefined;
    return s.t.items.find((it) => !known.has(it.id) && (it.kind === "command_output" || (it.kind === "notice" && (it.fields as { level?: string }).level === "warn"))) as Item | undefined;
  });
  const text = $derived.by(() => {
    if (!answer) return "";
    if (answer.kind === "notice") return "";
    const t = (answer.fields as { text?: TextOrBlob }).text;
    return full || (typeof t === "string" ? t : (t?.preview ?? ""));
  });
  const warning = $derived(answer?.kind === "notice" ? String((answer.fields as { text?: string }).text ?? "") : "");
  const map = $derived(parse(text));
  const folder = $derived(s?.status?.folder || s?.info.folder || "");

  // The map is this drawer's: the conversation leaves its output out (it
  // printed the whole map at the tile's column, said twice).
  $effect(() => {
    if (answer?.kind === "command_output") claimPrompt(answer.id);
  });

  $effect(() => {
    // A map longer than the window keeps: its file, read once.
    const t = answer && answer.kind === "command_output" ? (answer.fields as { text?: TextOrBlob }).text : undefined;
    if (t && typeof t !== "string" && t.blob && !full) {
      fetch("/kd/blob/" + t.blob)
        .then((r) => (r.ok ? r.text() : ""))
        .then((x) => (full = x))
        .catch(() => {});
    }
  });

  interface MapFile {
    path: string;
    users: string;
    defs: { line: number; sig: string }[];
  }

  function parse(t: string): { head: string; notes: string[]; files: MapFile[] } {
    const lines = t.replace(/\r/g, "").split("\n");
    const out = { head: lines[0] ?? "", notes: [] as string[], files: [] as MapFile[] };
    for (const l of lines.slice(1)) {
      if (!l.trim()) continue;
      if (l.startsWith("[")) {
        out.notes.push(l);
        continue;
      }
      if (/^\s/.test(l)) {
        const d = /^\s+(\d+):\s*(.*)$/.exec(l);
        const f = out.files[out.files.length - 1];
        if (f) f.defs.push(d ? { line: Number(d[1]), sig: d[2] } : { line: 0, sig: l.trim() });
        continue;
      }
      const m = /^(.*?)(?: \((used by [^)]*)\))?$/.exec(l);
      out.files.push({ path: m?.[1] ?? l, users: m?.[2] ?? "", defs: [] });
    }
    return out;
  }

  async function ask() {
    if (!s) {
      error = "This session is not running.";
      return;
    }
    error = "";
    full = "";
    asked = new Set(s.t.items.map((it) => it.id));
    const ack = await s.send({ type: "run_command", name: "repomap", args: focus.trim() || undefined }).catch((e) => ({ status: "refused" as const, message: String(e) }));
    if (ack.status === "refused") {
      error = ack.message || "Kyro could not make the map.";
      asked = undefined;
    }
  }

  async function openAt(path: string, line?: number) {
    const b = await promptsBackend();
    await b.openPath({ path, how: "editor", line, root: folder }).catch((e) => (error = String(e)));
  }

  function key(e: KeyboardEvent) {
    if (e.key === "Escape") {
      e.preventDefault();
      e.stopPropagation();
      onclose();
    }
  }

  $effect(() => {
    const el = aside;
    if (!el) return;
    el.addEventListener("keydown", key);
    return () => el.removeEventListener("keydown", key);
  });

  onMount(() => {
    void ask();
    input?.focus();
  });
</script>

<div bind:this={aside} class="drawer kd-drawer" data-kdp="codemap" role="dialog" aria-modal="false" aria-labelledby={"kdp-map-" + id} tabindex="-1">
  <div class="head">
    <span class="icon"><Icon name="map" size={16} /></span>
    <h2 id={"kdp-map-" + id}>Code map</h2>
    <span class="sub">{baseName(folder)}{map.files.length ? " · " + map.files.length + " files" : ""}</span>
    <button type="button" class="kdp-btn icon" aria-label="Close the code map" onclick={onclose}><Icon name="close" size={14} /></button>
  </div>
  <form class="search" onsubmit={(e) => { e.preventDefault(); void ask(); }}>
    <Icon name="search" size={14} />
    <label class="sr-only" for={"kdp-map-q-" + id}>Path, word or symbol</label>
    <input id={"kdp-map-q-" + id} bind:this={input} bind:value={focus} placeholder="Path, word or symbol" autocomplete="off" spellcheck="false" />
  </form>
  <div class="body">
    {#if error}
      <p class="kdp-error" role="alert">{error}</p>
    {:else if warning}
      <p class="warn">{warning}</p>
    {:else if !answer}
      <p class="wait"><Icon name="spinner" size={14} spin />Reading the code…</p>
    {:else}
      {#if map.head}<p class="map-head">{map.head}</p>{/if}
      <ul class="files">
        {#each map.files as f, i (i)}
          <li>
            <button type="button" class="file" title={f.users ? `${f.path} · ${f.users}` : f.path} onclick={() => openAt(f.path)}>{f.path}</button>
            {#if f.defs.length}
              <div class="defs">
                {#each f.defs as d, j (j)}{#if j > 0}<span class="sep">{" · "}</span>{/if}<button type="button" class="def" title={d.line ? `line ${d.line}` : undefined} onclick={() => openAt(f.path, d.line || undefined)}>{d.sig}</button>{/each}
              </div>
            {/if}
          </li>
        {/each}
      </ul>
      {#each map.notes as n, i (i)}<p class="note">{n}</p>{/each}
    {/if}
    <p class="note">Kyro gives the model this map; the model does not see this view.</p>
  </div>
</div>

<style>
  .drawer {
    position: fixed;
    top: var(--kdp-drawer-top, 40px);
    right: 0;
    bottom: var(--kdp-drawer-bottom, 24px);
    z-index: 40;
    width: min(440px, 100vw);
    background: var(--surface-1);
    border-left: 1px solid var(--line);
    box-shadow: var(--shadow-pop);
    display: flex;
    flex-direction: column;
    color: var(--text);
    outline: none;
  }
  .head {
    height: 48px;
    flex: none;
    display: flex;
    align-items: center;
    gap: 8px;
    padding: 0 8px 0 16px;
    border-bottom: 1px solid var(--line-soft);
  }
  .icon {
    display: flex;
    color: var(--cyan);
  }
  h2 {
    margin: 0;
    font: 600 14px/20px var(--font);
    color: var(--cyan-text);
  }
  .sub {
    flex: 1;
    min-width: 0;
    font: 400 12px var(--mono);
    color: var(--text-3);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .search {
    margin: 12px 16px 4px;
    display: flex;
    align-items: center;
    gap: 8px;
    height: 32px;
    padding: 0 10px;
    border-radius: var(--r-btn);
    border: 1px solid var(--line-strong);
    background: var(--bg);
    color: var(--text-3);
  }
  .search input {
    flex: 1;
    min-width: 0;
    border: 0;
    background: transparent;
    color: var(--text);
    font: 400 13px var(--font);
    outline: none;
  }
  .body {
    flex: 1;
    min-height: 0;
    overflow-y: auto;
    padding: 8px 16px 16px;
    display: flex;
    flex-direction: column;
    gap: 8px;
  }
  .map-head,
  .note,
  .wait,
  .warn {
    margin: 0;
    font: 400 12.5px/18px var(--font);
    color: var(--text-3);
  }
  .wait {
    display: flex;
    align-items: center;
    gap: 8px;
    color: var(--text-2);
  }
  .wait :global(svg) {
    color: var(--cyan);
  }
  .warn {
    color: var(--warn-text);
  }
  .files {
    list-style: none;
    margin: 0;
    padding: 0;
    display: flex;
    flex-direction: column;
  }
  .files li {
    padding: 8px 0;
    border-bottom: 1px solid var(--line-soft);
    content-visibility: auto;
    contain-intrinsic-size: auto 48px;
  }
  .file,
  .def {
    border: 0;
    background: transparent;
    padding: 0;
    text-align: left;
    font: 400 13px/20px var(--mono);
    color: var(--text);
    border-radius: 3px;
  }
  .file:hover,
  .def:hover {
    color: var(--cyan-text);
    text-decoration: underline;
  }
  .defs {
    font: 400 12px/18px var(--mono);
    color: var(--text-3);
    overflow-wrap: anywhere;
  }
  .def {
    font: 400 12px/18px var(--mono);
    color: var(--syn-name);
  }
</style>
