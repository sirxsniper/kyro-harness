<script lang="ts">
  // Updates and about (SettingsAppearance board, last section): the version,
  // Kyro Desktop's own updates (Tell me, Install on their own or Off, and
  // Check now), "Check this setup", a bug report, the data folder and the
  // import from Kyro Code.
  import { settings } from "../ctx.svelte";
  import type { DoctorLine } from "../../../lib/contract";
  import Icon from "../ui/Icon.svelte";
  import Row from "../ui/Row.svelte";
  import Segmented from "../ui/Segmented.svelte";
  import Tile from "../ui/Tile.svelte";
  import Wordmark from "../ui/Wordmark.svelte";
  import { privacyURL, updateKind, updateLine, updateModes } from "./updates";

  const ctx = settings();
  const { app, backend, engine, update, open, prefs } = ctx;
  const u = $derived(update.info);
  const kind = $derived(updateKind(app, u));
  let checking = $state(false);
  let installing = $state(false);
  let failed = $state("");
  let report = $state<{ at: number; lines: DoctorLine[] } | undefined>();
  let reading = $state(false);
  let copied = $state(false);

  const releases = "https://github.com/sirxsniper/kyro-harness/releases";

  async function check() {
    checking = true;
    failed = "";
    try {
      update.info = await backend.update(true);
    } catch (e) {
      failed = e instanceof Error ? e.message : String(e);
    } finally {
      checking = false;
    }
  }

  async function install() {
    installing = true;
    failed = "";
    try {
      await backend.installUpdate();
    } catch (e) {
      failed = e instanceof Error ? e.message : String(e);
      installing = false;
    }
  }

  let version = $state("");
  /** Another release ("" the one before this), installed as an update is. */
  async function installVersion(v: string) {
    installing = true;
    failed = "";
    try {
      await backend.installVersion(v);
    } catch (e) {
      failed = e instanceof Error ? e.message : String(e);
      failed = failed.charAt(0).toUpperCase() + failed.slice(1) + ".";
      installing = false;
    }
  }

  /** "Check this setup": kyro doctor's findings for the project on screen
   * (the servers are pinged: it takes up to 15 s). */
  async function runDoctor() {
    reading = true;
    try {
      const r = await backend.doctor(ctx.folder);
      report = { at: Date.now(), lines: r.lines };
    } catch (e) {
      report = { at: Date.now(), lines: [{ group: "", label: "The check did not run", detail: e instanceof Error ? e.message : String(e), level: "warn" }] };
    } finally {
      reading = false;
    }
  }

  const groups = $derived.by(() => {
    const out: { name: string; lines: DoctorLine[] }[] = [];
    for (const l of report?.lines ?? []) {
      const last = out.at(-1);
      if (last && last.name === l.group) last.lines.push(l);
      else out.push({ name: l.group, lines: [l] });
    }
    return out;
  });

  async function copyReport() {
    if (!report) return;
    await backend.clipboardWrite(report.lines.map((l) => `${l.group ? l.group + " · " : ""}${l.label}${l.detail ? ": " + l.detail : ""}`).join("\n")).catch(() => undefined);
    copied = true;
    setTimeout(() => (copied = false), 2000);
  }

  const warnings = $derived(report?.lines.filter((l) => l.level === "warn").length ?? 0);
  const clock = (t: number) => new Date(t).toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" });
</script>

<div class="group">
  <h3 class="caption">About</h3>
  <div class="card">
    <div class="about">
      <Tile size={48} />
      <div class="about-text">
        <Wordmark width={120} word={18} />
        <span class="ver num">{app.name} {app.version} · engine {app.coreVersion}</span>
      </div>
      <button type="button" class="btn ghost small" onclick={() => backend.openExternal(u?.url || releases)}>Release notes<Icon name="external" size={14} /></button>
    </div>
  </div>
</div>

