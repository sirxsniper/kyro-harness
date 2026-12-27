<script lang="ts">
  // Permissions and safety (SettingsSafety board): the default mode, the
  // permission rules (remove), what is always asked, trusted folders, the
  // disaster block, the sandbox and its folders, reserved ports, and what
  // Kyro keeps safe. All the engine's, but the read-only lists.
  import type { PromptOption } from "../../../lib/contract";
  import { settings } from "../ctx.svelte";
  import Icon from "../ui/Icon.svelte";
  import NeedSession from "../ui/NeedSession.svelte";
  import Row from "../ui/Row.svelte";
  import Segmented from "../ui/Segmented.svelte";
  import Toggle from "../ui/Toggle.svelte";
  import { seen } from "../ui/seen";
  import type { IconName } from "../icons";
  import type { Said } from "../engine.svelte";

  const { engine, app, backend } = settings();
  let visible = $state(false);
  let ports = $state<{ list: string[]; message?: string } | undefined>();
  let port = $state("");

  $effect(() => {
    if (!visible || !engine.usable) return;
    if (engine.wants("rules")) engine.list("rules");
    if (engine.wants("trusted")) engine.list("trusted");
    if (engine.wants("sandbox")) engine.list("sandbox");
  });

  $effect(() => {
    if (!visible || ports) return;
    backend.reservedPorts().then(
      (list) => (ports = { list }),
      (e) => (ports = { list: [], message: e instanceof Error ? e.message : String(e) }),
    );
  });

  const mode = $derived(/auto/i.test(engine.value("mode")) ? "Auto" : "Ask");

  // A rule row: "Run git push" with "allow · yours · enter to remove".
  const rules = $derived(
    (engine.lists.rules?.options ?? []).map((o: PromptOption) => {
      const [effect = "", scope = ""] = (o.description ?? "").split(" · ");
      // a command's start, as the engine words it ("`git push*`"): "Run `git push`"
      const cmd = /^`([^`]+)`$/.exec(o.label);
      if (cmd) return { label: o.label, verb: "Run", what: cmd[1].replace(/\*$/, ""), effect: effect.trim(), scope: scope.trim() };
      const m = /^(\S+(?:\s+files\s+matching)?)\s+(.+)$/i.exec(o.label);
      return { label: o.label, verb: m?.[1] ?? "", what: m?.[2] ?? o.label, effect: effect.trim(), scope: scope.trim() };
    }),
  );
  const trusted = $derived((engine.lists.trusted?.options ?? []).map((o: PromptOption) => o.label));
  const extraFolders = $derived.by(() => {
    const o = engine.lists.sandbox?.options.find((x) => /^Extra folders/i.test(x.label));
    const d = o?.description ?? "";
    return /^none\b/i.test(d) || !d ? [] : d.split(",").map((s) => s.trim()).filter(Boolean);
  });
  const sandboxOn = $derived(/^on\b/i.test(engine.value("sandbox")));
  const disasterBlock = $derived(!/^off/i.test(engine.value("disasters")));

  function setFolders(list: string[]) {
    void engine.change("sandbox", [{ pick: "Extra folders" }, { text: list.join(", ") }], { affects: ["sandbox"] });
  }

  async function addFolder() {
    const f = await backend.pickFolder({ title: "A folder sandboxed commands may write to" }).catch(() => "");
    if (f && !extraFolders.includes(f)) setFolders([...extraFolders, f]);
  }

  // What a ports change said, as every row says it (Saved, or why not).
  let portSaid = $state<Said | undefined>();
  let portTimer: ReturnType<typeof setTimeout> | undefined;
  function sayPorts(text: string, level: Said["level"]) {
    portSaid = { text, level };
    clearTimeout(portTimer);
    portTimer = setTimeout(() => (portSaid = undefined), level === "ok" ? 2200 : 8000);
  }

  async function savePorts(list: string[]) {
    try {
      ports = { list: await backend.setReservedPorts(list) };
      sayPorts("Saved", "ok");
      port = "";
    } catch (e) {
      sayPorts(e instanceof Error ? e.message : String(e), "error");
    }
  }

  function addPort(e: SubmitEvent) {
    e.preventDefault();
    const v = port.trim();
    if (!/^\d{1,5}(-\d{1,5})?$/.test(v)) {
      sayPorts("A port, or a range such as 3000-3005.", "warn");
      return;
    }
    if (ports && !ports.list.includes(v)) void savePorts([...ports.list, v]);
  }

  // Always asked (SettingsSafety board): one muted lock for each kind.
  const always: string[] = [
    "Changes one of Kyro's own files",
    "Uses a password or key you typed into the chat",
    "Reads Kyro's own sign-ins or keys",
    "Runs outside the sandbox",
    "Stops a program Kyro did not start",
    "Runs a program as another user or with more rights",
    "Changes a user account",
    "Presses keys or clicks on the desktop",
  ];

  const effectChip = (e: string) => (e === "allow" ? "ok" : e === "deny" ? "bad" : "warn");

  // Add a rule (SettingsSafety board): a command's start, a tool or a file
  // pattern, its effect and scope, read back in words before it is added.
  let adding = $state(false);
  let pattern = $state("");
  let ruleEffect = $state<"allow" | "ask" | "deny">("ask");
  let scope = $state<"yours" | "project" | "local">("yours");
  let addSaid = $state<{ text: string; level: "ok" | "error" } | undefined>();
  let addBusy = $state(false);
  const scopeWords = { yours: "yours", project: "this project", local: "this project, only here" } as const;
  /** "Run docker compose up", "the tool github__create_issue", "files .env*" (desktop_rules.go reads them the same way). */
  const readsAs = $derived.by(() => {
    const w = pattern.trim();
    if (!w) return "";
    if (/^Kind\(|^@/.test(w) || /^[^\s(]+\(.*\)$/.test(w)) return w;
    if (!/\s/.test(w)) {
      if (/__/.test(w) || /^[a-z_]+$/.test(w)) return "the tool " + w;
      if (/^\.|[/\\*]/.test(w)) return "files " + w;
    }
    return "Run " + w;
  });

  async function addRule(e: SubmitEvent) {
    e.preventDefault();
    const s = engine.session;
    if (!s || !pattern.trim() || addBusy) return;
    addBusy = true;
    addSaid = undefined;
    try {
      const ack = await s.send({ type: "desktop.rule", args: pattern.trim(), name: scope, value: { effect: ruleEffect } });
      if (ack.status === "refused") {
        addSaid = { text: ack.message || "That rule was not saved.", level: "error" };
        return;
      }
      pattern = "";
      adding = false;
      engine.say("rules", "Rule added", "ok");
      engine.lists.rules = undefined;
      await engine.refresh();
    } catch (err) {
      addSaid = { text: err instanceof Error ? err.message : String(err), level: "error" };
    } finally {
      addBusy = false;
    }
  }

  /** The words before a rule's pattern ("Run", "Change files matching"), or none when the rule is words only. */
  function ruleParts(label: string): { verb: string; what: string; code: boolean } {
    const tick = /^`(.+)`$/.exec(label);
    if (tick) return { verb: "Run", what: tick[1].replace(/\*$/, ""), code: true };
    const m = /^(\S+(?:\s+files\s+matching)?)\s+(.+)$/i.exec(label);
    if (!m) return { verb: "", what: label, code: /[*/\\()_.:]/.test(label) };
    // a pattern is code; plain words ("editing files in this project") stay words
    const code = /[*/\\()_:`]|\.\w/.test(m[2]) || /^(run|use|change)/i.test(m[1]);
    return { verb: m[1], what: m[2].replace(/^`|`$/g, ""), code };
  }
  const sandboxNote = $derived(
    app.platform === "windows"
      ? "Windows: not enforced yet. Kyro says so in Context."
      : app.platform === "linux"
        ? "Linux holds the model's commands to the project, temp folders and build caches."
        : "macOS holds the model's commands to the project, temp folders and build caches.",
  );
