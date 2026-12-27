<script lang="ts">
  // Appearance (SettingsAppearance board): the window's own look, kept in
  // its prefs: the palette (Kyro, Mono, Ember), light or dark, motion, text
  // size and density. Changes show at once. The status bar command is the
  // engine's (its Status line row): its first line shows at the status
  // bar's right.
  import { onMount } from "svelte";
  import type { Palette, UserTheme } from "../../../lib/contract";
  import { ownID } from "../../../lib/ui/owntheme";
  import { look } from "../../../lib/ui/theme.svelte";
  import { getApp } from "../../shell/app.svelte";
  import { settings } from "../ctx.svelte";
  import Icon from "../ui/Icon.svelte";
  import OwnThemes from "./OwnThemes.svelte";
  import Row from "../ui/Row.svelte";
  import Segmented from "../ui/Segmented.svelte";
  import Toggle from "../ui/Toggle.svelte";

  const { prefs, engine, backend } = settings();
  const shell = getApp();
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

  // Themes of the user's own and the plugins' (ui/themes.go): "Your own…"
  // and "From plugins:" under the three.
  let themes = $state<UserTheme[]>([]);
  let ownOpen = $state(false);
  const mine = $derived(themes.filter((t) => !t.from));
  const plugins = $derived(themes.filter((t) => t.from));
  const chosenOwn = $derived(ownID(prefs.p.palette));
  const ownTheme = $derived(mine.find((t) => t.id === chosenOwn));
  async function readThemes() {
    themes = await backend.themes().catch(() => []);
  }
  onMount(() => {
    void readThemes();
  });
  function useTheme(id: string) {
    void prefs.set({ palette: `own:${id}` });
  }
  async function changed(t: UserTheme) {
    await readThemes();
    // the page draws the theme from the shell's list: read it there too
    await shell?.loadThemes();
    useTheme(t.id);
  }

  // ←→ move among the three and Your own… (which opens its themes).
  function key(e: KeyboardEvent) {
    const n = palettes.length + 1;
    const at = chosenOwn ? palettes.length : palettes.findIndex((p) => p.id === prefs.p.palette);
    const next = e.key === "ArrowRight" || e.key === "ArrowDown" ? (at + 1) % n : e.key === "ArrowLeft" || e.key === "ArrowUp" ? (at + n - 1) % n : -1;
    if (next < 0) return;
    e.preventDefault();
    if (next < palettes.length) void prefs.set({ palette: palettes[next].id });
    else pickOwn();
    queueMicrotask(() => group.querySelectorAll<HTMLButtonElement>(":scope > button")[next]?.focus());
  }

  // Your own…: its themes open; the first of them is used when none is.
  function pickOwn() {
    ownOpen = true;
    if (!chosenOwn && mine[0]) useTheme(mine[0].id);
  }

  // A theme's mini window and swatches from its dark roles, Kyro's where it has none.
  function rolesOf(t: UserTheme): string[] {
    const k = palettes[0].roles;
    const d = t.dark;
    return [d["surface-1"] ?? k[0], d.bg ?? k[1], d["surface-2"] ?? k[2], d.accent ?? k[3], d.selection ?? k[4], d.track ?? k[5], d.user ?? k[6]];
  }
  function swatchesOf(t: UserTheme): string[] {
    const k = palettes[0].swatches;
    const d = t.dark;
    return [d.bg ?? k[0], d.accent ?? k[1], d.cyan ?? k[2], d.ok ?? k[3], d.orange ?? k[4]];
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
    <!-- the fourth card: a theme of your own (chosen: its colours, as the three show theirs) -->
    {#if ownTheme}
      {const r = $derived(rolesOf(ownTheme))}
      <button type="button" role="radio" aria-checked="true" tabindex="0" class="theme" onclick={() => (ownOpen = !ownOpen)}>
        <span class="mini" aria-hidden="true" style:background={r[1]}>
          <span class="mini-rail" style:background={r[0]}>
            <span style:background={r[4]}></span><span style:background={r[5]}></span><span style:background={r[5]}></span>
          </span>
          <span class="mini-body">
            <span class="mini-user" style:background={r[6]}></span>
            <span class="mini-line" style:background={r[5]}></span>
            <span class="mini-line short" style:background={r[5]}></span>
            <span class="mini-box" style:background={r[2]}><span style:background={r[3]}></span></span>
          </span>
        </span>
        <span class="sw" aria-hidden="true">
          {#each swatchesOf(ownTheme) as c, i (i)}<span style:background={c}></span>{/each}
        </span>
        <span class="tname">
          <span class="tn">{ownTheme.name}<Icon name="check" size={14} /></span>
          <span class="tl">Your own · its colour roles, edited here</span>
        </span>
      </button>
    {:else}
      <button
        type="button"
        role="radio"
        aria-checked={!!chosenOwn && !plugins.some((t) => t.id === chosenOwn)}
        tabindex={palettes.some((p) => p.id === prefs.p.palette) ? -1 : 0}
        class="theme yours"
        onclick={() => (ownOpen ? (ownOpen = false) : pickOwn())}>
        <span class="plus" aria-hidden="true"><Icon name="plus" size={18} /></span>
        <span class="tn">Your own…</span>
        <span class="tl">Import a theme file, or edit its colour roles</span>
      </button>
    {/if}
  </div>
  {#if ownOpen}
    <OwnThemes themes={mine} chosen={chosenOwn} dark={look.resolved !== "light"} onchoose={useTheme} onchanged={changed} />
  {/if}
  {#if plugins.length}
    <div class="from">
      <span>From plugins:</span>
      {#each plugins as t (t.id)}
        <button type="button" class="pill" aria-pressed={chosenOwn === t.id} onclick={() => useTheme(t.id)}>
          <span class="dots" aria-hidden="true">
            {#each ["bg", "ok", "warn"] as r (r)}<span style:background={t.dark[r] ?? "transparent"}></span>{/each}
          </span>{t.name}<span class="tl">· {t.from}</span>
        </button>
      {/each}
    </div>
  {/if}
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
      desc="Screenshots and attached pictures show as pictures. Off: a line of text each."
      said={prefs.said.pictures}>
      <span class="state-word">{prefs.p.pictures !== false ? "On" : "Off"}</span>
      <Toggle label="Pictures in the conversation" checked={prefs.p.pictures !== false} onchange={(v) => prefs.set({ pictures: v })} />
    </Row>
    <Row label="Picture size" desc="The most room one picture takes in the conversation; never larger than its pixels." said={prefs.said.pictureSize}>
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
  /* Your own… (the board's dashed card) */
  .theme.yours {
    align-items: center;
    justify-content: center;
    gap: 8px;
    min-height: 168px;
    border: 2px dashed var(--k-line);
    background: transparent;
    text-align: center;
  }
  .theme.yours[aria-checked="true"] {
    border-style: solid;
  }
  .plus {
    width: 36px;
    height: 36px;
    border-radius: 10px;
    background: var(--k-s3, var(--k-s2));
    color: var(--k-text2);
    display: flex;
    align-items: center;
    justify-content: center;
  }
  .from {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 8px;
    font: 400 12.5px/18px var(--k-font);
    color: var(--k-text2);
  }
  .pill {
    height: 28px;
    padding: 0 10px 0 6px;
    border-radius: 8px;
    border: 1px solid var(--k-line);
    background: var(--k-s1);
    color: var(--k-text);
    font: 400 12.5px/1 var(--k-font);
    display: inline-flex;
    align-items: center;
    gap: 8px;
    white-space: nowrap;
  }
  .pill[aria-pressed="true"] {
    border-color: var(--k-cyan);
    box-shadow: 0 0 0 1px var(--k-cyan);
  }
  .dots {
    display: inline-flex;
    gap: 3px;
  }
  .dots span {
    width: 10px;
    height: 10px;
    border-radius: 50%;
    box-shadow: inset 0 0 0 1px rgba(127, 127, 127, 0.45);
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
