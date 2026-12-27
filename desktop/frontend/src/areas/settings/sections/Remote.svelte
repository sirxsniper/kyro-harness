<script lang="ts">
  // Remote control (SettingsSafety board, lower half): this computer (remote
  // control for new sessions, the name the console lists it by), the
  // session on screen shared with the Kyro console (/remote-control), its
  // address as a QR code and who watches, what a page can do, and the
  // sessions running beside it (background sessions).
  import { getApp } from "../../shell/app.svelte";
  import { openBackgroundTask } from "../../prompts/dialogs.svelte";
  import type { Session } from "../../../lib/session/store.svelte";
  import { settings } from "../ctx.svelte";
  import Icon from "../ui/Icon.svelte";
  import NeedSession from "../ui/NeedSession.svelte";
  import Row from "../ui/Row.svelte";
  import Toggle from "../ui/Toggle.svelte";
  import { seen } from "../ui/seen";
  import type { IconName } from "../icons";

  const { engine, open, prefs, backend } = settings();
  const shell = getApp();
  const remote = $derived(engine.session?.t.state.desktop?.remote);
  const on = $derived(!!remote && remote.state !== "ended");
  let visible = $state(false);

  $effect(() => {
    if (visible && engine.usable) void engine.loadConfig();
  });

  // What the switch's own word does not say: connecting, retrying, viewers, or why it went off.
  const stateLine = $derived.by(() => {
    if (!remote || remote.state === "ended") return remote?.why ? `Off · ${remote.why}` : "";
    if (remote.state === "connecting") return "Connecting…";
    if (remote.state === "retrying") return `Not connected, trying again${remote.why ? ` · ${remote.why}` : ""}`;
    const n = remote.viewers ?? 0;
    return n === 0 ? "On · no page is open yet" : `On · ${n} ${n === 1 ? "page" : "pages"} watching`;
  });

  function set(v: boolean) {
    // the engine's own words beside it (on, off, or why it could not), never "Saved"
    void engine.command("remote", "remote-control", v ? "" : "off", [], { echo: true }).then((r) => {
      // The code only when it started: not when the engine said why it could not (no account sign-in, no console).
      const refused = r.said.some((s) => s.level === "warn" || s.level === "error");
      if (v && r.ok && !refused) open("remote");
    });
  }

  // This device's name: saved when the field is left or Enter is pressed.
  // svelte-ignore state_referenced_locally (edited here, saved on Enter)
  let device = $state(prefs.p.deviceName ?? "");
  function saveDevice() {
    const v = device.trim();
    if (v !== (prefs.p.deviceName ?? "")) void prefs.set({ deviceName: v });
  }

  const can: [IconName, string][] = [
    ["text", "Send messages, pictures and files"],
    ["command", "Run commands (not copy, keys, worktree, quit or remote control)"],
    ["options", "Change mode, effort, Ultracode, Filters, models and subagents"],
    ["checks", "Answer every card; the first answer wins"],
    ["close", "Stop, take back and answer now"],
    ["lock", "It never loads a model unasked."],
  ];

  // The sessions running beside the one on screen.
  const background = $derived((shell?.sessions.list ?? []).filter((s) => s.info.state !== "ended" && s.id !== engine.session?.id));
  const name = (s: Session) => s.status?.title || s.info.folder.split(/[\\/]/).pop() || s.id;
  function since(t: number): string {
    const m = Math.max(0, Math.round((Date.now() - t) / 60000));
    return m < 1 ? "just now" : m < 60 ? `${m}m` : `${Math.floor(m / 60)}h ${m % 60}m`;
  }
  function line(s: Session): string {
    const r = s.t.state.desktop?.remote;
    if (r && r.state !== "ended") return `remote · ${r.viewers ?? 0} watching`;
    const st = s.status?.state;
    return st === "working" ? `running ${since(s.info.started)}` : st === "waiting" ? "waits for you" : `idle · started ${since(s.info.started)}${since(s.info.started) === "just now" ? "" : " ago"}`;
  }
  function openIt(s: Session) {
    shell?.show(s.id);
  }
  async function stopAll() {
    for (const s of background) await shell?.closeSession(s.id);
  }
</script>