</script>

{#if !engine.usable}
  <NeedSession />
{:else}
  <div class="group" {@attach seen(() => (visible = true))}>
    <h3 class="caption">Mode</h3>
    <div class="card">
      <Row
        label="Default mode"
        desc="The mode new sessions start in. Auto: free hand in the project; asks before deleting, pushing, stopping or system changes."
        note="Bypass is for one session at a time: Shift Tab or Options."
        noteLevel="quiet"
        said={engine.said.mode}>
        <Segmented
          label="Default mode"
          options={[
            { value: "Ask", label: "Ask" },
            { value: "Auto", label: "Auto" },
          ]}
          value={mode}
          busy={engine.busy === "mode"}
          disabled={engine.busy !== "" && engine.busy !== "mode"}
          onchange={(v) => engine.change("mode", [{ pick: v }])} />
      </Row>
    </div>
  </div>

  <div class="group">
    <div class="caption-row">
      <h3 class="caption">Permission rules</h3>
      <span class="meta">{engine.value("rules")}</span>
    </div>
    <div class="card">
      <p class="intro plain">Kyro checks these before it asks you. Answering “Yes, and don't ask again” on a card adds a rule for this project.</p>
      {#if !engine.lists.rules}
        <div class="skeleton plain" aria-busy="true"></div>
      {:else if rules.length === 0}
        <div class="empty-line plain">No rules yet: Kyro asks as its mode says.</div>
      {:else}
        <div class="table plain" role="table" aria-label="Permission rules">
          <div role="row" class="tr th">
            <span role="columnheader">Rule</span><span role="columnheader">Effect</span><span role="columnheader">Scope</span><span role="columnheader"
              ><span class="sr">Remove</span></span>
          </div>
          {#each rules as r (r.label + r.scope)}
            {const parts = $derived(ruleParts(r.label))}
            <div role="row" class="tr">
              <span role="cell" class="rule">{#if parts.code}{parts.verb} <code>{parts.what}</code>{:else}{r.label}{/if}</span>
              <span role="cell"><span class={["chip", effectChip(r.effect)]}>{r.effect || "ask"}</span></span>
              <span role="cell" class="scope">{r.scope}</span>
              <span role="cell">
                <button
                  type="button"
                  class="btn icon small"
                  aria-label="Remove the rule: {r.label}, {r.effect}"
                  disabled={engine.busy !== ""}
                  onclick={() => engine.change("rules", [{ pick: r.label }], { affects: ["rules"] })}><Icon name="trash" /></button>
              </span>
            </div>
          {/each}
        </div>
      {/if}
      {#if adding}
        <form class="addrule plain" onsubmit={addRule}>
          <div class="ar-row">
            <label class="ar-field">
              <span class="ar-cap">Pattern</span>
              <input class="input mono" bind:value={pattern} placeholder="docker compose up" autocomplete="off" spellcheck="false" disabled={addBusy} {@attach (el) => el.focus()} />
            </label>
            <div class="ar-field">
              <span class="ar-cap" id="kds-rule-effect">Effect</span>
              <Segmented
                label="Effect"
                options={[
                  { value: "allow", label: "Allow" },
                  { value: "ask", label: "Ask" },
                  { value: "deny", label: "Deny" },
                ]}
                value={ruleEffect}
                disabled={addBusy}
                onchange={(v) => (ruleEffect = v)} />
            </div>
            <label class="ar-field">
              <span class="ar-cap">Scope</span>
              <select class="input" bind:value={scope} disabled={addBusy}>
                <option value="yours">Yours</option>
                <option value="project">This project (shared)</option>
                <option value="local">This project, only here</option>
              </select>
            </label>
          </div>
          <p class="ar-hint">A command's start (git push), a tool (github__create_issue) or a file pattern (.env*). Scopes: yours, this project (shared), this project, only here.</p>
          {#if readsAs}<p class="ar-reads">Reads as: {#if readsAs.startsWith("Run ")}Run <code>{readsAs.slice(4)}</code>{:else}<code>{readsAs}</code>{/if} · {ruleEffect} · {scopeWords[scope]}</p>{/if}
          {#if addSaid}<p class={["saved", addSaid.level]} role="status">{addSaid.text}</p>{/if}
          <div class="ar-acts">
            <button type="button" class="btn ghost small" onclick={() => ((adding = false), (addSaid = undefined))} disabled={addBusy}>Cancel</button>
            <button type="submit" class="btn primary small" disabled={addBusy || !pattern.trim()}>Add the rule</button>
          </div>
        </form>
      {:else}
        <div class="foot plain">
          <button type="button" class="btn primary small" onclick={() => (adding = true)} disabled={engine.busy !== ""}><Icon name="plus" />Add a rule</button>
          {#if engine.said.rules}<span class={["saved", engine.said.rules.level]} role="status">{engine.said.rules.text}</span>{/if}
        </div>
      {/if}
    </div>
    <p class="after">
      Yours live in your settings. This project's: <code>.kyro/settings.json</code> is shared with the project;
      <code>.kyro/settings.local.json</code> stays on this computer and git ignores it.
    </p>
  </div>

  <div class="group">
    <h3 class="caption">Always asked</h3>
    <div class="card">
      <div class="info-line"><Icon name="lock" /><span>Asked every time, even in Bypass. There is no “don't ask again” for these.</span></div>
      <ul class="ask plain">
        {#each always as text (text)}
          <li><Icon name="lock" size={14} />{text}</li>
        {/each}
      </ul>
      <div class="info-line plain quiet">
        <span></span>
        <span>Deleting one of Kyro's own files is refused, never asked: Kyro never deletes them. In Bypass, using a password or key you typed is not asked, and running outside the sandbox is refused.</span>
      </div>
    </div>
  </div>

  <div class="group">
    <div class="caption-row">
      <h3 class="caption">Trusted folders</h3>
      <span class="meta">{engine.value("trusted")} {engine.value("trusted") === "1" ? "folder" : "folders"}</span>
    </div>
    <div class="card">
      {#if !engine.lists.trusted}
        <div class="skeleton" aria-busy="true"></div>
      {:else}
        {#each trusted as f (f)}
          <div class="item slim">
            <Icon name="folder" />
            <span class="path mono">{f}</span>
            <button
              type="button"
              class="btn small"
              disabled={engine.busy !== ""}
              onclick={() => engine.change("trusted", [{ pick: f }], { affects: ["trusted"] })}>Stop trusting</button>
          </div>
        {:else}
          <div class="empty-line">No trusted folders.</div>
        {/each}
      {/if}
      <p class="intro">
        Kyro asks again next time it opens a folder you stop trusting. Until a folder is trusted, Kyro takes no instructions, commands, MCP servers,
        hooks, status line or code intelligence from it.
      </p>
      {#if engine.said.trusted}<div class="foot plain"><span class={["saved", engine.said.trusted.level]} role="status">{engine.said.trusted.text}</span></div>{/if}
    </div>
  </div>

  <div class="group">
    <h3 class="caption">Bypass</h3>
    <div class="card">
      <Row
        label="Disaster block in Bypass mode"
        desc="Blocks rm -rf / and wiping a disk, even in Bypass."
        note={disasterBlock ? "Applies from the next start." : "Off: Bypass can do anything, even destroy the system. Applies from the next start."}
        noteLevel={disasterBlock ? "warn" : "bad"}
        said={engine.said.disasters}>
        {#if disasterBlock}<span class="chip ok">Recommended</span>{/if}
        <span class="state-word">{disasterBlock ? "On" : "Off"}</span>
        <Toggle
          label="Disaster block in Bypass mode"
          checked={disasterBlock}
          busy={engine.busy === "disasters"}
          disabled={engine.busy !== "" && engine.busy !== "disasters"}
          onchange={(v) => engine.change("disasters", [{ pick: v ? "On" : "Off" }])} />
      </Row>
    </div>
  </div>

  <div class="group">
    <h3 class="caption">Sandbox</h3>
    <div class="card">
      <Row
        label="Sandbox"
        desc="The system holds the model's commands to the project, temp folders and build caches. A command it blocks may ask to run outside, every time."
        note={sandboxNote}
        noteLevel={app.platform === "windows" ? "warn" : "quiet"}
        said={engine.said.sandbox}>
        <Segmented
          label="Sandbox"
          options={[
            { value: "Off", label: "Off" },
            { value: "On", label: "On" },
          ]}
          value={sandboxOn ? "On" : "Off"}
          busy={engine.busy === "sandbox"}
          disabled={engine.busy !== "" && engine.busy !== "sandbox"}
          onchange={(v) => engine.change("sandbox", [{ pick: v }], { affects: ["sandbox"] })} />
      </Row>
      <Row label="Extra folders" desc="More folders sandboxed commands may write to. Kyro's own files and ssh keys stay shut.">
        <div class="folders">
          {#each extraFolders as f (f)}
            <span class="fchip mono">{f}<button
                type="button"
                class="x"
                aria-label="Remove {f}"
                disabled={engine.busy !== ""}
                onclick={() => setFolders(extraFolders.filter((x) => x !== f))}><Icon name="close" size={12} /></button></span>
          {/each}
          <button type="button" class="btn small" disabled={engine.busy !== ""} onclick={addFolder}><Icon name="plus" size={14} />Add a folder…</button>
        </div>
      </Row>
      <div class="info-line"><Icon name="info" size={14} /><span>Applies from the next start. Read only from your own settings, never a project's.</span></div>
    </div>
  </div>

  <div class="group">
    <h3 class="caption">Ports</h3>
    <div class="card">
      <Row
        label="Reserved ports"
        labelFor="kds-port"
        desc="Kyro's commands keep off these in every mode: no server on them, no request to them, no check on them."
        note="Applies from a session's next start."
        said={portSaid}>
        {#if ports && !ports.message}
          <div class="folders">
            {#each ports.list as p (p)}
              <span class="fchip mono">{p}<button type="button" class="x" aria-label="Remove port {p}" onclick={() => savePorts(ports!.list.filter((x) => x !== p))}
                  ><Icon name="close" size={12} /></button></span>
            {/each}
            <form class="portform" onsubmit={addPort}>
              <input id="kds-port" class="input mono" placeholder="3000 or 3000-3005" bind:value={port} />
              <button type="submit" class="btn small">Add</button>
            </form>

          </div>
        {:else if ports?.message}
          <span class="row-note bad">{ports.message}</span>
        {/if}
      </Row>
      <div class="info-line">
        <Icon name="info" size={14} />
        <span>Each agent gets <code>$KYRO_PORT</code> (8100–8999); ports held by programs Kyro did not start are refused; servers left running become background jobs.</span>
      </div>
    </div>
  </div>

  <div class="group">
    <h3 class="caption">Kept safe</h3>
    <div class="card">
      {#each [["key", "Secrets", "Passwords and keys you type or paste become $KYRO_SECRET_1… before anything sees them; each use asks first (not in Bypass); kept in memory only, forgotten when the session closes."], ["history", "Snapshots", "Every turn is saved with git so Undo and Rewind can restore files; not in your home folder, a disk's top or folders over 30,000 files."], ["book", "Kyro's own files", "KYRO.md and .kyro/ are yours: changes are asked every time; deleting one is refused."]] as [icon, name, text] (name)}
        <div class="item">
          <span class="item-icon" aria-hidden="true"><Icon name={icon === "history" ? "refresh" : (icon as IconName)} /></span>
          <div class="item-main"><span class="item-name">{name}</span><span class="item-sub">{text}</span></div>
        </div>
      {/each}
    </div>
  </div>
{/if}

<style>
  /* Add a rule: the pattern, its effect and scope on one row (wrapping
     when narrow), the hint, what it reads as, Cancel · Add the rule */
  .addrule {
    display: flex;
    flex-direction: column;
    gap: 10px;
    padding: 14px 16px 16px;
    border-top: 1px solid var(--k-line-soft);
  }
  .ar-row {
    display: flex;
    flex-wrap: wrap;
    align-items: flex-end;
    gap: 12px;
  }
  .ar-field {
    display: flex;
    flex-direction: column;
    gap: 6px;
    min-width: 0;
  }
  .ar-field:first-child {
    flex: 1 1 240px;
  }
  .ar-cap {
    font: 600 11px/16px var(--k-font);
    letter-spacing: 0.06em;
    text-transform: uppercase;
    color: var(--k-text3);
  }
  .ar-hint {
    margin: 0;
    font: 400 12px/16px var(--k-font);
    color: var(--k-text3);
  }
  .ar-reads {
    margin: 0;
    font: 400 12.5px/18px var(--k-font);
    color: var(--k-text2);
  }
  .ar-acts {
    display: flex;
    justify-content: flex-end;
    gap: 8px;
  }
  .table {
    display: flex;
    flex-direction: column;
    overflow-x: auto;
    padding: 0 4px 4px;
  }
  .tr {
    display: grid;
    grid-template-columns: minmax(0, 2.4fr) minmax(64px, 0.7fr) minmax(0, 1.2fr) 40px;
    gap: 12px;
    align-items: center;
    min-height: 40px;
    padding: 0 12px;
    border-bottom: 1px solid var(--k-line-soft);
    font: 400 13px/18px var(--k-font);
  }
  .tr:last-child {
    border-bottom: 0;
  }
  .th {
    min-height: 32px;
    font: 600 11px/16px var(--k-font);
    letter-spacing: 0.06em;
    text-transform: uppercase;
    color: var(--k-text3);
  }
  .rule {
    overflow-wrap: anywhere;
  }
  .scope {
    color: var(--k-text2);
    font-size: 12.5px;
  }
  .after {
    margin: 0;
    font: 400 12px/18px var(--k-font);
    color: var(--k-text3);
  }
  .ask {
    list-style: none;
    margin: 0;
    padding: 0 16px 8px 40px;
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(260px, 1fr));
    gap: 6px 16px;
    font: 400 13px/20px var(--k-font);
    color: var(--k-text);
  }
  .ask li {
    display: flex;
    align-items: center;
    gap: 8px;
  }
  .ask li :global(svg) {
    color: var(--k-text3);
  }
  .quiet {
    color: var(--k-text3);
    font-size: 12px;
  }
  .item.slim {
    min-height: 44px;
    gap: 12px;
    color: var(--k-text3);
  }
  .path {
    flex: 1;
    min-width: 0;
    font-size: 12.5px;
    color: var(--k-text);
    overflow-wrap: anywhere;
  }
  .folders {
    display: flex;
    flex-wrap: wrap;
    gap: 6px;
    align-items: center;
    justify-content: flex-end;
  }
  .fchip {
    display: inline-flex;
    align-items: center;
    gap: 4px;
    height: 28px;
    padding: 0 4px 0 10px;
    border-radius: 8px;
    background: var(--k-s1);
    border: 1px solid var(--k-line);
    font-size: 12px;
  }
  .fchip .x {
    width: 22px;
    height: 22px;
    border: 0;
    border-radius: 6px;
    background: transparent;
    color: var(--k-text3);
    display: inline-flex;
    align-items: center;
    justify-content: center;
  }
  .fchip .x:hover {
    background: var(--k-s3);
    color: var(--k-text);
  }
  .portform {
    display: flex;
    gap: 6px;
  }
  .portform .input {
    width: 210px;
  }
</style>
