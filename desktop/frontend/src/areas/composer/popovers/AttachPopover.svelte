<script lang="ts">
  // The Attach popover (design spec 6d): the project's files by search
  // (Enter attaches; #20-45 attaches only those lines), the system's file
  // dialog, a picture, the clipboard, a capture of part of the screen, a
  // long text, a command (kept from Kyro with !!), your editor, and the
  // limits.
  import { onMount } from "svelte";
  import type { Session } from "../../../lib/session/store.svelte";
  import Icon from "../../../lib/ui/Icon.svelte";
  import Kbd from "../../../lib/ui/Kbd.svelte";
  import Toggle from "../../../lib/ui/Toggle.svelte";
  import { bytes } from "../format";
  import { host } from "../host.svelte";
  import FileRows from "../parts/FileRows.svelte";
  import { fuzzy, splitRange, type FileRow } from "../text";

  let {
    session,
    model,
    pictureMax,
    canShell,
    onclose,
    onmention,
    onpaths,
    onclipboard,
    onpaste,
    onshell,
    oneditor,
    onnote,
  }: {
    session: Session;
    model?: string;
    pictureMax?: number;
    canShell: boolean;
    onclose: () => void;
    onmention: (path: string, range?: string, detail?: string) => void;
    onpaths: (paths: string[]) => Promise<void>;
    onclipboard: () => Promise<void>;
    onpaste: (text: string) => Promise<void>;
    onshell: (keep: boolean) => void;
    oneditor: () => void;
    onnote: (text: string, level?: "info" | "warn" | "error") => void;
  } = $props();

  const uid = Math.random().toString(36).slice(2, 8);
  let q = $state("");
  let input = $state<HTMLInputElement>();
  let rows = $state<FileRow[]>([]);
  let sel = $state(0);
  let looking = $state(false);
  let keep = $state(false);
  let clip = $state<{ kind: "picture" | "text" | "empty"; url?: string; size?: string } | undefined>();
  let long = $state(false);
  let longText = $state("");
  const folder = $derived((session.t.state.status?.folder || session.info.folder || "").split(/[\\/]/).filter(Boolean).pop() ?? "");

  onMount(() => {
    input?.focus();
    void peekClipboard();
    return () => clip?.url && URL.revokeObjectURL(clip.url);
  });

  // What the clipboard holds, for the row's right side (a picture's
  // thumbnail and size, "Text" or "Empty"); a browser that does not let
  // the page read it says nothing.
  async function peekClipboard() {
    try {
      // only when the page may read it already: never ask for it just to look
      const p = await navigator.permissions.query({ name: "clipboard-read" as PermissionName });
      if (p.state !== "granted") return;
      const items = await navigator.clipboard.read();
      for (const it of items) {
        const type = it.types.find((t) => t.startsWith("image/"));
        if (type) {
          const blob = await it.getType(type);
          const url = URL.createObjectURL(blob);
          const img = new Image();
          img.src = url;
          await img.decode().catch(() => {});
          clip = { kind: "picture", url, size: img.naturalWidth ? `Picture ${img.naturalWidth}×${img.naturalHeight}` : "Picture" };
          return;
        }
        if (it.types.includes("text/plain")) {
          clip = { kind: "text" };
          return;
        }
      }
      clip = { kind: "empty" };
    } catch {
      clip = undefined;
    }
  }

  let n = 0;
  $effect(() => {
    const query = splitRange(q.trim()).path;
    const mine = ++n;
    looking = true;
    const t = setTimeout(async () => {
      try {
        const got = await host.backend.complete(session.id, "file", query);
        if (mine !== n) return;
        rows = got
          .map((c) => ({ c, f: fuzzy(c.value, query) }))
          .filter((x) => x.f)
          .sort((a, b) => a.f!.score - b.f!.score)
          .slice(0, 8)
          .map(({ c, f }) => ({ path: c.value, hits: f!.hits, detail: c.detail && /^(\d[\d.,]*\s?(B|KB|MB|GB)|image)$/i.test(c.detail) ? c.detail : undefined }));
        sel = 0;
      } catch {
        if (mine === n) rows = [];
      } finally {
        if (mine === n) looking = false;
      }
    }, 60);
    return () => clearTimeout(t);
  });

  function pick(i: number) {
    const r = rows[i];
    if (!r) return;
    onmention(r.path, splitRange(q.trim()).range, r.detail);
    q = "";
    input?.focus();
  }

  function key(e: KeyboardEvent) {
    if (e.key === "ArrowDown" || e.key === "ArrowUp") {
      e.preventDefault();
      if (rows.length) sel = (sel + (e.key === "ArrowDown" ? 1 : -1) + rows.length) % rows.length;
    } else if (e.key === "Enter") {
      e.preventDefault();
      pick(sel);
    }
  }

  async function files(pictures: boolean) {
    const paths = await host.backend.pickFiles({
      title: pictures ? "Attach a picture" : "Attach files",
      multiple: !pictures,
      filters: pictures ? [{ name: "Pictures", pattern: "*.png;*.jpg;*.jpeg;*.gif;*.webp" }] : undefined,
    });
    if (!paths.length) return;
    onclose();
    await onpaths(paths);
  }

  async function clipboard() {
    onclose();
    await onclipboard();
  }

  function capture() {
    onclose();
    onnote("Press Win Shift S to capture part of the screen, then Ctrl V in the message box.", "info");
  }

  async function attachLong() {
    if (!longText.trim()) return;
    await onpaste(longText);
    longText = "";
    long = false;
    onclose();
  }

  const title = $derived(q.trim() ? "Matches" : "Files");