<div class="group" {@attach seen(() => (visible = true))}>
  <h3 class="caption">This computer</h3>
  <div class="card">
    <Row
      label="Remote control for new sessions"
      desc="Each new session turns remote control on once it is ready."
      note="Needs your Kyro account sign-in (not an API key) and two-step sign-in on the console."
      noteLevel="quiet"
      said={prefs.said.remoteNewSessions}>
      <span class="state-word">{prefs.p.remoteNewSessions ? "On" : "Off"}</span>
      <Toggle label="Remote control for new sessions" checked={!!prefs.p.remoteNewSessions} onchange={(v) => prefs.set({ remoteNewSessions: v })} />
    </Row>
    <Row
      label="This device's name"
      labelFor="kds-device"
      desc="How the Kyro console lists this computer, for its sign-in and remote control."
      note={prefs.p.deviceName ? "Applies from a session's next start and its next sign-in." : undefined}
      noteLevel="quiet"
      said={prefs.said.deviceName}>
      <input
        id="kds-device"
        class="input device"
        placeholder={engine.cfg?.device || "This computer"}
        bind:value={device}
        spellcheck="false"
        autocomplete="off"
        onblur={saveDevice}
        onkeydown={(e) => e.key === "Enter" && (e.currentTarget as HTMLInputElement).blur()} />
    </Row>
  </div>
</div>

{#if !engine.usable}
  <NeedSession />
{:else}
  <div class="group">
    <h3 class="caption">This session</h3>
    <div class="card">
      <Row
        label="Share this session to your phone"
        desc="Open it from your phone, or any browser signed in to your Kyro account, through the Kyro console."
        said={engine.said.remote}>
        {#snippet extra()}
          {#if stateLine}
            <span class={["state", { live: remote?.state === "connected", wait: remote?.state === "retrying" || remote?.state === "connecting" }]}>
              <span class={["dot", remote?.state === "connected" ? "ok" : remote?.state === "retrying" ? "warn" : on ? "cyan" : ""]} aria-hidden="true"></span>
              {stateLine}
            </span>
          {/if}
        {/snippet}
        {#if on}
          <button type="button" class="btn small" onclick={() => open("remote")}><Icon name="qr" size={14} />Show the code</button>
        {/if}
        <span class="state-word">{on ? "On" : "Off"}</span>
        <Toggle
          label="Remote control for this session"
          checked={on}
          busy={engine.busy === "remote"}
          disabled={engine.busy !== "" && engine.busy !== "remote"}
          onchange={set} />
      </Row>
      <Row label="What a page can do" desc="A page goes through the same permission checks as this window.">
        {#snippet extra()}
          <ul class="can">
            {#each can as [icon, text] (text)}
              <li><Icon name={icon} size={14} />{text}</li>
            {/each}
          </ul>
        {/snippet}
      </Row>
    </div>
  </div>
{/if}

<div class="group">
  <div class="caption-row">
    <h3 class="caption">Background sessions</h3>
    <span class="meta">{background.length ? `${background.length} running` : ""}</span>
  </div>
  <div class="card">
    {#each background as s (s.id)}
      {const st = $derived(s.status?.state)}
      <div class="item bg">
        <span class={["dot", st === "working" ? "cyan" : st === "waiting" ? "warn" : "ok"]} aria-hidden="true"></span>
        <div class="item-main">
          <span class="item-name">{name(s)}</span>
          <span class="item-sub">{line(s)}</span>
        </div>
        <div class="item-acts">
          <button type="button" class="btn small" onclick={() => openIt(s)}>Open</button>
          {#if s.info.log}<button type="button" class="btn ghost small" onclick={() => backend.openPath({ path: s.info.log!, how: "editor" })}>Logs</button>{/if}
          <button type="button" class="btn ghost small" onclick={() => shell?.closeSession(s.id)}>Stop</button>
        </div>
      </div>
    {:else}
      <div class="empty-line">None: only the session on screen runs.</div>
    {/each}
    <div class="foot">
      <button type="button" class="btn small" disabled={!shell} onclick={() => openBackgroundTask(shell?.folder ?? "")}><Icon name="agent" size={14} />Run a task in the background…</button>
      {#if background.length > 1}<button type="button" class="btn ghost small" onclick={stopAll}>Stop all</button>{/if}
      <span class="hint">Each runs in a session of its own; the rail lists it.</span>
    </div>
  </div>
</div>

<style>
  .state {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    margin-top: 6px;
    font: 500 12.5px/18px var(--k-font);
    color: var(--k-text3);
  }
  .state.live {
    color: var(--k-ok-text);
  }
  .state.wait {
    color: var(--k-warn-text);
  }
  .device {
    width: 300px;
  }
  .can {
    list-style: none;
    margin: 8px 0 0;
    padding: 0;
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(280px, 1fr));
    gap: 6px 16px;
    font: 400 13px/20px var(--k-font);
    color: var(--k-text);
  }
  .can li {
    display: flex;
    align-items: center;
    gap: 8px;
  }
  .can li :global(svg) {
    color: var(--k-text3);
  }
  .item.bg {
    gap: 8px 12px;
  }
</style>
