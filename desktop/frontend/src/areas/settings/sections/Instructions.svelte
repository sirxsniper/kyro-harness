<script lang="ts">
  // Instructions and memory (SettingsExtensions board, lower half): your
  // KYRO.md and the project's (add a line, open in your editor, show what
  // Kyro reads, /init), the project's memory notes (add, change, delete with
  // an inline confirm: desktop.memory) and the guides.
  import { settings } from "../ctx.svelte";
  import type { EngineFile } from "../../../lib/contract";
  import Icon from "../ui/Icon.svelte";
  import NeedSession from "../ui/NeedSession.svelte";
  import { seen } from "../ui/seen";
  import { count } from "../ui/words";

  const ctx = settings();
  const { engine, backend } = ctx;
  let visible = $state(false);
  let shown = $state<Record<string, string>>({});
  let confirm = $state("");
  let editing = $state("");
  let editText = $state("");
  let memo = $state("");

  $effect(() => {
    if (visible && engine.usable && !engine.ext) void engine.loadExt();
  });

  const project = $derived(ctx.folder.split(/[\\/]/).pop() ?? "");
  const files = $derived<{ key: string; pick: string; title: string; where: string; which: EngineFile }[]>([
    { key: "yours", pick: "Your instructions", title: "Your instructions", where: "KYRO.md · every project", which: "instructions" },
    ...(ctx.folder ? [{ key: "project", pick: "This project's instructions", title: "This project's instructions", where: "KYRO.md · " + project, which: "project_instructions" as const }] : []),
  ]);

  const notes = $derived(engine.ext?.memory ?? []);
  const guides = $derived(engine.ext?.guides ?? []);

  async function show(f: (typeof files)[number]) {
    const r = await engine.command("instr-" + f.key, "instructions", "", [{ pick: f.pick }, { pick: "Show" }], { quiet: true });
    shown[f.key] = r.printed.at(-1) ?? r.said.at(-1)?.text ?? "Nothing written yet.";
  }

  function addLine(f: (typeof files)[number]) {
    void engine.command("instr-" + f.key, "instructions", "", [{ pick: f.pick }, { pick: "Add a line" }]);
  }

  async function edit(f: (typeof files)[number]) {
    try {
      await backend.openEngineFile({ which: f.which, folder: ctx.folder || undefined });
      engine.say("instr-" + f.key, "Opened in your editor. Kyro reads it again at your next message.", "info");
    } catch (e) {
      engine.say("instr-" + f.key, e instanceof Error ? e.message : String(e), "error");
    }
  }

  async function addMemory(e: SubmitEvent) {
    e.preventDefault();
    if (memo.trim() && (await engine.memory("add", undefined, memo.trim()))) memo = "";
  }

  async function saveEdit(id: string) {
    if (editText.trim() && (await engine.memory("change", id, editText.trim()))) editing = "";
  }

  const day = (t: number) => new Date(t).toLocaleDateString([], { day: "numeric", month: "short" }) + " " + new Date(t).toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" });
</script>

