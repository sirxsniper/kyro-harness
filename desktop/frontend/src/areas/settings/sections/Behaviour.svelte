<script lang="ts">
  // Behaviour (SettingsModels board, lower half): how sessions run. Thinking
  // and the window's own rows are prefs; the rest are the engine's.
  import { settings } from "../ctx.svelte";
  import NeedSession from "../ui/NeedSession.svelte";
  import Pick from "../ui/Pick.svelte";
  import Row from "../ui/Row.svelte";
  import Segmented from "../ui/Segmented.svelte";
  import Toggle from "../ui/Toggle.svelte";

  const { engine, prefs } = settings();
  // svelte-ignore state_referenced_locally (edited here, saved on Save)
  let editor = $state(prefs.p.editor);

  const on = (key: string) => /^on\b/i.test(engine.value(key));

  function toggle(key: string, v: boolean) {
    void engine.change(key, [{ pick: v ? "On" : "Off" }]);
  }

  const idleOptions = [
    { value: "0", label: "Never" },
    { value: "15", label: "15 min" },
    { value: "30", label: "30 min" },
    { value: "60", label: "1 h" },
    { value: "240", label: "4 h" },
  ];
</script>

<div class="group">
  <h3 class="caption">Sessions</h3>
  <div class="card">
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
        <Pick key="idlecompact" label="Compact when idle" value={engine.value("idlecompact")} />
      </Row>
    {/if}
  </div>
</div>

{#if !engine.usable}
  <NeedSession />
{:else}
  <div class="group">
    <h3 class="caption">Edits, plans and bench</h3>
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
</style>
