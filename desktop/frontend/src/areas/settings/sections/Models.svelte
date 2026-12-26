<script lang="ts">
  // Models and servers (SettingsModels board): the servers with their
  // sign-ins and keys, the model for each job, the Kyro console's switches,
  // the connection. Everything here is the engine's: /settings' rows and
  // the pickers and fields they open.
  import type { PromptOption } from "../../../lib/contract";
  import { settings } from "../ctx.svelte";
  import type { Step } from "../engine.svelte";
  import Icon from "../ui/Icon.svelte";
  import Menu, { type MenuItem } from "../ui/Menu.svelte";
  import NeedSession from "../ui/NeedSession.svelte";
  import Pick from "../ui/Pick.svelte";
  import Row from "../ui/Row.svelte";
  import Segmented from "../ui/Segmented.svelte";
  import Tile from "../ui/Tile.svelte";
  import { windowSize } from "../../../lib/ui/context";
  import Toggle from "../ui/Toggle.svelte";
  import { seen } from "../ui/seen";

  const ctx = settings();
  const { engine, app, backend } = ctx;
  let visible = $state(false);
  // The servers' answers, from "Check this setup" (it pings each one).
  let pings = $state<Record<string, { detail: string; level: string }> | undefined>();
  let pinging = $state(false);
  let checkedAt = $state(0);

  async function ping() {
    pinging = true;
    try {
      const r = await backend.doctor(ctx.folder);
      pings = Object.fromEntries(r.lines.filter((l) => l.group === "Servers").map((l) => [l.label, { detail: l.detail ?? "", level: l.level }]));
      checkedAt = Date.now();
    } catch (e) {
      engine.say("servers", e instanceof Error ? e.message : String(e), "error");
    } finally {
      pinging = false;
    }
  }

  /** "38 ms", "no answer": the last part of the check's line. */
  function answer(name: string): { text: string; level: string } | undefined {
    const p = pings?.[name];
    if (!p) return undefined;
    const last = p.detail.split(" · ").at(-1) ?? "";
    return { text: /\d+\s*ms$/.test(last) ? "answers · " + last : last || (p.level === "ok" ? "answers" : "no answer"), level: p.level };
  }
  let exa = $state("");
  /** The server whose removal waits for a yes (its key goes with it). */
  let confirm = $state("");

  $effect(() => {
    if (visible && engine.usable && !engine.lists.servers) engine.list("servers");
  });

  interface Server {
    name: string;
    address: string;
    account: string;
    kyro: boolean;
    local: boolean;
  }

  const servers = $derived(
    (engine.lists.servers?.options ?? [])
      .filter((o: PromptOption) => !/^Add a server$/i.test(o.label))
      .map((o: PromptOption): Server => {
        const d = o.description ?? "";
        const cut = d.indexOf(" · ");
        const url = cut >= 0 ? d.slice(0, cut) : d;
        const account = cut >= 0 ? d.slice(cut + 3) : "";
        const address = url.replace(/^https?:\/\//, "").replace(/\/v1\/?$/, "");
        const kyro = /signed in|sign-in|kyro\./i.test(account + " " + address) || /^kyro/i.test(o.label);
        return { name: o.label, address, account, kyro, local: /^(localhost|127\.|192\.168\.|10\.|\[::1\])/.test(address) };
      }),
  );

  const keyStore = $derived(app.platform === "windows" ? "Windows Credential Manager" : app.platform === "darwin" ? "the Keychain" : "the Secret Service");

  const status = $derived(engine.session?.status);
  const modelOption = $derived.by(() => {
    const c = engine.session?.t.state.controls?.find((x) => x.name === "model");
    return c?.options?.find((o) => o.value === c.value);
  });

  function serverAct(s: Server, action: string | RegExp, extra: Step[] = []) {
    void engine.change("servers", [{ pick: s.name }, { pick: action }, ...extra], { affects: ["servers"] });
  }

  function serverMenu(s: Server): MenuItem[] {
    const common: MenuItem[] = [
      { label: "Change the address", icon: "pen", sep: true, onselect: () => serverAct(s, "Change the address") },
      { label: "Remove this server…", icon: "trash", danger: true, sep: true, onselect: () => (confirm = s.name) },
    ];
    if (s.kyro)
      return [
        {
          head: "How this computer connects",
          label: "Sign in with your Kyro account",
          desc: "Recommended · confirm a code in your browser",
          icon: "sign-in",
          checked: /signed in/i.test(s.account),
          onselect: () => serverAct(s, /^Sign in with/),
        },
        { label: "Use an API key", desc: "A key from the console's Connect page", icon: "key", checked: /^key /i.test(s.account), onselect: () => serverAct(s, "Use an API key") },
        { label: "Sign out", side: "on the console too", icon: "sign-out", disabled: !/signed in/i.test(s.account), onselect: () => serverAct(s, "Sign out") },
        ...common,
      ];
    return [
      { label: "Test the connection", icon: "refresh", onselect: () => serverAct(s, "Test the connection") },
      { label: "Set or change the key", icon: "key", onselect: () => serverAct(s, "Set or change the key") },
      ...common,
    ];
  }

  const onOff = (key: string) => /^on\b/i.test(engine.value(key));

  /** "Kyro console/velo" as the design writes it: "velo · Kyro console". */
  function modelWords(v: string): string {
    const m = /^([^/]+)\/(\S+)(.*)$/.exec(v);
    return m ? `${m[2]} · ${m[1]}${m[3]}` : v;
  }
  // The selects in the design's words (SettingsModels board: "Same as main",
  // "Automatic", "Default", "All of it · 256k", "Automatic · 1 at a time"),
  // not the engine's lower-case row values; a model's own name is left as it is.
  function said(key: string, v: string): string {
    const t = v.trim();
    if (!t) return t;
    if (key === "ctxlimit" && /^all\b/i.test(t)) return status?.context_max ? `All of it · ${windowSize(status.context_max)}` : "All of it";
    const auto = /^automatic(?:\s*\([^)]*\)?[^:]*)?(?::\s*(.+))?$/i.exec(t);
    if (auto) return auto[1] ? `Automatic · ${auto[1]}` : "Automatic";
    if (/^same as main$/i.test(t)) return "Same as main";
    if (key === "model" || key === "submodel" || key === "vision") return modelWords(t);
    return t.charAt(0).toUpperCase() + t.slice(1);
  }
  const idleMin = $derived(/(\d+)\s*min/.exec(engine.value("idle"))?.[1] ?? "3");