<div class="group">
  <h3 class="caption">Updates</h3>
  <div class="card">
    <Row
      label="Updates"
      desc={kind === "portable"
        ? "The portable app never checks and does not update itself: download the new file from the release page instead."
        : updateLine(prefs.p.updates)}
      said={prefs.said.updates}>
      {#snippet extra()}
        {#if kind !== "portable"}
          <span class="privacy">
            What the check sends:
            <button type="button" class="link" onclick={() => backend.openExternal(privacyURL)}>Privacy policy</button>
            <Icon name="external" size={12} />
          </span>
        {/if}
      {/snippet}
      {#if kind === "portable"}
        <span class="state-word">Not applicable</span>
      {:else}
        <Segmented label="Updates" options={updateModes} value={prefs.p.updates} onchange={(v) => prefs.set({ updates: v })} />
      {/if}
    </Row>
    {#if kind === "build"}
      <div class="info-line"><Icon name="info" size={14} /><span>Off in this build: a development or isolated Kyro Desktop does not update itself. Your choice is kept.</span></div>
    {:else if u && kind === "installed"}
      <div class="upd">
        {#if u.state === "downloading"}
          <span class="chip info"><Icon name="update" size={12} />Downloading v{u.latest}</span>
          <div class="bar" role="progressbar" aria-label="Download" aria-valuemin="0" aria-valuemax="100" aria-valuenow={Math.round((u.progress ?? 0) * 100)}>
            <span style:transform="scaleX({u.progress ?? 0})"></span>
          </div>
        {:else if u.state === "ready" || u.available}
          <span class="chip info"><Icon name="update" size={12} />v{u.latest} available</span>
          <span class="hint">Kyro Desktop restarts to use it; your sessions are saved and open again.</span>
          <div class="acts">
            <button type="button" class="btn ghost small" onclick={() => backend.openExternal(u.url || releases)}>Release notes</button>
            <button type="button" class="btn primary small" disabled={installing} onclick={install}>
              {#if installing}<Icon name="spinner" spin size={14} />{/if}Install and restart
            </button>
          </div>
        {:else}
          {#if u.state === "failed"}
            <span class="row-note bad"><Icon name="warn" size={12} />Could not check: {u.error}</span>
          {:else if u.state === "checking"}
            <span class="hint"><Icon name="spinner" spin size={12} />Asking GitHub…</span>
          {:else if u.latest}
            <span class="hint"><Icon name="check" size={12} />Kyro Desktop {u.current} is the newest.</span>
          {:else}
            <span class="hint">Not checked since Kyro Desktop started.</span>
          {/if}
          <div class="acts">
            <button type="button" class="btn small" disabled={checking || u.state === "checking"} onclick={check}>
              <Icon name={checking ? "spinner" : "refresh"} spin={checking} size={14} />Check now
            </button>
          </div>
        {/if}
        {#if failed}<span class="row-note bad">{failed}</span>{/if}
      </div>
    {/if}
    {#if kind === "installed"}
      <Row label="Install a version" labelFor="kds-version" desc="Another release of Kyro Desktop, older or newer, installed as an update is.">
        <form
          class="verform"
          onsubmit={(e) => {
            e.preventDefault();
            if (version.trim()) void installVersion(version.trim());
          }}>
          <input id="kds-version" class="input mono" placeholder="0.1.0" bind:value={version} spellcheck="false" autocomplete="off" />
          <button type="submit" class="btn small" disabled={!version.trim() || installing}>Install a version…</button>
        </form>
      </Row>
      <Row label="Go back to the previous version" desc="Installs the release before {app.version || 'this one'}; your sessions and settings stay.">
        <button type="button" class="btn small" disabled={installing} onclick={() => installVersion("")}>Go back to the previous version</button>
      </Row>
    {/if}
  </div>
</div>

<div class="group">
  <h3 class="caption">Check this setup</h3>
  <div class="card">
    <Row label="Check this setup" desc="Version and install, servers and sign-ins (each is pinged), the model, instructions, key store, sandbox and the tools Kyro uses.">
      <button type="button" class="btn small" aria-expanded={!!report} disabled={reading} onclick={runDoctor}>
        <Icon name={reading ? "spinner" : "checks"} spin={reading} size={14} />{report ? "Check again" : "Check this setup"}
      </button>
    </Row>
    {#if report}
      <div class="report kd-unfold" role="region" aria-label="Setup report">
        <div class="rep-head">
          <span>Checked {clock(report.at)}{#if warnings} · <span class="warnw">{warnings} {warnings === 1 ? "thing" : "things"} to look at</span>{/if}</span>
          <button type="button" class="btn ghost small" onclick={copyReport}><Icon name={copied ? "check" : "copy"} size={14} />{copied ? "Copied" : "Copy the report"}</button>
        </div>
        {#each groups as g (g.name)}
          {#if g.name}<span class="gname">{g.name}</span>{/if}
          <ul>
            {#each g.lines as l, i (i)}
              <li>
                <span class={["ic", l.level]}><Icon name={l.level === "ok" ? "check" : l.level === "warn" ? "warn" : "info"} size={14} /></span>
                <span class="lbl">{l.label}</span>
                <span class="det">{l.detail ?? ""}</span>
              </li>
            {/each}
          </ul>
        {/each}
      </div>
    {/if}
  </div>
</div>

<div class="group">
  <h3 class="caption">Files and help</h3>
  <div class="card">
    {#if engine.usable}
      <Row label="Save a bug report" desc="Saves the window, the conversation and settings, with no keys." said={engine.said.debug}>
        <button type="button" class="btn small" disabled={engine.busy !== ""} onclick={() => engine.command("debug", "debug")}><Icon name="export" size={14} />Save a bug report</button>
      </Row>
    {/if}
    <Row label="Data folder" desc="Settings, shortcuts, sessions, memory, snapshots, logs and your extensions.">
      {#snippet extra()}<span class="path mono">{app.home}</span>{/snippet}
      <button type="button" class="btn small" onclick={() => backend.openPath({ path: app.home, how: "default" })}><Icon name="folder" size={14} />Open</button>
    </Row>
    <Row
      label="Import from Kyro Code"
      desc="Servers and keys, your instructions and memory, skills, commands and agents, MCP servers and plugins. Nothing is moved; Kyro Code keeps working.">
      <button type="button" class="btn small" onclick={() => open("import")}><Icon name="export" size={14} />Import from Kyro Code…</button>
    </Row>
    {#if app.platform === "windows" && !app.portable}
      <div class="info-line"><Icon name="info" size={14} /><span>Uninstall from Windows Settings › Apps. Your data folder stays unless you ask.</span></div>
    {/if}
  </div>
</div>

<style>
  .verform {
    display: flex;
    gap: 8px;
    align-items: center;
  }
  .verform .input {
    width: 110px;
  }
  .about {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 16px;
    padding: 16px;
  }
  .about-text {
    flex: 1;
    min-width: 200px;
    display: flex;
    flex-direction: column;
    gap: 8px;
  }
  .ver {
    font: 400 13px/18px var(--k-font);
    color: var(--k-text2);
  }
  .privacy {
    display: inline-flex;
    align-items: center;
    gap: 4px;
    font: 400 12.5px/18px var(--k-font);
    color: var(--k-text3);
  }
  .privacy :global(svg) {
    color: var(--k-cyan-text);
  }
  .upd {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 10px 12px;
    padding: 12px 16px;
  }
  .upd .hint {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    font: 400 12.5px/18px var(--k-font);
    color: var(--k-text2);
  }
  .acts {
    display: flex;
    gap: 8px;
    margin-left: auto;
  }
  .bar {
    flex: 1 1 200px;
    height: 4px;
    border-radius: 2px;
    background: var(--k-track);
    overflow: hidden;
  }
  .bar span {
    display: block;
    height: 100%;
    background: var(--k-cyan);
    transform-origin: left;
    transition: transform 300ms cubic-bezier(0.2, 0.8, 0.2, 1);
  }
  .report {
    padding: 12px 16px 16px;
    display: flex;
    flex-direction: column;
    gap: 8px;
  }
  .rep-head {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    font: 500 12.5px/18px var(--k-font);
    color: var(--k-text2);
  }
  .gname {
    margin-top: 4px;
    font: 600 11px/16px var(--k-font);
    letter-spacing: 0.06em;
    text-transform: uppercase;
    color: var(--k-text3);
  }
  .warnw {
    color: var(--k-warn-text);
  }
  ul {
    list-style: none;
    margin: 0;
    padding: 0;
    display: flex;
    flex-direction: column;
    border: 1px solid var(--k-line-soft);
    border-radius: 8px;
    background: var(--k-bg);
  }
  li {
    display: grid;
    grid-template-columns: 20px minmax(120px, 0.6fr) minmax(0, 1.4fr);
    gap: 8px;
    align-items: start;
    padding: 8px 12px;
    font: 400 12.5px/18px var(--k-font);
  }
  li + li {
    border-top: 1px solid var(--k-line-soft);
  }
  .ic {
    padding-top: 2px;
    color: var(--k-text3);
  }
  .ic.ok {
    color: var(--k-ok);
  }
  .ic.warn {
    color: var(--k-warn);
  }
  .lbl {
    font-weight: 500;
  }
  .det {
    color: var(--k-text2);
    overflow-wrap: anywhere;
  }
  .path {
    font-size: 12px;
    color: var(--k-text3);
    overflow-wrap: anywhere;
  }
</style>