{#if !engine.usable}
  <NeedSession />
{:else}
  {#each files as f (f.key)}
    <div class="group" {@attach seen(() => (visible = true))}>
      <h3 class="caption">{f.title}</h3>
      <div class="card">
        <div class="file">
          <span class="fname"><Icon name="book" size={14} />{f.where}</span>
          {#if f.key === "project"}
            <span class="fpath">AGENTS.md is read too; CLAUDE.md is used when neither exists. A <code>## Checks</code> list sets what the checks run.</span>
          {/if}
        </div>
        {#if shown[f.key] !== undefined}
          <pre class="pre">{shown[f.key]}</pre>
        {/if}
        <div class="foot plain">
          <button type="button" class="btn small" disabled={engine.busy !== ""} onclick={() => addLine(f)}><Icon name="plus" size={14} />Add a line</button>
          <button type="button" class="btn small" onclick={() => edit(f)}><Icon name="pen" size={14} />Open in your editor</button>
          <button type="button" class="btn ghost small" disabled={engine.busy !== ""} onclick={() => show(f)}><Icon name="eye" size={14} />Show what Kyro reads</button>
          {#if f.key === "project"}
            <button type="button" class="btn ghost small" disabled={engine.busy !== ""} onclick={() => engine.command("instr-project", "init")}>
              <Icon name="sparkle" size={14} />Write KYRO.md for this project
            </button>
          {/if}
          {#if engine.said["instr-" + f.key]}<span class={["saved", engine.said["instr-" + f.key].level]} role="status">{engine.said["instr-" + f.key].text}</span>{/if}
        </div>
      </div>
    </div>
  {/each}

  <div class="group">
    <div class="caption-row">
      <h3 class="caption">Memory</h3>
      <!-- what a change said, beside the caption: the add field keeps its width -->
      {#if engine.said.memory}<span class={["saved", engine.said.memory.level]} role="status">{engine.said.memory.text}</span>{/if}
      <span class="meta">{count(notes.length, "note")} for {project || "this project"}</span>
    </div>
    <div class="card">
      {#if !engine.ext}
        <div class="skeleton" aria-busy="true"></div>
      {:else}
        {#each notes as n (n.id)}
          <div class="item note">
            <Icon name="note" size={14} />
            <div class="item-main">
              {#if editing === n.id}
                <form
                  class="edit"
                  onsubmit={(e) => {
                    e.preventDefault();
                    void saveEdit(n.id);
                  }}>
                  <label class="grow"><span class="sr">The note</span><textarea class="input area" rows="2" bind:value={editText}></textarea></label>
                  <div class="row-btns">
                    <button type="button" class="btn small" onclick={() => (editing = "")}>Cancel</button>
                    <button type="submit" class="btn primary small" disabled={!editText.trim()}>Save</button>
                  </div>
                </form>
              {:else}
                <span class="ntext">{n.text}</span>
                <span class="item-sub num">{day(n.saved)}</span>
              {/if}
            </div>
            {#if confirm === n.id}
              <div class="item-acts kd-unfold" role="group" aria-label="Delete this memory?">
                <span class="ask">Delete this memory?</span>
                <button
                  type="button"
                  class="btn danger-solid small"
                  onclick={() => {
                    confirm = "";
                    void engine.memory("delete", n.id);
                  }}>Delete it</button>
                <button type="button" class="btn small" onclick={() => (confirm = "")}>Keep it</button>
              </div>
            {:else if editing !== n.id}
              <div class="item-acts">
                <button
                  type="button"
                  class="btn ghost small"
                  onclick={() => {
                    editing = n.id;
                    editText = n.text;
                  }}>Change</button>
                <button type="button" class="btn ghost small" onclick={() => (confirm = n.id)}>Delete</button>
              </div>
            {/if}
          </div>
        {:else}
          <div class="empty-line">Kyro remembers nothing about this project yet.</div>
        {/each}
      {/if}
      <form class="foot" onsubmit={addMemory}>
        <label class="grow">
          <span class="sr">A memory</span>
          <input class="input full" placeholder="One or two sentences Kyro should keep in mind here" bind:value={memo} />
        </label>
        <button type="submit" class="btn primary small" disabled={!memo.trim()}><Icon name="plus" size={14} />Add a memory</button>
      </form>
    </div>
  </div>

  <div class="group">
    <div class="caption-row">
      <h3 class="caption">Guides</h3>
      <span class="meta">{guides.length ? count(guides.length, "guide") : ""}</span>
    </div>
    <div class="card">
      {#each guides as g (g.file)}
        <div class="item slim">
          <Icon name="compass" />
          <span class="gn">{g.name}</span>
          <span class="item-sub grow">{g.when}</span>
          <span class="src">{g.source === "user" ? "yours" : g.source === "project" ? "this project" : g.source}</span>
        </div>
      {/each}
      <div class="info-line">
        <Icon name="info" size={14} />
        <span>Guides fire on a prompt, on files, a command, a failure, a phase or the finish. Kyro's own guidance is built in and cannot be turned off.</span>
      </div>
    </div>
  </div>
{/if}

<style>
  .file {
    display: flex;
    flex-direction: column;
    gap: 4px;
    padding: 12px 16px 4px;
  }
  .fname {
    display: inline-flex;
    align-items: center;
    gap: 8px;
    font: 600 13px/18px var(--k-font);
  }
  .fpath {
    font: 400 12.5px/18px var(--k-font);
    color: var(--k-text2);
  }
  .pre {
    margin: 4px 16px;
    padding: 12px;
    border-radius: 8px;
    background: var(--k-bg);
    border: 1px solid var(--k-line-soft);
    font: 400 12.5px/20px var(--k-mono);
    color: var(--k-text2);
    white-space: pre-wrap;
    overflow-wrap: anywhere;
    max-height: 220px;
    overflow: auto;
  }
  .note {
    flex-wrap: nowrap;
    align-items: flex-start;
    color: var(--k-light);
  }
  .note > :global(svg) {
    margin-top: 3px;
  }
  .ntext {
    font: 400 13.5px/20px var(--k-font);
    color: var(--k-text);
    overflow-wrap: anywhere;
  }
  .ask {
    font: 500 12.5px/1 var(--k-font);
    color: var(--k-text2);
    margin-right: 4px;
  }
  .edit {
    display: flex;
    flex-direction: column;
    gap: 6px;
  }
  .row-btns {
    display: flex;
    gap: 6px;
    justify-content: flex-end;
  }
  .area {
    height: auto;
    padding: 6px 10px;
    line-height: 20px;
    resize: vertical;
    width: 100%;
  }
  .grow {
    flex: 1 1 260px;
    display: flex;
    min-width: 0;
  }
  .full {
    width: 100%;
  }
  .item.slim {
    min-height: 44px;
    gap: 12px;
    flex-wrap: nowrap;
    color: var(--k-text3);
  }
  .gn {
    font: 500 13px/18px var(--k-font);
    color: var(--k-text);
    flex: none;
  }
</style>