</script>

{#if !engine.usable}
  <NeedSession />
{:else}
  <div class="group" {@attach seen(() => (visible = true))}>
    <div class="caption-row">
      <h3 class="caption">Servers</h3>
      <span class="meta">{engine.value("servers")}</span>
    </div>
    <div class="card">
      {#if !engine.lists.servers}
        <div class="skeleton" aria-busy="true"></div>
      {:else}
        {#each servers as s (s.name)}
          <div class="item">
            <span class="item-icon" aria-hidden="true">
              {#if s.kyro}<Tile size={20} />{:else}<Icon name={s.local ? "server" : "cloud"} size={18} />{/if}
            </span>
            <div class="item-main">
              <span class="item-name">{s.name}</span>
              <span class="item-sub mono">{s.address}</span>
            </div>
            <div class="acct">
              {#if answer(s.name)}
                {const a = $derived(answer(s.name)!)}
                <span class={["acct-line", "num", a.level === "ok" ? "ok" : "warn"]}>
                  <span class={["dot", a.level === "ok" ? "ok" : "bad"]} aria-hidden="true"></span>{a.text}
                </span>
              {/if}
              <span class={["acct-line", { ok: /signed in|key /i.test(s.account), warn: /ended|refused|not sent|no key:/i.test(s.account) }]}>
                {#if !answer(s.name)}<span class={["dot", /signed in|key /i.test(s.account) ? "ok" : /ended|refused/i.test(s.account) ? "warn" : ""]} aria-hidden="true"></span>{/if}
                {s.account || "no key"}
              </span>
            </div>
            {#if confirm === s.name}
              <div class="item-acts kd-unfold" role="group" aria-label="Remove {s.name}?">
                <span class="ask">Remove {s.name} and its key?</span>
                <button
                  type="button"
                  class="btn danger-solid small"
                  disabled={engine.busy !== ""}
                  onclick={() => {
                    confirm = "";
                    serverAct(s, "Remove this server");
                  }}>Remove it</button>
                <button type="button" class="btn small" onclick={() => (confirm = "")}>Keep it</button>
              </div>
            {:else}
              <div class="item-acts">
                <button
                  type="button"
                  class="btn small"
                  disabled={engine.busy !== ""}
                  onclick={() => serverAct(s, "Test the connection")}>Test</button>
                <Menu label="More for {s.name}" items={serverMenu(s)} />
              </div>
            {/if}
          </div>
        {:else}
          <div class="empty-line">{engine.lists.servers.error ?? "No server yet. Add one to start."}</div>
        {/each}
      {/if}
      <div class="foot">
        <button
          type="button"
          class="btn primary small"
          disabled={engine.busy !== ""}
          onclick={() => engine.change("servers", [{ pick: "Add a server" }], { affects: ["servers"] })}>
          <Icon name="plus" size={14} />Add a server
        </button>
        <span class="hint">
          Keys and sign-ins live in {keyStore}, never in a settings file.
          {#if checkedAt}Checked {new Date(checkedAt).toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" })} ·{/if}
          <button type="button" class="link" disabled={pinging} onclick={ping}>{pinging ? "Checking…" : checkedAt ? "Check again" : "Check the servers"}</button>
        </span>
        {#if engine.said.servers}<span class={["saved", engine.said.servers.level]} role="status">{engine.said.servers.text}</span>{/if}
      </div>
    </div>
  </div>

  <div class="group">
    <h3 class="caption">Models</h3>
    <div class="card">
      <Row label="Main model" desc="The model for the conversation in new sessions." said={engine.said.model}>
        <Pick key="model" label="Main model" value={modelWords(engine.value("model"))} loaded={status?.model_loaded} />
      </Row>
      <Row
        label="Subagent model"
        desc="The model every helper starts on: explorer, reviewer, critic, builder, the bench judge and your own agents."
        said={engine.said.submodel}>
        <Pick key="submodel" label="Subagent model" value={said("submodel", engine.value("submodel"))} />
      </Row>
      <Row label="Vision model" desc="Describes pictures when the main model cannot see. Automatic: a model on your servers that reads images." said={engine.said.vision}>
        <Pick key="vision" label="Vision model" value={said("vision", engine.value("vision"))} />
      </Row>
      <Row label="Subagents at once" desc="Most helpers working beside the main agent. A Kyro console sets its own." said={engine.said.agents}>
        <Pick key="agents" label="Subagents at once" value={said("agents", engine.value("agents"))} />
      </Row>
      <Row
        label="Reasoning effort"
        desc="Saved for new sessions; Options changes it for one session. Default sends no level, so the server's own applies."
        said={engine.said.effort}>
        <Pick key="effort" label="Reasoning effort" value={said("effort", engine.value("effort"))} />
      </Row>
      <Row
        label="Context window"
        desc="How much of the model's window Kyro uses. A smaller cap compacts sooner; faster on local hardware."
        said={engine.said.ctxlimit}>
        <Pick key="ctxlimit" label="Context window" value={said("ctxlimit", engine.value("ctxlimit"))} />
      </Row>
      {#if status?.model_name}
        <Row label="What {status.model_name} offers" desc="Read from its server when it answers; nothing to set here.">
          {#snippet extra()}
            <div class="facts">
              {#if status.context_max}<span class="fact">Context <b>{windowSize(status.context_max)}</b></span>{/if}
              {#if modelOption?.meta}<span class="fact">{modelOption.meta}</span>{/if}
              {#if status.provider}<span class="fact">on <b>{status.provider}</b></span>{/if}
              {#if status.model_loaded}<span class="fact"><span class="dot ok" aria-hidden="true"></span>loaded</span>{/if}
            </div>
            {#if status.model_description}<span class="row-desc">{status.model_description}</span>{/if}
          {/snippet}
        </Row>
      {/if}
    </div>
  </div>

  {#if engine.has("ultracode") || engine.has("filters")}
    <div class="group">
      <div class="caption-row">
        <h3 class="caption">Kyro console switches</h3>
        <span class="meta">shown while the server offers them</span>
      </div>
      <div class="card">
        {#if engine.has("ultracode")}
          <Row
            label="Ultracode"
            desc="On: extra passes on every reply, slower and smarter. Works only with thinking on. Kept for this server."
            said={engine.said.ultracode}>
            <span class="state-word">{onOff("ultracode") ? "On" : "Off"}</span>
            <Toggle
              label="Ultracode"
              checked={onOff("ultracode")}
              busy={engine.busy === "ultracode"}
              disabled={engine.busy !== "" && engine.busy !== "ultracode"}
              onchange={(v) => engine.change("ultracode", [{ pick: v ? "On" : "Off" }])} />
          </Row>
        {/if}
        {#if engine.has("filters")}
          <Row label="Filters" desc="On: the model's filter applies. Off: the replies are uncensored. Kept for this server." said={engine.said.filters}>
            {#snippet lead()}<Icon name="filter" size={14} />{/snippet}
            <span class="state-word">{onOff("filters") ? "On" : "Off"}</span>
            <Toggle
              label="Filters"
              checked={onOff("filters")}
              busy={engine.busy === "filters"}
              disabled={engine.busy !== "" && engine.busy !== "filters"}
              onchange={(v) => engine.change("filters", [{ pick: v ? "On" : "Off" }])} />
          </Row>
        {/if}
      </div>
    </div>
  {/if}

  <div class="group">
    <h3 class="caption">Connection</h3>
    <div class="card">
      <Row
        label="Wait for a silent server"
        desc="How long to wait when the server sends nothing (long thinking keeps the line busy) before trying again."
        said={engine.said.idle}>
        <Segmented
          label="Wait for a silent server"
          options={["2", "3", "5", "10", "20", "30"].map((n) => ({ value: n, label: n + " min" }))}
          value={idleMin}
          busy={engine.busy === "idle"}
          disabled={engine.busy !== "" && engine.busy !== "idle"}
          onchange={(v) => engine.change("idle", [{ pick: v + " min" }])} />
      </Row>
      <Row
        label="Web search key (Exa)"
        labelFor="kds-exa"
        desc="For web search and fetch. Empty uses Exa's free access."
        note="Applies from the next start."
        said={engine.said.exa}>
        <form
          class="keyform"
          onsubmit={(e) => {
            e.preventDefault();
            void engine.change("exa", [{ text: exa.trim() }]).then(() => (exa = ""));
          }}>
          <input
            id="kds-exa"
            class="input mono"
            type="password"
            autocomplete="off"
            placeholder={engine.value("exa") || "free, no key"}
            bind:value={exa} />
          <button type="submit" class="btn small" disabled={engine.busy !== ""}>{exa.trim() ? "Save" : "Use the free access"}</button>
        </form>
      </Row>
    </div>
  </div>
{/if}

<style>
  .ask {
    font: 500 12.5px/1 var(--k-font);
    color: var(--k-text2);
    margin-right: 4px;
  }
  .acct {
    flex: 1 1 160px;
    min-width: 0;
    font: 400 12.5px/18px var(--k-font);
    color: var(--k-text3);
  }
  .acct-line {
    display: flex;
    align-items: center;
    gap: 6px;
    overflow-wrap: anywhere;
  }
  .acct-line.ok {
    color: var(--k-text2);
  }
  .acct-line.warn {
    color: var(--k-warn-text);
  }
  .facts {
    display: flex;
    flex-wrap: wrap;
    gap: 6px;
    margin-top: 6px;
  }
  .fact {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    height: 24px;
    padding: 0 8px;
    border-radius: 6px;
    background: var(--k-s1);
    border: 1px solid var(--k-line-soft);
    font: 400 12px/1 var(--k-font);
    color: var(--k-text2);
  }
  .fact b {
    color: var(--k-text);
    font-weight: 600;
  }
  .keyform {
    display: flex;
    gap: 8px;
    align-items: center;
    flex-wrap: wrap;
  }
  .keyform .input {
    width: 220px;
  }
</style>
