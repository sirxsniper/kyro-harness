<script lang="ts">
  // The right panel's Changes tab (design spec 5f): every file this session
  // changed with its counts (a click opens it in the Changes view), the
  // folder's git, and the Changes view, Undo last turn, Ask for a review.
  import Icon from "../Icon.svelte";
  import { desktop, runCommand } from "../lib/commands";
  import { plural } from "../lib/format";
  import { navigate, type Toasts } from "../lib/host.svelte";
  import { fileLetter, knowsLetter, rememberLetters } from "../lib/letters";
  import type { Session } from "../../../lib/session/store.svelte";

  let { session, toasts }: { session: Session; toasts: Toasts } = $props();

  const desk = $derived(session.t.state.desktop);
  const changed = $derived(desk?.changed ?? []);
  const git = $derived(desk?.git);
  const working = $derived(session.status?.state === "working");

  // The session's list has no letters (A new, D deleted, M changed): they
  // come with a Changes read, made once for the paths the tab does not
  // know yet (again when a new one comes), not while Kyro works.
  let learned = $state(0);
  let asked = "";
  $effect(() => {
    const unknown = changed.filter((c) => !knowsLetter(c.path)).map((c) => c.path);
    const key = unknown.join("|");
    if (!unknown.length || working || key === asked) return;
    asked = key;
    void desktop(session, { type: "desktop.changes", args: "session" }).then((r) => {
      if (!r) return;
      rememberLetters(r.files);
      learned++;
    });
  });

  async function undo() {
    const ack = await runCommand(session, "undo", undefined, toasts);
    if (ack) toasts.show({ title: "Restored the last turn's files", level: "ok", action: { label: "Redo", run: () => void runCommand(session, "redo", undefined, toasts) } });
  }

  async function review() {
    const files = changed.map((c) => (/\s/.test(c.path) ? `"${c.path}"` : c.path)).join(" ");
    const ack = await runCommand(session, "review", files, toasts);
    if (ack) navigate("conversation");
  }
</script>

<section class="changed kdp-unfold" aria-labelledby="kdp-changed-h">
  <div class="kdp-head">
    <h2 class="kdp-caps" id="kdp-changed-h">Changed</h2>
    <span class="kdp-meta">{changed.length ? plural(changed.length, "file") : ""}</span>
  </div>
  {#each changed as c (c.path)}
    {const letter = $derived((void learned, fileLetter(c.path)))}
    <button type="button" class="file" title={c.path} onclick={() => navigate("changes", { path: c.path, scope: "session" })}>
      <span class={["letter", letter.tone]} title={letter.word}>{letter.letter}</span>
      <span class="path"><bdi>{c.path}</bdi></span>
      {#if c.binary}
        <span class="kdp-meta">binary</span>
      {:else}
        {#if c.added}<span class="add">+{c.added}</span>{/if}
        {#if c.removed}<span class="rem">−{c.removed}</span>{/if}
      {/if}
    </button>
  {:else}
    <p class="empty">This session changed no files yet.</p>
  {/each}
</section>

<section class="git kdp-unfold" aria-labelledby="kdp-git-h">
  <h2 class="kdp-caps" id="kdp-git-h">Git</h2>
  {#if git}
    <div class="gitline">
      <span class="branch kdp-mono"><Icon name="branch" size={14} />{git.branch}</span>
      {#if git.dirty < 0}
        <span class="dim">reading…</span>
      {:else if git.dirty === 0}
        <span class="ok"><Icon name="check" size={14} />clean</span>
      {:else}
        <span class="warn"><Icon name="warn" size={14} />{plural(git.dirty, "file")} not committed</span>
      {/if}
    </div>
  {:else}
    <p class="empty">Not a git folder: undo and the changes of earlier turns come from Kyro's own snapshots.</p>
  {/if}
</section>

<div class="acts kdp-unfold">
  <button type="button" class="kdp-btn wide" onclick={() => navigate("changes", { scope: "turn" })}>
    <Icon name="changes" size={16} /><span class="grow">Open the Changes view</span><kbd>Ctrl D</kbd>
  </button>
  <div class="pair">
    <button type="button" class="kdp-btn" disabled={working} title={working ? "Kyro is working; stop it first (Esc)" : undefined} onclick={undo}><Icon name="undo" size={16} />Undo last turn</button>
    <button type="button" class="kdp-btn" disabled={working || !changed.length} onclick={review}><Icon name="agent" size={16} />Ask for a review</button>
  </div>
</div>

<style>
  section {
    display: flex;
    flex-direction: column;
    gap: 6px;
  }
  .git {
    gap: 8px;
  }
  .file {
    display: flex;
    align-items: center;
    gap: 8px;
    height: 34px;
    padding: 0 8px;
    margin: 0 -8px;
    border: 0;
    border-radius: 7px;
    background: transparent;
    color: var(--p-text);
    text-align: left;
    font: 400 12.5px/1 var(--p-mono);
    min-width: 0;
  }
  .file:hover {
    background: var(--p-s3);
  }
  .letter {
    width: 18px;
    height: 18px;
    flex: none;
    border-radius: 4px;
    background: var(--p-s3);
    color: var(--p-text-2);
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
  .path {
    flex: 1;
    min-width: 0;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
    direction: rtl;
    text-align: left;
  }
  .add {
    color: var(--p-ok);
  }
  .rem {
    color: var(--p-bad);
  }
  .gitline {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 6px 10px;
    font: 400 13px/18px var(--p-ui);
    color: var(--p-text-2);
  }
  .gitline > span {
    display: inline-flex;
    align-items: center;
    gap: 5px;
  }
  .branch {
    font-size: 12.5px;
    color: var(--p-text);
  }
  .ok {
    color: var(--p-ok);
  }
  .warn {
    color: var(--p-warn);
  }
  .dim,
  .empty {
    color: var(--p-text-3);
  }
  .empty {
    margin: 0;
    font: 400 13px/20px var(--p-ui);
  }
  .acts {
    display: flex;
    flex-direction: column;
    gap: 8px;
  }
  .wide {
    width: 100%;
    justify-content: flex-start;
    gap: 8px;
  }
  .grow {
    flex: 1;
    text-align: left;
  }
  .pair {
    display: flex;
    gap: 8px;
  }
  .pair .kdp-btn {
    flex: 1;
    min-width: 0;
    padding: 0 8px;
  }
</style>
