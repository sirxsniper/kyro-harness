<script lang="ts">
  // Appearance (SettingsAppearance board): the window's own look, kept in
  // its prefs: the palette (Kyro, Mono, Ember), light or dark, motion, text
  // size and density. Changes show at once. The status bar command is the
  // engine's (its Status line row): its first line shows at the status
  // bar's right.
  import type { Palette } from "../../../lib/contract";
  import { settings } from "../ctx.svelte";
  import Icon from "../ui/Icon.svelte";
  import Row from "../ui/Row.svelte";
  import Segmented from "../ui/Segmented.svelte";
  import Toggle from "../ui/Toggle.svelte";

  const { prefs, engine } = settings();
  let statusCmd = $state("");
  const statusNow = $derived(engine.value("statusline"));
  const statusOn = $derived(!!statusNow && statusNow !== "off");

  function setStatus(command: string) {
    void engine.change("statusline", [{ text: command }]).then((r) => {
      if (r.ok) statusCmd = "";
    });
  }

  // Each palette's dark roles (the board's swatches): rail, body, panel,
  // accent, selected, track, user (the window's own tokens, styles/tokens.css),
  // then the five swatches.
  const palettes: { id: Palette; name: string; line: string; roles: string[]; swatches: string[] }[] = [
    {
      id: "kyro",
      name: "Kyro",
      line: "Kyro blue, sky and navy",
      roles: ["#0F1A30", "#0B1324", "#13203A", "#7FA5FF", "#16274A", "#26324F", "#152645"],
      swatches: ["#0B1324", "#7FA5FF", "#5ED3E0", "#34C77B", "#F08A5D"],
    },
    {
      id: "mono",
      name: "Mono",
      line: "Quiet greys with one blue accent",
      roles: ["#1A1C20", "#16181B", "#1E2125", "#6CB6FF", "#272A30", "#2B2E34", "#22252A"],
      swatches: ["#16181B", "#6CB6FF", "#93BBCF", "#8CC79F", "#D6A784"],
    },
    {
      id: "ember",
      name: "Ember",
      line: "Warm amber on deep brown-black",
      roles: ["#20150E", "#1B120C", "#251810", "#F5A524", "#301F15", "#2F2119", "#2B1C13"],
      swatches: ["#1B120C", "#F5A524", "#72C9BB", "#A6CF6B", "#FFA470"],
    },
  ];

  let group: HTMLDivElement;

  function key(e: KeyboardEvent) {
    const i = palettes.findIndex((p) => p.id === prefs.p.palette);
    const n = e.key === "ArrowRight" || e.key === "ArrowDown" ? (i + 1) % 3 : e.key === "ArrowLeft" || e.key === "ArrowUp" ? (i + 2) % 3 : -1;
    if (n < 0) return;
    e.preventDefault();
    void prefs.set({ palette: palettes[n].id });
    queueMicrotask(() => group.querySelectorAll<HTMLButtonElement>("button")[n]?.focus());
  }

  const systemDark = typeof matchMedia === "function" && matchMedia("(prefers-color-scheme: dark)").matches;
  const sizes = [12, 13, 14, 15, 16, 18, 20];
</script>

