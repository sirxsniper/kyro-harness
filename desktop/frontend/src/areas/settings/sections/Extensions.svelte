<script lang="ts">
  // Extensions (SettingsExtensions board): MCP servers (state, tools, on or
  // off, reconnect, sign in, add, remove, check), skills, plugins (on or
  // off, add, update, remove), hooks by event, your agents, your commands
  // and code intelligence. What the session loaded is desktop.extensions;
  // turning a server on or off and signing in are /mcp's own picker;
  // adding, removing and the plugins are the backend's setup (kyro plugin,
  // kyro mcp), then /reload.
  import type { DesktopExtensions, MCPCheck, SetupLine, SetupResult } from "../../../lib/contract";
  import { giveBack } from "../../prompts/held.svelte";
  import { getApp } from "../../shell/app.svelte";
  import { settings } from "../ctx.svelte";
  import Check from "../ui/Check.svelte";
  import Choice from "../ui/Choice.svelte";
  import Icon from "../ui/Icon.svelte";
  import Menu, { type MenuItem } from "../ui/Menu.svelte";
  import NeedSession from "../ui/NeedSession.svelte";
  import Segmented from "../ui/Segmented.svelte";
  import Toggle from "../ui/Toggle.svelte";
  import SetupLines from "../ui/SetupLines.svelte";
  import { seen } from "../ui/seen";
  import { count } from "../ui/words";

  type Mcp = DesktopExtensions["mcp"][number];
  type Plugin = DesktopExtensions["plugins"][number];

  const ctx = settings();
  const { engine, backend, setup } = ctx;
  const shell = getApp();
  let visible = $state(false);
  let open = $state<Record<string, boolean>>({});
  let confirm = $state("");
  let out = $state<Record<string, { lines: SetupLine[]; error?: string; loaded?: boolean }>>({});
  let busy = $state("");

  $effect(() => {
    if (visible && engine.usable && !engine.ext) void engine.loadExt();
    if (visible && engine.usable) void engine.loadConfig();
  });

  const x = $derived(engine.ext);
  const cfg = $derived(engine.cfg);
  const from = (src: string) =>
    src === "user" ? "yours" : src === "project" ? "this project" : src === "built-in" ? "built in" : src.startsWith("other") ? "other tools'" : src.replace(/^plugin /, "plugin: ");
  /** The source chip's colour (SettingsExtensions board): built in, yours, this project, a plugin, another tool's. */
  const srcKind = (src: string) => (src === "built-in" ? "built" : src === "user" ? "yours" : src === "project" ? "project" : src.startsWith("plugin") ? "plugin" : "other");

  // ---- after a setup change: /reload loads it into this session when it is idle
  async function done(key: string, r: SetupResult | undefined, what: string) {
    if (!r) return;
    out[key] = { lines: r.lines };
    if (!r.reload) return;
    if (engine.session?.status?.state === "working") {
      engine.say(key, what + ". It applies when Kyro finishes this turn and you reload extensions.", "info");
      return;
    }
    await engine.command(key, "reload", "", [], { quiet: true, affects: ["ext"] });
    out[key] = { lines: r.lines, loaded: true };
    engine.say(key, what + " and loaded.", "ok");
  }

  /** Puts /name in the session's message box and shows the conversation:
   * the next message goes with that skill or command (Use now, New agent). */
  function useNow(name: string) {
    const id = engine.session?.info.id;
    if (!id) return;
    giveBack(id, "/" + name + " ");
    shell?.back();
  }

  async function act(key: string, f: () => Promise<SetupResult | undefined>, what: string) {
    busy = key;
    delete out[key];
    if (key === "mcp") delete out["mcp-check"];
    try {
      await done(key, await f(), what);
    } catch (e) {
      out[key] = { lines: [], error: e instanceof Error ? e.message : String(e) };
    } finally {
      busy = "";
    }
  }

  // ---- MCP servers
  /** A failure as the window says it: the terminal's way out (kyro mcp
   * login x, /mcp) left off, as the row has its own Sign in. */
  const why = (e = "") => e.replace(/:?\s*(kyro mcp login \S+)(,?\s*or \/mcp)?\.?$/i, "").replace(/,?\s*or \/mcp\b\.?$/i, "").trim() || "no answer";
  const mcpState = (m: Mcp) =>
    m.state === "connected"
      ? `${count(m.tools.length, "tool")}${m.needs_sign_in ? ", but your sign-in has ended" : m.signed_in ? ", signed in" : ""}`
      : m.needs_sign_in
        ? "Needs sign-in"
        : m.state === "failed"
          ? `failed: ${why(m.error)}`
          : m.state === "off"
            ? "off"
            : "connecting…";
  const level = (m: Mcp) => (m.needs_sign_in ? "warn" : m.state === "failed" ? "bad" : m.state === "connected" ? "ok" : "");
  const counts = $derived.by(() => {
    const ms = x?.mcp ?? [];
    const parts = [`${ms.filter((m) => m.state === "connected" && !m.needs_sign_in).length} connected`];
    const n = (f: (m: Mcp) => boolean, w: string) => {
      const c = ms.filter(f).length;
      if (c) parts.push(`${c} ${w}`);
    };
    n((m) => !!m.needs_sign_in, "needs sign-in");
    n((m) => m.state === "failed" && !m.needs_sign_in, "failed");
    n((m) => m.state === "off", "off");
    return parts.join(" · ");
  });

  function picker(name: string, action: string) {
    // the engine's words ("Reconnected kd-echo: 1 tool."), never "Saved"
    void engine.change("mcp", [{ pick: name }, { pick: action }], { echo: true, affects: ["mcp", "ext"] });
  }

  function mcpMenu(m: Mcp): MenuItem[] {
    const items: MenuItem[] = [
      m.state === "failed"
        ? { label: "Show why it failed", icon: "info", onselect: () => (open[m.name] = true) }
        : { label: open[m.name] ? "Hide its tools" : "Show its tools", icon: "plug", side: String(m.tools.length), onselect: () => (open[m.name] = !open[m.name]) },
      { label: "Reconnect", icon: "refresh", disabled: m.state === "off", onselect: () => picker(m.name, "Reconnect") },
      m.state === "off" ? { label: "Turn on", icon: "play", onselect: () => picker(m.name, "Turn on") } : { label: "Turn off", icon: "close", onselect: () => picker(m.name, "Turn off") },
      m.signed_in ? { label: "Sign out", desc: "forget your sign-in to it", icon: "sign-out", onselect: () => picker(m.name, "Sign out") } : { label: "Sign in", desc: "in your browser", icon: "sign-in", onselect: () => picker(m.name, "Sign in") },
      { label: "Check it", icon: "checks", onselect: () => check(m.name) },
    ];
    if (m.source === "user" || m.source === "project") items.push({ label: "Remove…", icon: "trash", danger: true, sep: true, onselect: () => (confirm = "mcp:" + m.name) });
    return items;
  }

  let checks = $state<MCPCheck[] | undefined>();
  async function check(name = "") {
    busy = "mcp-check";
    // a check answers by itself: no earlier result or word stays under it
    delete out.mcp;
    delete engine.said.mcp;
    try {
      const r = await backend.mcpServer({ action: "doctor", name, folder: ctx.folder });
      checks = r.servers ?? [];
      out["mcp-check"] = { lines: r.lines };
    } catch (e) {
      out["mcp-check"] = { lines: [], error: e instanceof Error ? e.message : String(e) };
    } finally {
      busy = "";
    }
  }

  function removeMcp(m: Mcp) {
    confirm = "";
    void act("mcp", () => backend.mcpServer({ action: "remove", name: m.name, folder: ctx.folder, project: m.source === "project", yes: true }), `Removed ${m.name}`);
  }

  // The Add an MCP server form.
  let adding = $state(false);
  let kind = $state<"stdio" | "http">("http");
  let f = $state({ name: "", target: "", args: "", env: "", client: "", share: false });
  let headers = $state<{ k: string; v: string }[]>([{ k: "", v: "" }]);
  let formErr = $state("");

  function splitArgs(s: string): string[] {
    return [...s.matchAll(/"([^"]*)"|(\S+)/g)].map((m) => m[1] ?? m[2]);
  }

  function addMcp(e: SubmitEvent) {
    e.preventDefault();
    formErr = "";
    const name = f.name.trim();
    if (!/^[A-Za-z0-9_.-]+$/.test(name)) return void (formErr = "Name it with letters, digits, dots, dashes or underscores.");
    if (!f.target.trim()) return void (formErr = kind === "http" ? "Give the server's address." : "Give the command that starts it.");
    const env = Object.fromEntries(
      f.env
        .split("\n")
        .map((l) => l.trim())
        .filter((l) => l.includes("="))
        .map((l) => [l.slice(0, l.indexOf("=")).trim(), l.slice(l.indexOf("=") + 1).trim()]),
    );
    const hs = Object.fromEntries(headers.filter((h) => h.k.trim()).map((h) => [h.k.trim(), h.v]));
    const req =
      kind === "http"
        ? { action: "add" as const, name, url: f.target.trim(), headers: hs, clientId: f.client.trim() || undefined }
        : { action: "add" as const, name, command: f.target.trim(), args: splitArgs(f.args), env };
    void act(
      "mcp",
      async () => {
        const r = await setup.run((yes, answer) => backend.mcpServer({ ...req, folder: ctx.folder, project: f.share, yes, answer }));
        if (r?.done) {
          adding = false;
          f = { name: "", target: "", args: "", env: "", client: "", share: false };
          headers = [{ k: "", v: "" }];
        }
        return r;
      },
      `Added ${name}`,
    );
  }

  // ---- plugins
  function pluginLine(p: Plugin): string {
    if (p.state === "problem") return "not loaded: " + (p.problem ?? "a problem");
    if (p.state === "replaced") return "replaced by the project's plugin";
    return [p.version && "v" + p.version, p.adds].filter(Boolean).join(" · ");
  }

  function togglePlugin(p: Plugin, on: boolean) {
    void act(
      "plugins",
      () => backend.plugin({ action: on ? "enable" : "disable", name: p.name, folder: ctx.folder, project: p.scope === "project", yes: true }),
      `${p.name} turned ${on ? "on" : "off"}`,
    );
  }

  let plAdding = $state(false);
  let plSource = $state("");
  let plProject = $state(false);

  function addPlugin(e: SubmitEvent) {
    e.preventDefault();
    const source = plSource.trim();
    if (!source) return;
    void act(
      "plugins",
      async () => {
        const r = await setup.run((yes) => backend.plugin({ action: "add", source, folder: ctx.folder, project: plProject, yes }));
        if (r?.done) {
          plAdding = false;
          plSource = "";
        }
        return r;
      },
      "Installed",
    );
  }

  async function pickPluginFolder() {
    const dir = await backend.pickFolder({ title: "A plugin's folder" }).catch(() => "");
    if (dir) plSource = dir;
  }

  const hookWords: Record<string, string> = {
    session_start: "Session start",
    user_prompt: "Your message",
    pre_tool: "Before a tool",
    post_tool: "After a tool",
    tool_failed: "A tool failed",
    pre_compact: "Before compacting",
    agent_end: "An agent ended",
    attention: "Kyro needs you",
    stop: "The turn ended",
    session_end: "Session end",
  };
  const hookCount = $derived((x?.hooks ?? []).reduce((n, h) => n + h.hooks.length, 0));
  // Every event is shown (with "No hooks"), in the engine's order, with its line from the board.
  const hookLines: Record<string, string> = {
    session_start: "Its output joins the instructions",
    user_prompt: "Its output goes with your message",
    pre_tool: "Exit 2 blocks the call, with a reason",
    post_tool: "Runs after each call that matches",
    tool_failed: "Its output is added to the result",
    pre_compact: "Its output is what the summary must keep",
    agent_end: "Runs when a subagent finishes",
    attention: "A card waits or long work ended; runs with alerts off too",
    stop: "Runs when each turn ends",
    session_end: "Has 10 seconds to finish",
  };
  const toolEvents = ["pre_tool", "post_tool", "tool_failed"];
  /** One of yours (settings.json): it can be removed here. */
  const yours = (event: string, k: { command: string; match?: string; plugin?: string }) =>
    k.plugin ? undefined : cfg?.hooks.find((h) => h.event === event && h.command === k.command && (h.match ?? "") === (k.match ?? ""));
  let hookAdding = $state(false);
  let hEvent = $state("post_tool");
  let hMatch = $state("");
  let hCmd = $state("");
  async function addHook(e: SubmitEvent) {
    e.preventDefault();
    if (!hCmd.trim()) return;
    const ok = await engine.setConfig("hooks", "hook_add", { event: hEvent, match: toolEvents.includes(hEvent) ? hMatch.trim() : "", command: hCmd.trim() }, { reload: true, affects: ["ext"] });
    if (ok) {
      hookAdding = false;
      hMatch = "";
      hCmd = "";
    }
  }

  // Other tools' skill folders (settings.json other_skills), loaded by a reload.
  const folders = $derived(cfg?.other_skills ?? []);
  async function addFolder() {
    const dir = await backend.pickFolder({ title: "Another tool's skills folder" }).catch(() => "");
    if (dir && !folders.some((f) => f.path === dir)) void engine.setConfig("other", "other_skills", [...folders.map((f) => f.path), dir], { reload: true, affects: ["ext"] });
  }
  function removeFolder(path: string) {
    void engine.setConfig(
      "other",
      "other_skills",
      folders.filter((f) => f.path !== path).map((f) => f.path),
      { reload: true, affects: ["ext"] },
    );
  }