</script>

{#if long}
  <div class="long kd-unfold">
    <div class="lhead"><button type="button" class="back" aria-label="Back" onclick={() => (long = false)}><Icon name="chevron-left" size={16} /></button><h2>Long text</h2></div>
    <label class="sr-only" for="kdc-long-{uid}">Long text</label>
    <!-- svelte-ignore a11y_autofocus -->
    <textarea id="kdc-long-{uid}" bind:value={longText} placeholder="Paste or write the text; it goes with your message whole" autofocus></textarea>
    <div class="btns"><button type="button" class="secondary" onclick={() => (long = false)}>Cancel</button><button type="button" class="primary" disabled={!longText.trim()} onclick={attachLong}>Attach</button></div>
  </div>
{:else}
  <label class="search">
    <Icon name="at" size={16} />
    <span class="sr-only">Search project files</span>
    <input
      bind:this={input}
      bind:value={q}
      placeholder="Search project files"
      spellcheck="false"
      role="combobox"
      aria-expanded={rows.length > 0}
      aria-controls="kdc-attach-files-{uid}"
      aria-activedescendant={rows.length ? `kdc-attach-files-${uid}-${sel}` : undefined}
      onkeydown={key} />
    <Kbd keys="@" />
  </label>
  <div class="cap"><span>{title}</span><span class="folder">{folder}</span></div>
  {#if rows.length}
    <FileRows id="kdc-attach-files-{uid}" {rows} selected={sel} label="Project files" onpick={pick} onhover={(i) => (sel = i)} />
  {:else}
    <div class="none">
      {#if looking}<Icon name="spinner" size={14} class="kd-spin" />Looking for files…{:else if q.trim()}No file matches “{q.trim()}”.{:else}No files found.{/if}
    </div>
  {/if}
  <p class="foot">Enter attaches · add #20-45 to attach only those lines · folders: pick files inside</p>
  <div class="sep" role="separator"></div>
  <button type="button" class="item" onclick={() => files(false)}><Icon name="file" size={16} /><span>Files…</span><Kbd keys="Ctrl+U" /></button>
  <button type="button" class="item" onclick={() => files(true)}><Icon name="image" size={16} /><span>Picture…</span><span class="hint">png, jpg, gif, webp</span></button>
  <button type="button" class="item" onclick={clipboard}>
    <Icon name="clipboard" size={16} /><span class="nowrap">Paste from the clipboard</span>
    {#if clip?.kind === "picture"}
      <img class="thumb" src={clip.url} alt="" /><span class="hint">{clip.size}</span>
    {:else if clip}
      <span class="hint">{clip.kind === "text" ? "Text" : "Empty"}</span>
    {:else}
      <Kbd keys="Ctrl+V" />
    {/if}
  </button>
  <button type="button" class="item" onclick={capture}><Icon name="capture" size={16} /><span>Capture part of the screen</span></button>
  <button type="button" class="item" onclick={() => (long = true)}><Icon name="text" size={16} /><span>Long text…</span></button>
  <div class="sep" role="separator"></div>
  <div class="shellrow">
    <button type="button" class="item" disabled={!canShell} title={canShell ? undefined : "Wait for Kyro to finish first."} onclick={() => onshell(keep)}
      ><Icon name="terminal" size={16} class="term" /><span class="nowrap">Run a command</span><Kbd keys={keep ? "!!" : "!"} /></button>
    <span class="keep" id="kdc-keep-a-{uid}">Keep it from Kyro</span>
    <Toggle bind:checked={keep} label="Keep it from Kyro" />
  </div>
  <button type="button" class="item" onclick={oneditor}><Icon name="pen" size={16} /><span>Write in your editor</span><Kbd keys="Ctrl+G" /></button>
  <p class="limits">
    Text up to 200 KB · pictures up to {pictureMax ? bytes(pictureMax) : "20 MB"}, sent at most 2000 px wide · the vision model describes pictures when {model || "the model"} cannot see
  </p>
{/if}

<style>
  .search {
    display: flex;
    align-items: center;
    gap: 8px;
    height: 36px;
    padding: 0 6px 0 10px;
    border-radius: var(--r-btn);
    background: var(--bg);
    border: 1px solid var(--line-strong);
    color: var(--text-3);
  }
  .search:focus-within {
    border-color: var(--cyan);
    box-shadow: 0 0 0 1px var(--cyan);
  }
  .search input {
    flex: 1;
    min-width: 0;
    border: 0;
    outline: 0;
    background: transparent;
    color: var(--text);
    font: 400 13px/1 var(--font);
    padding: 0;
  }
  .cap {
    display: flex;
    align-items: center;
    padding: 8px 10px 4px;
    font: 600 11px/16px var(--font);
    letter-spacing: 0.06em;
    text-transform: uppercase;
    color: var(--text-3);
  }
  .folder {
    margin-left: auto;
    font: 400 12px/16px var(--font);
    letter-spacing: 0;
    text-transform: none;
  }
  .none {
    display: flex;
    align-items: center;
    gap: 8px;
    padding: 6px 10px;
    font: 400 13px/18px var(--font);
    color: var(--text-2);
  }
  .foot {
    padding: 6px 10px 2px;
    font: 400 12px/17px var(--font);
    color: var(--text-3);
  }
  .sep {
    height: 1px;
    background: var(--line-soft);
    margin: 6px 4px;
  }
  .item {
    display: flex;
    align-items: center;
    gap: 10px;
    height: 32px;
    padding: 0 10px;
    border: 0;
    border-radius: 7px;
    background: transparent;
    color: var(--text);
    font: 400 13px/1 var(--font);
    text-align: left;
    width: 100%;
  }
  .item:hover:not(:disabled) {
    background: var(--surface-3);
  }
  .item:disabled {
    opacity: 0.45;
  }
  .item > :global(svg) {
    color: var(--text-2);
    flex: none;
  }
  .item > :global(svg.term) {
    color: var(--ok);
  }
  .item > span:not(.hint) {
    flex: 1;
  }
  .nowrap {
    white-space: nowrap;
  }
  .hint {
    font: 400 12px/1 var(--font);
    color: var(--text-3);
    white-space: nowrap;
  }
  .thumb {
    width: 32px;
    height: 20px;
    border-radius: 3px;
    object-fit: cover;
    box-shadow: inset 0 0 0 1px var(--line);
    flex: none;
  }
  .shellrow {
    display: flex;
    align-items: center;
    gap: 8px;
    padding-right: 10px;
  }
  .shellrow .item {
    flex: 1;
    min-width: 0;
  }
  .shellrow .item > span {
    flex: 0 1 auto;
  }
  .keep {
    font: 400 12px/16px var(--font);
    color: var(--text-2);
    white-space: nowrap;
  }
  .limits {
    margin-top: 6px;
    padding: 8px 10px 2px;
    border-top: 1px solid var(--line-soft);
    font: 400 12px/17px var(--font);
    color: var(--text-3);
  }
  .long {
    display: flex;
    flex-direction: column;
    gap: 8px;
  }
  .lhead {
    display: flex;
    align-items: center;
    gap: 6px;
  }
  .lhead h2 {
    font: 600 14px/20px var(--font);
  }
  .back {
    width: 28px;
    height: 28px;
    border: 0;
    border-radius: var(--r-btn);
    background: transparent;
    color: var(--text-2);
    display: inline-flex;
    align-items: center;
    justify-content: center;
  }
  .long textarea {
    height: 240px;
    resize: vertical;
    padding: 8px 10px;
    border-radius: var(--r-btn);
    border: 1px solid var(--line-strong);
    background: var(--bg);
    color: var(--text);
    font: 400 12.5px/20px var(--mono);
  }
  .btns {
    display: flex;
    justify-content: flex-end;
    gap: 8px;
  }
  .primary,
  .secondary {
    height: 32px;
    padding: 0 14px;
    border-radius: var(--r-btn);
    font: 500 13px/1 var(--font);
  }
  .primary {
    border: 0;
    background: var(--cyan);
    color: var(--on-cyan);
    font-weight: 600;
  }
  .primary:disabled {
    opacity: 0.45;
  }
  .secondary {
    border: 1px solid var(--line);
    background: var(--surface-3);
    color: var(--text);
  }
</style>
