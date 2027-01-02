<script lang="ts">
  // Behaviour (SettingsModels board, lower half): how sessions start and
  // run. On start, Thinking, the browser for screenshots and the window's
  // own rows are prefs; compaction, formatting, plans, the bench, a goal's
  // turns and codemode are the engine's (its /settings rows, and what only
  // settings.json set: desktop.config).
  import { settings } from "../ctx.svelte";
  import Choice from "../ui/Choice.svelte";
  import Icon from "../ui/Icon.svelte";
  import NeedSession from "../ui/NeedSession.svelte";
  import Row from "../ui/Row.svelte";
  import Segmented from "../ui/Segmented.svelte";
  import Toggle from "../ui/Toggle.svelte";
  import { seen } from "../ui/seen";

  const { engine, prefs, backend, app } = settings();
  // svelte-ignore state_referenced_locally (edited here, saved on Save)
  let editor = $state(prefs.p.editor);
  let visible = $state(false);

  const on = (key: string) => /^on\b/i.test(engine.value(key));

  function toggle(key: string, v: boolean) {
    void engine.change(key, [{ pick: v ? "On" : "Off" }]);
  }

  $effect(() => {
    if (visible && engine.usable) void engine.loadConfig();
  });
  const cfg = $derived(engine.cfg);

  // Compact when idle: the engine's picker asks the minutes, then the share.
  const idle = $derived.by(() => {
    const v = engine.value("idlecompact");
    if (/^off/i.test(v)) return { mins: "0", pct: String(cfg?.idle_compact_percent ?? 15) };
    const m = /(\d+)\s*min.*?(\d+)\s*%/.exec(v);
    return { mins: m?.[1] ?? String(cfg?.idle_compact_minutes ?? 10), pct: m?.[2] ?? String(cfg?.idle_compact_percent ?? 15) };
  });
  const minuteChoices = ["0", "5", "10", "20", "30", "60"].map((n) => ({ value: n, label: n === "0" ? "Off" : `After ${n} min` }));
  const shareChoices = ["10", "15", "25", "40"].map((n) => ({ value: n, label: `from ${n}% full` }));
  function setIdle(mins: string, pct: string) {
    if (mins === "0") void engine.change("idlecompact", [{ pick: "Off" }]);
    else void engine.change("idlecompact", [{ pick: `after ${mins} min` }, { pick: `${pct}% of the context` }]);
  }

  // Your own formatters (settings.json formatters).
  let fExt = $state("");
  let fCmd = $state("");
  const formatters = $derived(Object.entries(cfg?.formatters ?? {}).sort(([a], [b]) => a.localeCompare(b)));
  function saveFormatters(next: Record<string, string>) {
    return engine.setConfig("formatters", "formatters", next);
  }
  async function addFormatter(e: SubmitEvent) {
    e.preventDefault();
    const ext = (fExt.trim().startsWith(".") ? fExt.trim() : "." + fExt.trim()).toLowerCase();
    if (ext.length < 2 || !fCmd.trim()) return;
    if (await saveFormatters({ ...(cfg?.formatters ?? {}), [ext]: fCmd.trim() })) {
      fExt = "";
      fCmd = "";
    }
  }
  function removeFormatter(ext: string) {
    const next = { ...(cfg?.formatters ?? {}) };
    delete next[ext];
    void saveFormatters(next);
  }

  // A goal's turn limit, saved when the field is left or Enter is pressed.
  let goal = $state("");
  $effect(() => {
    if (cfg) goal = String(cfg.goal_turns);
  });
  function saveGoal() {
    const n = Number(goal);
    if (!cfg || goal.trim() === "" || !Number.isInteger(n) || n === cfg.goal_turns) {
      if (cfg) goal = String(cfg.goal_turns);
      return;
    }
    void engine.setConfig("goal", "goal_turns", Math.max(0, Math.min(1000, n)));
  }

  // The browser for screenshots: the one chosen, else the one found.
  const browser = $derived(prefs.p.browser || app.browser || "");
  const browserName = $derived.by(() => {
    const b = browser.toLowerCase();
    return /msedge/.test(b) ? "Microsoft Edge" : /brave/.test(b) ? "Brave" : /chromium/.test(b) ? "Chromium" : /chrome/.test(b) ? "Google Chrome" : (browser.split(/[\\/]/).pop() ?? "");
  });
  async function chooseBrowser() {
    const [path] = await backend
      .pickFiles({ title: "The browser for screenshots", filters: [{ name: "Programs", pattern: "*.exe" }] })
      .catch(() => [] as string[]);
    if (path) void prefs.set({ browser: path });
  }

  const idleOptions = [
    { value: "0", label: "Never" },
    { value: "15", label: "15 min" },
    { value: "30", label: "30 min" },
    { value: "60", label: "1 h" },
    { value: "240", label: "4 h" },
  ];
