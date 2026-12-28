<script lang="ts">
  // Instructions (SettingsExtensions board, lower half): your KYRO.md and
  // the project's (add a line, open in your editor, show what Kyro reads,
  // /init), a row to Memory (its own section now) and the guides.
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
      <span class="meta">{engine.ext ? count(notes.length, "note") : ""}</span>
    </div>
    <div class="card">
      <a
        class="link-row"
        href="#set-memory"
        onclick={(e) => {
          e.preventDefault();
          ctx.go("memory");
        }}>
        <Icon name="memory" />
        <span class="lr-text"
          ><span class="row-label">Memory has its own section</span><span class="row-desc">What Kyro remembers between conversations, the machines it worked on, and its switches.</span></span>
        <Icon name="chevron-right" />
      </a>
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
  .grow {
    flex: 1 1 260px;
    display: flex;
    min-width: 0;
  }
  .link-row {
    display: flex;
    align-items: center;
    gap: 12px;
    min-height: 56px;
    padding: 10px 16px;
    color: var(--k-light);
    text-decoration: none;
    border-radius: 12px;
  }
  .link-row:hover {
    background: var(--k-s3);
  }
  .link-row > :global(svg:last-child) {
    margin-left: auto;
    color: var(--k-text3);
  }
  .lr-text {
    display: flex;
    flex-direction: column;
    gap: 2px;
    min-width: 0;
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