</script>

{#if !engine.usable}
  <NeedSession />
{:else}
  <div class="group" {@attach seen(() => (visible = true))}>
    <div class="caption-row">
      <h3 class="caption">MCP servers</h3>
      <span class="meta">{x ? counts : engine.value("mcp")}</span>
    </div>
    <div class="card">
      {#if !x}
        {#if engine.extError}<div class="empty-line">{engine.extError}</div>{:else}<div class="skeleton" aria-busy="true"></div>{/if}
      {:else}
        {#if x.untrusted}
          <div class="info-line"><Icon name="lock" size={14} /><span>This folder is not trusted yet: its own MCP servers, skills, hooks and plugins wait for that.</span></div>
        {/if}
        {#each x.mcp as m (m.name + m.source)}
          <div class="item">
            <span class="item-icon" aria-hidden="true"><Icon name="plug" /></span>
            <div class="item-main">
              <span class="item-name">{m.name}<span class="src">{from(m.source)}</span></span>
              <span class={["item-sub", "st", level(m)]}>
                <span class={["dot", level(m)]} aria-hidden="true"></span>{mcpState(m)}
                {#if m.needs_sign_in}
                  · <button type="button" class="link" onclick={() => picker(m.name, "Sign in")}>Sign in</button>
                {:else if m.state === "failed"}
                  · <button type="button" class="link" onclick={() => (open[m.name] = !open[m.name])}>{open[m.name] ? "Hide why" : "Show why it failed"}</button>
                {:else if m.state === "off"}
                  · <button type="button" class="link" onclick={() => picker(m.name, "Turn on")}>Turn on</button>
                {/if}
              </span>
            </div>
            {#if confirm === "mcp:" + m.name}
              <div class="item-acts kd-unfold" role="group" aria-label="Remove {m.name}?">
                <span class="ask">Remove {m.name}?</span>
                <button type="button" class="btn danger-solid small" onclick={() => removeMcp(m)}>Remove it</button>
                <button type="button" class="btn small" onclick={() => (confirm = "")}>Keep it</button>
              </div>
            {:else}
              <div class="item-acts"><Menu label="More for {m.name}" items={mcpMenu(m)} /></div>
            {/if}
            {#if open[m.name]}
              <div class="more kd-unfold">
                <span class="mono target">{m.transport} · {m.target}</span>
                {#if m.state === "failed"}
                  <span class="why">{m.error ?? "It did not answer."}{#if m.log} The last lines it wrote are in <span class="mono">{m.log}</span>.{/if}</span>
                {:else if m.tools.length}
                  <div class="tools">{#each m.tools as t (t)}<code>{t}</code>{/each}</div>
                {:else}
                  <span class="why">No tools yet.</span>
                {/if}
              </div>
            {/if}
          </div>
        {:else}
          <div class="empty-line">No MCP servers yet. Add one, or a plugin that brings one.</div>
        {/each}
      {/if}
      <div class="info-line"><Icon name="info" size={14} /><span>Tools a server marks read-only never ask; others ask, in Auto too.</span></div>
      <div class="row">
        <div class="row-text">
          <span class="row-head">
            <span class="row-label">Tools in the model's list</span>
            {#if engine.said.mcptools?.level === "ok"}<span class="saved ok" role="status"><Icon name="check" size={12} />{engine.said.mcptools.text}</span>{/if}
          </span>
          <span class="row-desc">Automatic lists them while they are few (up to 12). On demand: the model finds and calls them when it needs one, which keeps the prompt cache.</span>
          <span class="row-note quiet"><Icon name="info" size={12} />Applies from the next start.</span>
          {#if engine.said.mcptools && engine.said.mcptools.level !== "ok"}<span class="row-note bad" role="status"><Icon name="warn" size={12} />{engine.said.mcptools.text}</span>{/if}
        </div>
        <div class="row-ctl">
          <Segmented
            label="Tools in the model's list"
            options={[
              { value: "auto", label: "Automatic" },
              { value: "direct", label: "Listed" },
              { value: "on_demand", label: "On demand" },
            ]}
            value={cfg?.mcp_tools}
            busy={engine.busy === "mcptools"}
            disabled={!cfg || (engine.busy !== "" && engine.busy !== "mcptools")}
            onchange={(v) => engine.setConfig("mcptools", "mcp_tools", v)} />
        </div>
      </div>
      {#if checks}
        <div class="checks kd-unfold" role="region" aria-label="Server checks">
          {#each checks as c (c.name)}
            <div class="chk">
              <span class={["dot", c.state === "connected" ? "ok" : c.state === "failed" ? "bad" : ""]} aria-hidden="true"></span>
              <span class="cn">{c.name}</span>
              <span class="cd">
                {c.state === "connected" ? `answers · ${count(c.tools.length, "tool")}${c.tookMs ? ` · ${c.tookMs} ms` : ""}` : c.state === "failed" ? `failed: ${why(c.why)}` : "off"}
                {#if c.unset?.length} · not set: {c.unset.join(", ")}{/if}
              </span>
            </div>
          {/each}
        </div>
      {/if}
      <div class="foot">
        <button type="button" class="btn primary small" aria-expanded={adding} onclick={() => (adding = !adding)}><Icon name="plus" size={14} />Add an MCP server</button>
        <button type="button" class="btn ghost small" disabled={busy === "mcp-check"} onclick={() => check("")}>
          <Icon name={busy === "mcp-check" ? "spinner" : "checks"} spin={busy === "mcp-check"} size={14} />Check all servers
        </button>
        {#if engine.said.mcp}<span class={["saved", engine.said.mcp.level]} role="status">{engine.said.mcp.text}</span>{/if}
      </div>
      {#if out.mcp || out["mcp-check"]}<SetupLines {...out.mcp ?? out["mcp-check"]!} />{/if}
      {#if adding}
        <form class="add kd-unfold" aria-label="Add an MCP server" onsubmit={addMcp}>
          <div class="add-head">
            <span class="row-label">Add an MCP server</span>
            <Segmented
              label="How Kyro reaches it"
              options={[
                { value: "stdio", label: "Command (stdio)" },
                { value: "http", label: "Address (HTTP)" },
              ]}
              value={kind}
              onchange={(v) => (kind = v)} />
          </div>
          <div class="grid2">
            <label class="field-label">Name<input class="input" bind:value={f.name} placeholder="sentry" spellcheck="false" /></label>
            <label class="field-label">{kind === "http" ? "Address" : "Command"}<input
                class="input mono"
                bind:value={f.target}
                placeholder={kind === "http" ? "https://mcp.example.com/mcp" : "npx"}
                spellcheck="false" /></label>
          </div>
          {#if kind === "http"}
            <div class="field-label">
              <span>Headers</span>
              {#each headers as h, i (i)}
                <div class="grid2">
                  <label><span class="sr">Header name</span><input class="input mono" bind:value={h.k} placeholder="Authorization" /></label>
                  <label><span class="sr">Header value</span><input class="input mono" bind:value={h.v} placeholder={"Bearer ${TOKEN}"} /></label>
                </div>
              {/each}
              <button type="button" class="btn ghost small add-h" onclick={() => headers.push({ k: "", v: "" })}><Icon name="plus" size={14} />Add a header</button>
            </div>
            <label class="field-label">Client id (optional)<input class="input mono" bind:value={f.client} placeholder="only when the server gives none" /></label>
          {:else}
            <label class="field-label">Arguments<input class="input mono" bind:value={f.args} placeholder={"-y @modelcontextprotocol/server-postgres ${DATABASE_URL}"} /></label>
            <label class="field-label">Environment, one NAME=value a line<textarea class="input mono area" rows="2" bind:value={f.env} placeholder={"API_KEY=${MY_KEY}"}></textarea></label>
          {/if}
          <Check bind:checked={f.share}><span>Share with the project</span><span class="row-desc">Saved in .kyro/settings.json for everyone</span></Check>
          <p class="row-desc"><code>{"${NAME}"}</code> reads a key from the environment. A key written out here is saved in the settings file as it is, unless you take the <code>{"${NAME}"}</code> Kyro offers in its place.</p>
          {#if formErr}<p class="row-note bad" role="alert">{formErr}</p>{/if}
          <div class="dlg-buttons">
            <button type="button" class="btn" onclick={() => (adding = false)}>Cancel</button>
            <button type="submit" class="btn primary" disabled={busy === "mcp"}>{#if busy === "mcp"}<Icon name="spinner" spin size={14} />{/if}Add the server</button>
          </div>
        </form>
      {/if}
    </div>
  </div>

  <div class="group">
    <div class="caption-row">
      <h3 class="caption">Skills</h3>
      <span class="meta">{x ? count(x.skills.length, "skill") : ""}</span>
    </div>
    <div class="card">
      <p class="intro lead-in">The model sees each skill's name and line, and reads the whole skill only when it needs it. Use now sends your next message with that skill.</p>
      {#each x?.skills ?? [] as s (s.name + s.source)}
        <div class="line item">
          <Icon name="sparkle" />
          <span class="ln-name mono" title={s.name}>{s.name}</span>
          <span class="ln-desc" title={s.description}>{s.description}</span>
          <span class={["chip", "src-" + srcKind(s.source)]}>{from(s.source)}</span>
          <button type="button" class="btn ghost small use" aria-label="Use {s.name} now" onclick={() => useNow("skill:" + s.name)}>Use now</button>
        </div>
      {:else}
        <div class="empty-line">{x ? "No skills loaded." : ""}</div>
      {/each}
      <div class="sub-row">
        <div class="row-text">
          <span class="row-head">
            <span class="row-label">Other tools' skill folders</span>
            {#if engine.said.other?.level === "ok"}<span class="saved ok" role="status"><Icon name="check" size={12} />{engine.said.other.text}</span>{/if}
          </span>
          <span class="row-desc">Load skills written for another tool too. Yours only, never a project's.</span>
          {#if engine.said.other && engine.said.other.level !== "ok"}<span class="row-note warn" role="status"><Icon name="info" size={12} />{engine.said.other.text}</span>{/if}
        </div>
        <div class="folders">
          {#each folders as fo (fo.path)}
            <div class="folder">
              <span class="fp mono" title={fo.path}>{fo.path}</span>
              <span class="fn">{fo.skills < 0 ? "not found" : fo.skills === 0 ? "empty" : count(fo.skills, "skill")}</span>
              <button type="button" class="btn icon small" aria-label="Remove the folder {fo.path}" disabled={engine.busy !== ""} onclick={() => removeFolder(fo.path)}><Icon name="close" size={12} /></button>
            </div>
          {/each}
          <button type="button" class="btn small" disabled={!cfg || engine.busy !== ""} onclick={addFolder}><Icon name="plus" size={14} />Add a folder…</button>
        </div>
      </div>
    </div>
  </div>

  <div class="group">
    <div class="caption-row">
      <h3 class="caption">Plugins</h3>
      <span class="meta">{x ? count(x.plugins.length, "plugin") : ""}</span>
    </div>
    <div class="card">
      {#each x?.plugins ?? [] as p (p.name + p.scope)}
        <div class="item">
          <span class="item-icon" aria-hidden="true"><Icon name="puzzle" /></span>
          <div class="item-main">
            <span class="item-name">{p.name}<span class="src">{from(p.scope)}</span>{#if p.runs_programs}<span class="chip warn">runs programs</span>{/if}</span>
            <span class={["item-sub", { warnline: p.state === "problem" || p.state === "replaced" }]}>{pluginLine(p)}</span>
            {#if p.description}<span class="item-sub">{p.description}</span>{/if}
            {#if p.after_reload}<span class="row-note quiet"><Icon name="info" size={12} />Turned {p.after_reload}: applies when you reload.</span>{/if}
            {#each p.warnings as w (w)}<span class="row-note"><Icon name="warn" size={12} />{w}</span>{/each}
          </div>
          {#if confirm === "pl:" + p.name + p.scope}
            <div class="item-acts kd-unfold" role="group" aria-label="Remove {p.name}?">
              <span class="ask">Remove {p.name}?</span>
              <button
                type="button"
                class="btn danger-solid small"
                onclick={() => {
                  confirm = "";
                  void act("plugins", () => backend.plugin({ action: "remove", name: p.name, folder: ctx.folder, project: p.scope === "project", yes: true }), `Removed ${p.name}`);
                }}>Remove it</button>
              <button type="button" class="btn small" onclick={() => (confirm = "")}>Keep it</button>
            </div>
          {:else}
            <div class="item-acts">
              <button
                type="button"
                class="btn small"
                disabled={busy !== ""}
                onclick={() => act("plugins", () => setup.run((yes) => backend.plugin({ action: "update", name: p.name, folder: ctx.folder, project: p.scope === "project", yes })), `Updated ${p.name}`)}
                >Update</button>
              <button type="button" class="btn icon small" aria-label="Remove {p.name}" onclick={() => (confirm = "pl:" + p.name + p.scope)}><Icon name="trash" /></button>
              <Toggle
                label="{p.name}, {from(p.scope)}"
                checked={(p.after_reload ?? p.state) === "on"}
                disabled={p.state === "problem" || p.state === "replaced"}
                busy={busy === "plugins"}
                onchange={(v) => togglePlugin(p, v)} />
            </div>
          {/if}
        </div>
      {:else}
        <div class="empty-line">{x ? "No plugins yet." : ""}</div>
      {/each}
      <div class="foot">
        <button type="button" class="btn primary small" aria-expanded={plAdding} onclick={() => (plAdding = !plAdding)}><Icon name="plus" size={14} />Add a plugin</button>
        <span class="hint">A git address or a folder. Kyro shows everything it runs and adds before you install it.</span>
        {#if engine.said.plugins}<span class={["saved", engine.said.plugins.level]} role="status">{engine.said.plugins.text}</span>{/if}
      </div>
      {#if out.plugins}<SetupLines {...out.plugins} />{/if}
      {#if plAdding}
        <form class="add kd-unfold" aria-label="Add a plugin" onsubmit={addPlugin}>
          <div class="src-row">
            <label class="field-label grow">Git address or folder<input class="input mono" bind:value={plSource} placeholder="https://github.com/you/kyro-plugin.git" spellcheck="false" /></label>
            <button type="button" class="btn small" onclick={pickPluginFolder}><Icon name="folder" size={14} />Choose a folder…</button>
          </div>
          <Check bind:checked={plProject}><span>This project only</span><span class="row-desc">Kept in this project's .kyro/plugins</span></Check>
          <div class="dlg-buttons">
            <button type="button" class="btn" onclick={() => (plAdding = false)}>Cancel</button>
            <button type="submit" class="btn primary" disabled={!plSource.trim() || busy === "plugins"}>{#if busy === "plugins"}<Icon name="spinner" spin size={14} />{/if}Review and install</button>
          </div>
        </form>
      {/if}
    </div>
  </div>

  <div class="group">
    <div class="caption-row">
      <h3 class="caption">Hooks</h3>
      <span class="meta">{x ? `${count(hookCount, "hook")} on ${count(Object.keys(hookWords).length, "event")}` : ""}</span>
    </div>
    <div class="card">
      <p class="intro lead-in">A hook is a command Kyro runs on an event. <code>match</code> picks the tools it runs for, like <code>edit|write_file</code> or <code>github__*</code>.</p>
      {#if x}
        {#each Object.keys(hookWords) as ev (ev)}
          {const h = $derived(x.hooks.find((k) => k.event === ev))}
          <div class="hook">
            <div class="hev">
              <span class="hn">{hookWords[ev]}</span>
              <span class="hw">{hookLines[ev] ?? h?.what ?? ""}</span>
            </div>
            <div class="hl">
              {#each h?.hooks ?? [] as k, i (i)}
                {const mine = $derived(yours(ev, k))}
                <div class="hk">
                  {#if k.match}<span class="hm">match <code>{k.match}</code></span>{/if}
                  <code class="hc" title={k.command}>{k.command}</code>
                  <span class={["chip", k.plugin ? "src-plugin" : mine ? "src-yours" : "src-project"]}>{k.plugin ? "plugin: " + k.plugin : mine ? "yours" : "this project"}</span>
                  {#if mine}
                    <button
                      type="button"
                      class="btn icon small"
                      aria-label="Remove the hook {k.command}"
                      disabled={engine.busy !== ""}
                      onclick={() => engine.setConfig("hooks", "hook_remove", { event: ev, index: mine.index }, { reload: true, affects: ["ext"] })}
                      ><Icon name="trash" /></button>
                  {/if}
                </div>
              {:else}
                <span class="none">No hooks</span>
              {/each}
            </div>
          </div>
        {/each}
      {/if}
      <div class="foot">
        <button type="button" class="btn small" aria-expanded={hookAdding} disabled={!cfg} onclick={() => (hookAdding = !hookAdding)}><Icon name="plus" size={14} />Add a hook</button>
        <span class="hint">Project hooks run only in trusted folders.</span>
        {#if engine.said.hooks}<span class={["saved", engine.said.hooks.level]} role="status">{engine.said.hooks.text}</span>{/if}
      </div>
      {#if hookAdding}
        <form class="add kd-unfold" aria-label="Add a hook" onsubmit={addHook}>
          <div class="grid2">
            <div class="field-label">
              <span>Event</span>
              <Choice label="Event" options={Object.keys(hookWords).map((e) => ({ value: e, label: hookWords[e] }))} value={hEvent} onchange={(v) => (hEvent = v)} />
            </div>
            {#if toolEvents.includes(hEvent)}
              <label class="field-label">Match (tools it runs for; empty: every tool)<input class="input mono" bind:value={hMatch} placeholder="edit|write_file" spellcheck="false" /></label>
            {/if}
          </div>
          <label class="field-label">Command<input class="input mono" bind:value={hCmd} placeholder="npm run lint --silent" spellcheck="false" /></label>
          <p class="row-desc">{hookLines[hEvent]}. Saved in your settings, for every project.</p>
          <div class="dlg-buttons">
            <button type="button" class="btn" onclick={() => (hookAdding = false)}>Cancel</button>
            <button type="submit" class="btn primary" disabled={!hCmd.trim() || engine.busy !== ""}>Add the hook</button>
          </div>
        </form>
      {/if}
    </div>
  </div>

  <div class="group">
    <div class="caption-row">
      <h3 class="caption">Your agents</h3>
      <span class="meta">{x ? count(x.agents.length, "agent") : ""}</span>
    </div>
    <div class="card">
      {#each x?.agents ?? [] as a (a.path)}
        <div class="line item">
          <Icon name="agent" />
          <span class="ln-name" title={a.name}>{a.name}</span>
          <span class="ln-desc" title={a.description}>{a.description}</span>
          <span class="chip src-yours">{a.edits ? "edits" : "reads only"}{a.model ? " · " + a.model : ""}</span>
          <button type="button" class="btn icon small" aria-label="Open {a.name} in your editor" onclick={() => backend.openPath({ path: a.path, how: "editor" })}><Icon name="pen" /></button>
        </div>
      {:else}
        <div class="empty-line">{x ? "None yet." : ""}</div>
      {/each}
      <div class="foot">
        <button type="button" class="btn small" onclick={() => useNow("skill:create-agent")}><Icon name="plus" size={14} />New agent</button>
        {#if x?.dirs.agents}<button type="button" class="btn ghost small" onclick={() => backend.openPath({ path: x!.dirs.agents, how: "default" })}><Icon name="folder" size={14} />Open the folder</button>{/if}
        <span class="hint">Kyro hands work to an agent when the task fits, or when you name it.</span>
      </div>
    </div>
  </div>

  <div class="group">
    <div class="caption-row">
      <h3 class="caption">Your commands</h3>
      <span class="meta">{x ? count(x.commands.length, "command") : ""}</span>
    </div>
    <div class="card">
      {#each x?.commands ?? [] as c (c.name + c.source)}
        <div class="line item">
          <Icon name="command" />
          <span class="ln-name mono" title={"/" + c.name}>/{c.name}</span>
          <span class="ln-desc" title={c.description}>{c.description}</span>
          <span class={["chip", "src-" + srcKind(c.source)]}>{from(c.source)}</span>
        </div>
      {:else}
        <div class="empty-line">{x ? "None yet." : ""}</div>
      {/each}
      <div class="foot">
        <button type="button" class="btn small" onclick={() => useNow("skill:create-command")}><Icon name="plus" size={14} />New command</button>
        {#if x?.dirs.commands}<button type="button" class="btn ghost small" onclick={() => backend.openPath({ path: x!.dirs.commands, how: "default" })}><Icon name="folder" size={14} />Open the folder</button>{/if}
        <span class="hint">They show in the / menu under Your commands. One with a built-in name replaces it.</span>
      </div>
    </div>
  </div>

  <div class="group">
    <h3 class="caption">Code intelligence</h3>
    <div class="card">
      <ul class="lsp plain">
        {#each x?.code ?? [] as l (l.name)}
          <li>
            <span class="ln"><span class="mono">{l.name}</span><span class="lg">{l.lang}</span></span>
            <span class={["ls", { ok: l.installed }]}><span class={["dot", { ok: l.installed }]} aria-hidden="true"></span>{l.installed ? "ready" : "not installed"}</span>
          </li>
        {/each}
      </ul>
      <p class="intro">Read only. Automatic in trusted folders when installed; errors after an edit go back to the model.</p>
    </div>
  </div>
{/if}

<style>
  .st.ok {
    color: var(--k-text2);
  }
  .st.warn {
    color: var(--k-warn-text);
  }
  .st.bad {
    color: var(--k-bad);
  }
  .warnline {
    color: var(--k-warn-text);
  }
  .ask {
    font: 500 12.5px/1 var(--k-font);
    color: var(--k-text2);
    margin-right: 4px;
  }
  .more {
    flex-basis: 100%;
    margin-left: 48px;
    display: flex;
    flex-direction: column;
    gap: 6px;
  }
  .target {
    font-size: 12px;
    color: var(--k-text3);
    overflow-wrap: anywhere;
  }
  .why {
    font: 400 12.5px/18px var(--k-font);
    color: var(--k-text2);
  }
  .tools {
    display: flex;
    flex-wrap: wrap;
    gap: 4px;
  }
  .checks {
    display: flex;
    flex-direction: column;
    padding: 8px 16px;
    gap: 4px;
  }
  .chk {
    display: flex;
    align-items: center;
    gap: 8px;
    font: 400 12.5px/18px var(--k-font);
  }
  .cn {
    font-weight: 600;
    min-width: 100px;
  }
  .cd {
    color: var(--k-text2);
  }
  /* a skill, agent or command (SettingsExtensions board): its name in a
     column of its own, its line on one line, its source as a coloured chip */
  .intro.lead-in {
    padding: 12px 16px;
  }
  .line.item {
    display: flex;
    flex-wrap: nowrap;
    align-items: center;
    gap: 4px 12px;
    min-height: 44px;
    padding: 6px 12px 6px 16px;
    color: var(--k-light);
  }
  .line.item > :global(svg) {
    flex: none;
  }
  .ln-name {
    flex: 0 0 136px;
    min-width: 0;
    font: 600 13px/18px var(--k-font);
    color: var(--k-text);
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .ln-name.mono {
    font-family: var(--k-mono);
    font-variant-ligatures: none;
  }
  .ln-desc {
    flex: 1 1 200px;
    min-width: 0;
    font: 400 12.5px/18px var(--k-font);
    color: var(--k-text2);
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .line .use {
    color: var(--k-cyan-text);
  }
  .chip.src-built {
    background: var(--k-s3);
    color: var(--k-text2);
  }
  .chip.src-yours {
    background: var(--k-info-bg);
    color: var(--k-light);
  }
  .chip.src-project {
    background: var(--k-ok-bg);
    color: var(--k-ok-text);
  }
  .chip.src-plugin {
    background: var(--ultra-bg, #1a1438);
    color: var(--k-purple);
  }
  .chip.src-other {
    background: var(--k-code-bg);
    color: var(--k-cyan-text);
  }
  .sub-row {
    display: flex;
    flex-wrap: wrap;
    align-items: flex-start;
    gap: 10px 24px;
    padding: 14px 16px 16px;
  }
  .sub-row .row-text {
    flex: 1 1 260px;
  }
  .folders {
    flex: 0 1 340px;
    min-width: 0;
    display: flex;
    flex-direction: column;
    gap: 6px;
  }
  .folders > .btn {
    align-self: flex-start;
  }
  .folder {
    display: flex;
    align-items: center;
    gap: 8px;
    height: 32px;
    padding: 0 2px 0 10px;
    border-radius: 8px;
    background: var(--k-s1);
    border: 1px solid var(--k-line-soft);
  }
  .fp {
    flex: 1;
    min-width: 0;
    font-size: 12.5px;
    color: var(--k-text);
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .fn {
    font: 400 12px/16px var(--k-font);
    color: var(--k-text3);
    white-space: nowrap;
  }
  .add .dlg-buttons {
    display: flex;
    flex-wrap: wrap;
    justify-content: flex-end;
    gap: 8px;
  }
  .add {
    display: flex;
    flex-direction: column;
    gap: 12px;
    padding: 16px;
    background: var(--k-s1);
    border-radius: 0 0 12px 12px;
  }
  .add-head,
  .src-row {
    display: flex;
    flex-wrap: wrap;
    align-items: flex-end;
    justify-content: space-between;
    gap: 8px;
  }
  .grid2 {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(200px, 1fr));
    gap: 8px 12px;
  }
  .grid2 label {
    display: flex;
    flex-direction: column;
  }
  .add-h {
    align-self: flex-start;
  }
  .area {
    height: auto;
    padding: 6px 10px;
    resize: vertical;
  }
  /* an event and its hooks (SettingsExtensions board) */
  .hook {
    display: flex;
    flex-wrap: wrap;
    align-items: flex-start;
    gap: 6px 16px;
    padding: 10px 16px;
  }
  .hev {
    flex: 0 1 220px;
    min-width: 0;
    display: flex;
    flex-direction: column;
    gap: 2px;
  }
  .hn {
    font: 600 13px/18px var(--k-font);
    color: var(--k-text);
  }
  .hw {
    font: 400 12px/16px var(--k-font);
    color: var(--k-text3);
  }
  .hl {
    flex: 1 1 300px;
    display: flex;
    flex-direction: column;
    gap: 6px;
    min-width: 0;
  }
  .hk {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 4px 8px;
    min-height: 30px;
    padding: 4px 6px 4px 10px;
    border-radius: 8px;
    background: var(--k-s1);
    border: 1px solid var(--k-line-soft);
  }
  .hm {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    font-size: 12px;
    color: var(--k-text3);
  }
  .hc {
    flex: 1 1 auto;
    min-width: 0;
    padding: 0;
    background: none;
    color: var(--k-text);
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .none {
    font-size: 12.5px;
    color: var(--k-text3);
  }
  .lsp {
    list-style: none;
    margin: 0;
    padding: 8px 16px;
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(220px, 1fr));
    gap: 6px 16px;
  }
  .lsp li {
    display: flex;
    justify-content: space-between;
    gap: 8px;
    font: 400 12.5px/20px var(--k-font);
  }
  .ln {
    display: flex;
    gap: 8px;
    align-items: baseline;
    min-width: 0;
  }
  .lg {
    font-size: 12px;
    color: var(--k-text3);
  }
  .ls {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    color: var(--k-text3);
  }
  .ls.ok {
    color: var(--k-ok-text);
  }
</style>