<div class="group">
  <div class="caption-row">
    <h3 class="caption">Theme</h3>
    {#if prefs.said.palette}<span class={["saved", prefs.said.palette.level]} role="status">{prefs.said.palette.text}</span>{/if}
  </div>
  <div class="themes" role="radiogroup" tabindex="-1" aria-label="Theme" bind:this={group} onkeydown={key}>
    {#each palettes as p (p.id)}
      {const on = $derived(prefs.p.palette === p.id)}
      <button type="button" role="radio" aria-checked={on} tabindex={on ? 0 : -1} class="theme" onclick={() => prefs.set({ palette: p.id })}>
        <span class="mini" aria-hidden="true" style:background={p.roles[1]}>
          <span class="mini-rail" style:background={p.roles[0]}>
            <span style:background={p.roles[4]}></span><span style:background={p.roles[5]}></span><span style:background={p.roles[5]}></span>
          </span>
          <span class="mini-body">
            <span class="mini-user" style:background={p.roles[6]}></span>
            <span class="mini-line" style:background={p.roles[5]}></span>
            <span class="mini-line short" style:background={p.roles[5]}></span>
            <span class="mini-box" style:background={p.roles[2]}><span style:background={p.roles[3]}></span></span>
          </span>
        </span>
        <span class="sw" aria-hidden="true">
          {#each p.swatches as c (c)}<span style:background={c}></span>{/each}
        </span>
        <span class="tname">
          <span class="tn">{p.name}{#if on}<Icon name="check" size={14} />{/if}</span>
          <span class="tl">{p.line}</span>
        </span>
      </button>
    {/each}
  </div>
</div>

<div class="group">
  <h3 class="caption">Window</h3>
  <div class="card">
    <Row
      label="Light or dark"
      desc={prefs.p.theme === "system" ? `Follow the system: ${systemDark ? "dark" : "light"} now, as the system is set.` : "The window stays this way whatever the system does."}
      said={prefs.said.theme}>
      <Segmented
        label="Light or dark"
        options={[
          { value: "system", label: "Follow the system" },
          { value: "dark", label: "Dark" },
          { value: "light", label: "Light" },
        ]}
        value={prefs.p.theme}
        onchange={(v) => prefs.set({ theme: v })} />
    </Row>
    <Row
      label="Motion"
      desc="Full: the logo, Bypass and Ultracode move while Kyro works. Reduced: everything stays still; working spinners still turn. Off: nothing moves. When the system asks for less motion, Full acts as Reduced."
      said={prefs.said.motion}>
      {#snippet lead()}<Icon name="motion" size={14} />{/snippet}
      <Segmented
        label="Motion"
        options={[
          { value: "full", label: "Full" },
          { value: "reduced", label: "Reduced" },
          { value: "off", label: "Off" },
        ]}
        value={prefs.p.motion}
        onchange={(v) => prefs.set({ motion: v })} />
    </Row>
    <Row label="Text size" labelFor="kds-size" desc="The conversation's text; the rest of the window keeps its size." said={prefs.said.fontSize}>
      <div class="size">
        <span class="a small" aria-hidden="true">A</span>
        <input
          id="kds-size"
          type="range"
          min="0"
          max={sizes.length - 1}
          step="1"
          value={Math.max(0, sizes.indexOf(prefs.p.fontSize))}
          aria-valuetext="{prefs.p.fontSize} px"
          onchange={(e) => prefs.set({ fontSize: sizes[Number((e.currentTarget as HTMLInputElement).value)] })} />
        <span class="a big" aria-hidden="true">A</span>
        <span class="px num">{prefs.p.fontSize} px</span>
      </div>
    </Row>
    <Row
      label="Pictures in the conversation"
      desc="Screenshots and the pictures tools take, shown in the conversation. Off: a line of text each, which opens the picture."
      said={prefs.said.pictures}>
      {#snippet lead()}<Icon name="image" size={14} />{/snippet}
      <span class="state-word">{prefs.p.pictures !== false ? "On" : "Off"}</span>
      <Toggle label="Pictures in the conversation" checked={prefs.p.pictures !== false} onchange={(v) => prefs.set({ pictures: v })} />
    </Row>
    <Row label="Picture size" desc="How large a picture shows in the conversation; a click opens it whole." said={prefs.said.pictureSize}>
      <Segmented
        label="Picture size"
        options={[
          { value: "small", label: "Small" },
          { value: "medium", label: "Medium" },
          { value: "large", label: "Large" },
        ]}
        value={prefs.p.pictureSize ?? "medium"}
        disabled={prefs.p.pictures === false}
        onchange={(v) => prefs.set({ pictureSize: v })} />
    </Row>
    <Row label="Density" desc="Compact puts more of the conversation and the lists on the screen." said={prefs.said.density}>
      <Segmented
        label="Density"
        options={[
          { value: "comfortable", label: "Comfortable" },
          { value: "compact", label: "Compact" },
        ]}
        value={prefs.p.density}
        onchange={(v) => prefs.set({ density: v })} />
    </Row>
    {#if engine.usable}
      <Row
        label="Status bar command"
        labelFor="kds-status-cmd"
        desc="Runs every 10 s in the project, stopped after 2 s; its first line shows at the right of the status bar. Only from your own settings, only in trusted folders."
        said={engine.said.statusline}>
        <form
          class="cmdform"
          onsubmit={(e) => {
            e.preventDefault();
            if (statusCmd.trim()) setStatus(statusCmd.trim());
          }}>
          <input id="kds-status-cmd" class="input mono" placeholder={statusOn ? statusNow : "off"} bind:value={statusCmd} spellcheck="false" autocomplete="off" />
          {#if statusCmd.trim() || !statusOn}
            <button type="submit" class="btn small" disabled={!statusCmd.trim() || engine.busy !== ""}>Save</button>
          {:else}
            <button type="button" class="btn small" disabled={engine.busy !== ""} onclick={() => setStatus("")}>Turn off</button>
          {/if}
        </form>
      </Row>
    {/if}
  </div>
</div>

<style>
  .cmdform {
    display: flex;
    gap: 8px;
    align-items: center;
    flex-wrap: wrap;
  }
  .cmdform .input {
    width: 240px;
  }
  .themes {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(200px, 1fr));
    gap: 12px;
  }
  .theme {
    display: flex;
    flex-direction: column;
    gap: 10px;
    padding: 10px;
    border-radius: 12px;
    border: 1px solid var(--k-line-soft);
    background: var(--k-s2);
    text-align: left;
    color: var(--k-text);
  }
  .theme:hover {
    border-color: var(--k-line);
  }
  .theme[aria-checked="true"] {
    border-color: var(--k-cyan);
    box-shadow: 0 0 0 1px var(--k-cyan);
  }
  .mini {
    height: 76px;
    border-radius: 8px;
    display: flex;
    overflow: hidden;
    border: 1px solid rgba(255, 255, 255, 0.06);
  }
  .mini-rail {
    width: 30%;
    padding: 8px 6px;
    display: flex;
    flex-direction: column;
    gap: 5px;
  }
  .mini-rail span {
    height: 6px;
    border-radius: 3px;
  }
  .mini-body {
    flex: 1;
    padding: 8px;
    display: flex;
    flex-direction: column;
    gap: 5px;
  }
  .mini-user {
    align-self: flex-end;
    width: 46%;
    height: 9px;
    border-radius: 4px;
  }
  .mini-line {
    height: 5px;
    width: 80%;
    border-radius: 3px;
  }
  .mini-line.short {
    width: 55%;
  }
  .mini-box {
    margin-top: auto;
    height: 14px;
    border-radius: 5px;
    display: flex;
    justify-content: flex-end;
    padding: 3px;
  }
  .mini-box span {
    width: 8px;
    border-radius: 3px;
  }
  .sw {
    display: flex;
    gap: 4px;
  }
  .sw span {
    width: 18px;
    height: 18px;
    border-radius: 5px;
    border: 1px solid rgba(255, 255, 255, 0.08);
  }
  .tname {
    display: flex;
    flex-direction: column;
  }
  .tn {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    font: 600 13.5px/18px var(--k-font);
  }
  .tn :global(svg) {
    color: var(--k-cyan-text);
  }
  .tl {
    font: 400 12px/16px var(--k-font);
    color: var(--k-text3);
  }
  .size {
    display: flex;
    align-items: center;
    gap: 10px;
  }
  .size input {
    width: 160px;
    accent-color: var(--k-cyan);
  }
  .a {
    color: var(--k-text3);
    font-weight: 600;
  }
  .a.small {
    font-size: 11px;
  }
  .a.big {
    font-size: 17px;
  }
  .px {
    min-width: 44px;
    font: 500 12.5px/1 var(--k-font);
    color: var(--k-text2);
  }
</style>