</script>

<div class="group" {@attach seen(() => (visible = true))}>
  <h3 class="caption">Sessions</h3>
  <div class="card">
    <Row label="On start" desc="What Kyro Desktop shows when it opens." said={prefs.said.onStart}>
      <Segmented
        label="On start"
        options={[
          { value: "reopen", label: "Reopen the last session" },
          { value: "new", label: "Start a new session" },
        ]}
        value={prefs.p.onStart ?? "reopen"}
        onchange={(v) => prefs.set({ onStart: v })} />
    </Row>
    <Row
      label="Thinking"
      desc="Collapsed: one line, Ctrl T shows it live and in full. Full: all of it, dimmed, above the answer. Hidden: only the answer."
      said={prefs.said.thinking}>
      <Segmented
        label="Thinking"
        options={[
          { value: "collapsed", label: "Collapsed" },
          { value: "full", label: "Full" },
          { value: "hidden", label: "Hidden" },
        ]}
        value={prefs.p.thinking}
        onchange={(v) => prefs.set({ thinking: v })} />
    </Row>
    {#if engine.usable}
      <Row
        label="Compact when idle"
        desc="Summarise older turns after a quiet spell, once the conversation fills that share of the context."
        said={engine.said.idlecompact}>
        <div class="pair">
          <Choice
            label="Compact when idle"
            options={minuteChoices}
            value={idle.mins}
            busy={engine.busy === "idlecompact"}
            disabled={engine.busy !== "" && engine.busy !== "idlecompact"}
            onchange={(v) => setIdle(v, idle.pct)} />
          <Choice
            label="Only from"
            options={shareChoices}
            value={idle.pct}
            disabled={idle.mins === "0" || (engine.busy !== "" && engine.busy !== "idlecompact")}
            onchange={(v) => setIdle(idle.mins, v)} />
        </div>
      </Row>
    {/if}
  </div>
</div>

{#if !engine.usable}
  <NeedSession />
{:else}
  <div class="group">
    <h3 class="caption">Edits, plans and goals</h3>
    <div class="card">
      <Row
        label="Format after edits"
        desc="Runs the project's formatter on each file Kyro writes: gofmt, ruff or black, prettier or biome, rustfmt, clang-format, shfmt, terraform fmt, zig fmt, dart format, mix format."
        said={engine.said.format}>
        <span class="state-word">{on("format") ? "On" : "Off"}</span>
        <Toggle
          label="Format after edits"
          checked={on("format")}
          busy={engine.busy === "format"}
          disabled={engine.busy !== "" && engine.busy !== "format"}
          onchange={(v) => toggle("format", v)} />
      </Row>
      <div class="sub">
        <div class="sub-head">
          <span class="sub-label">Your own formatters{#if engine.said.formatters?.level === "ok"}<span class="saved ok" role="status"><Icon name="check" size={12} />Saved</span>{/if}</span>
          <span class="row-desc">A command per file type, used for that type; <code>{"{file}"}</code> is the file Kyro wrote.</span>
        </div>
        {#if formatters.length}
          <div class="ftable" role="table" aria-label="Your own formatters">
            <div class="fr head" role="row"><span role="columnheader">File type</span><span role="columnheader">Command</span><span role="columnheader" class="sr">Remove</span></div>
            {#each formatters as [ext, cmd] (ext)}
              <div class="fr" role="row">
                <span role="cell" class="fx">{ext}</span>
                <span role="cell" class="fc" title={cmd}>{cmd}</span>
                <span role="cell"
                  ><button type="button" class="btn icon small" aria-label="Remove the {ext} formatter" disabled={engine.busy !== ""} onclick={() => removeFormatter(ext)}
                    ><Icon name="trash" /></button
                  ></span>
              </div>
            {/each}
          </div>
        {/if}
        <form class="fadd" onsubmit={addFormatter}>
          <label class="fe"><span class="sr">File type</span><input class="input mono" placeholder=".ext" bind:value={fExt} spellcheck="false" autocomplete="off" /></label>
          <label class="fcmd"><span class="sr">Command</span><input class="input mono" placeholder={"command {file}"} bind:value={fCmd} spellcheck="false" autocomplete="off" /></label>
          <button type="submit" class="btn" disabled={!fExt.trim() || !fCmd.trim() || engine.busy !== ""}><Icon name="plus" size={14} />Add</button>
        </form>
        {#if engine.said.formatters && engine.said.formatters.level !== "ok"}<p class="row-note bad" role="alert"><Icon name="warn" size={12} />{engine.said.formatters.text}</p>{/if}
      </div>
      <Row
        label="Review plans before approval"
        desc="A fresh reviewer reads each plan against the code before you are asked to approve it; takes a few minutes. Off: you read the plan yourself, and “review it” asks for a second opinion."
        said={engine.said.planreview}>
        <span class="state-word">{on("planreview") ? "On" : "Off"}</span>
        <Toggle
          label="Review plans before approval"
          checked={on("planreview")}
          busy={engine.busy === "planreview"}
          disabled={engine.busy !== "" && engine.busy !== "planreview"}
          onchange={(v) => toggle("planreview", v)} />
      </Row>
      {#if engine.has("checklist")}
        <!-- the engine's /settings row (docs/checklist.md): off stops new lists; /checklist off drops the current one -->
        <Row
          label="Locked checklist for big tasks"
          desc="For a big build, setup or fix, Kyro lists everything the work needs with the plan, locks it when you approve, and calls the work done only once each item is proven. Off: no new lists; a list already locked stays until /checklist off."
          said={engine.said.checklist}>
          <span class="state-word">{on("checklist") ? "On" : "Off"}</span>
          <Toggle
            label="Locked checklist for big tasks"
            checked={on("checklist")}
            busy={engine.busy === "checklist"}
            disabled={engine.busy !== "" && engine.busy !== "checklist"}
            onchange={(v) => toggle("checklist", v)} />
        </Row>
      {/if}
      <Row
        label="Goal turn limit"
        labelFor="kds-goal-turns"
        desc="Automatic turns a goal may take before it pauses. 0: Kyro never starts one by itself."
        said={engine.said.goal}>
        <span class="num-field">
          <input
            id="kds-goal-turns"
            class="input mono num"
            type="number"
            min="0"
            max="1000"
            disabled={!cfg}
            bind:value={goal}
            onblur={saveGoal}
            onkeydown={(e) => e.key === "Enter" && (e.currentTarget as HTMLInputElement).blur()} />
          <span class="unit">turns</span>
        </span>
      </Row>
    </div>
  </div>

  <div class="group">
    <h3 class="caption">Bench and screenshots</h3>
    <div class="card">
      <Row
        label="Open bench results in the browser"
        desc="After a bench run is judged, opens what it made, then its report in a second tab. Off: the result card gives the paths."
        said={engine.said.benchopen}>
        <span class="state-word">{on("benchopen") ? "On" : "Off"}</span>
        <Toggle
          label="Open bench results in the browser"
          checked={on("benchopen")}
          busy={engine.busy === "benchopen"}
          disabled={engine.busy !== "" && engine.busy !== "benchopen"}
          onchange={(v) => toggle("benchopen", v)} />
      </Row>
      <Row
        label="Browser for screenshots"
        desc="The Chrome, Chromium, Edge or Brave that Kyro runs without a window to picture pages."
        note={prefs.p.browser ? "Applies from a session's next start." : undefined}
        said={prefs.said.browser}>
        <div class="browser">
          <div class="bw">
            {#if browser}
              <span class="bn"><Icon name="check" size={14} />{prefs.p.browser ? "Chosen" : "Found"}: {browserName}</span>
              <span class="bp mono" title={browser}>{browser}</span>
            {:else}
              <span class="bn none"><Icon name="warn" size={14} />None found</span>
            {/if}
          </div>
          {#if prefs.p.browser}
            <button type="button" class="btn small" onclick={() => prefs.set({ browser: "" })}>Use the one found</button>
          {/if}
          <button type="button" class="btn small" onclick={chooseBrowser}>Choose…</button>
        </div>
      </Row>
    </div>
  </div>

  <div class="group">
    <h3 class="caption">Experiments</h3>
    <div class="card">
      <Row label="Codemode" desc="A tool that runs a short script calling the read-only tools, so many reads take one step." said={engine.said.codemode}>
        {#snippet lead()}<Icon name="code" size={14} />{/snippet}
        <span class="state-word">{cfg?.codemode ? "On" : "Off"}</span>
        <Toggle
          label="Codemode"
          checked={!!cfg?.codemode}
          busy={engine.busy === "codemode"}
          disabled={!cfg || (engine.busy !== "" && engine.busy !== "codemode")}
          onchange={(v) => engine.setConfig("codemode", "codemode", v)} />
      </Row>
    </div>
  </div>
{/if}

<div class="group">
  <h3 class="caption">This window</h3>
  <div class="card">
    <Row
      label="Closing while Kyro works"
      desc="What the close button does while a session works or waits for you. In the background, a tray icon shows the window again."
      said={prefs.said.closeWhileWorking}>
      <Segmented
        label="Closing while Kyro works"
        options={[
          { value: "ask", label: "Ask" },
          { value: "background", label: "Keep working in the background" },
          { value: "stop", label: "Stop and quit" },
        ]}
        value={prefs.p.closeWhileWorking}
        onchange={(v) => prefs.set({ closeWhileWorking: v })} />
    </Row>
    <Row
      label="End unseen idle sessions"
      desc="A session nobody looks at that stays idle this long ends to free memory; its conversation is saved, and a click opens it again."
      said={prefs.said.idleSessionMinutes}>
      <Segmented
        label="End unseen idle sessions after"
        options={idleOptions}
        value={idleOptions.some((o) => o.value === String(prefs.p.idleSessionMinutes)) ? String(prefs.p.idleSessionMinutes) : undefined}
        onchange={(v) => prefs.set({ idleSessionMinutes: Number(v) })} />
    </Row>
    <Row
      label="Editor"
      labelFor="kds-editor"
      desc="The command that opens a file at a line, with {'{file}'} and {'{line}'}. Empty: VS Code, Cursor, Zed or Notepad++ when found, else the file's own app."
      said={prefs.said.editor}>
      <form
        class="ed"
        onsubmit={(e) => {
          e.preventDefault();
          void prefs.set({ editor: editor.trim() });
        }}>
        <input id="kds-editor" class="input mono" placeholder={"code -g {file}:{line}"} bind:value={editor} spellcheck="false" />
        <button type="submit" class="btn small" disabled={editor.trim() === prefs.p.editor}>Save</button>
      </form>
    </Row>
  </div>
</div>

<style>
  .ed {
    display: flex;
    gap: 8px;
    align-items: center;
  }
  .ed .input {
    width: 240px;
  }
  .pair {
    display: flex;
    flex-wrap: wrap;
    gap: 8px;
  }
  .sub {
    display: flex;
    flex-direction: column;
    gap: 10px;
    padding: 14px 16px 16px;
  }
  .sub-head {
    display: flex;
    flex-direction: column;
    gap: 2px;
  }
  .sub-label {
    display: inline-flex;
    align-items: center;
    gap: 10px;
    font: 600 13px/20px var(--k-font);
    color: var(--k-text);
  }
  .ftable {
    border: 1px solid var(--k-line-soft);
    border-radius: 10px;
    overflow-x: auto;
    background: var(--k-s1);
  }
  .fr {
    display: grid;
    grid-template-columns: 88px minmax(0, 1fr) 32px;
    gap: 12px;
    align-items: center;
    min-height: 36px;
    padding: 0 6px 0 12px;
    font: 400 12.5px/18px var(--k-mono);
    color: var(--k-text);
  }
  .fr + .fr {
    border-top: 1px solid var(--k-line-soft);
  }
  .fr.head {
    min-height: 32px;
    font: 600 11px/16px var(--k-font);
    letter-spacing: 0.06em;
    text-transform: uppercase;
    color: var(--k-text3);
  }
  .fx {
    color: var(--k-cyan-text);
  }
  .fc {
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .fadd {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 8px;
  }
  .fe {
    flex: 0 0 88px;
  }
  .fcmd {
    flex: 1 1 220px;
    min-width: 0;
  }
  .fadd .input {
    width: 100%;
  }
  .num-field {
    display: inline-flex;
    align-items: center;
    gap: 8px;
  }
  .num-field .input {
    width: 76px;
    font-size: 13px;
  }
  .unit {
    font: 400 13px/18px var(--k-font);
    color: var(--k-text2);
  }
  .browser {
    flex: 0 1 340px;
    min-width: 0;
    display: flex;
    align-items: center;
    gap: 8px;
  }
  .bw {
    flex: 1;
    min-width: 0;
    display: flex;
    flex-direction: column;
    gap: 2px;
  }
  .bn {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    font: 400 13px/18px var(--k-font);
    color: var(--k-text);
  }
  .bn :global(svg) {
    color: var(--k-ok);
  }
  .bn.none :global(svg) {
    color: var(--k-warn);
  }
  .bp {
    font-size: 12px;
    line-height: 16px;
    color: var(--k-text3);
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
    direction: rtl;
    text-align: left;
  }
</style>
