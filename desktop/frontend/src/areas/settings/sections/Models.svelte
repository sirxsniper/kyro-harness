<script lang="ts">
  // Models and servers (SettingsModels board): the servers with their
  // sign-ins and keys, Kyro Cloud (through a Kyro console signed in with a
  // Kyro account), the model for each job, the Kyro console's switches,
  // the connection. Everything here is the engine's: /settings' rows and
  // the pickers and fields they open.
  import { untrack } from "svelte";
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
  import Toggle from "../ui/Toggle.svelte";
  import { seen } from "../ui/seen";
  import { agentsValue, capital, modelFacts, rowValue } from "../ui/words";
  import { contextSize } from "../../../lib/ui/context";
  import { secretsKept } from "../../../lib/ui/kept";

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
  let searxng = $state("");
  /** The server whose removal waits for a yes (its key goes with it). */
  let confirm = $state("");

  $effect(() => {
    if (visible && engine.usable && engine.wants("servers")) engine.list("servers");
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

  // Where the keys and the Kyro account sign-ins really are (lib/ui/kept.ts).
  const kept = $derived(secretsKept(app));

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

  const idleMin = $derived(/(\d+)\s*min/.exec(engine.value("idle"))?.[1] ?? "3");

  // What the model's server reports of it (its option's figures), in the
  // board's words: "Context 128k · Native tool calls · 1 subagent at once".
  const facts = $derived(modelFacts(modelOption?.meta));
  const effortLevels = $derived.by(() => {
    const c = engine.session?.t.state.controls?.find((x) => x.name === "effort");
    const lv = (c?.options ?? []).filter((o) => o.value !== "default" && o.value !== "off");
    return lv.length > 1 ? `${lv[0].label.toLowerCase()} to ${lv.at(-1)!.label.toLowerCase()}` : "";
  });
  /** The Ultracode row's mark (SettingsModels board): bar heights and their colour roles. */
  const ultraBars: [number, string][] = [
    [3, "--orange"],
    [5.5, "--pink"],
    [8, "--purple"],
    [10, "--blue"],
    [8, "--cyan-text"],
    [5.5, "--purple"],
    [3, "--pink"],
  ];
  const subCount = $derived(/^(\d+)/.exec(facts.subagents)?.[1] ?? "");

  // Kyro Cloud, as the console last said (the desktop part's cloud): hidden
  // with no Kyro console; its chat model's words from the model list
  // ("Kyro Cloud · 1M context · sees pictures").
  const cloud = $derived(engine.session?.t.state.desktop?.cloud);
  const cloudChat = $derived.by(() => {
    const c = cloud;
    if (!c?.chat?.length) return "";
    const opts = engine.session?.t.state.controls?.find((x) => x.name === "model")?.options ?? [];
    return c.chat
      .map((id) => {
        const o = opts.find((x) => x.group?.startsWith("Kyro Cloud") && (x.value.endsWith("/" + id) || x.label === id));
        const more = (o?.description ?? "").replace(/^Kyro Cloud\s*·\s*/, "").split(" · ").filter(Boolean);
        return [id + ": chat", ...more].join(", ");
      })
      .join("; ");
  });
  // The console's sign-in changes after the flow that started it has ended
  // (a device sign-in is approved later; a sign-out): the Kyro Cloud card
  // follows the session's state, and the servers' rows, which say the same
  // sign-in ("Signed in as …", "no key"), are read again with it, not a
  // step behind.
  let cloudSeen: string | undefined;
  $effect(() => {
    const now = `${cloud?.state ?? ""}|${cloud?.console ?? ""}|${cloud?.line ?? ""}`;
    untrack(() => {
      if (cloudSeen !== undefined && now !== cloudSeen && engine.lists.servers) engine.stale.servers = true;
      cloudSeen = now;
    });
  });
  const cloudHas = $derived([cloudChat, cloud?.pictures ? "pictures" : "", cloud?.songs ? "songs" : ""].filter(Boolean).join(" · "));
  /** Show folder: the engine makes Kyro Cloud's folder when nothing was saved in it yet (desktop.cloud_folder), then
   * the file manager shows it; what went wrong says so in the card. */
  async function showCloudFolder() {
    try {
      let dir = cloud?.folder ?? "";
      const s = engine.session;
      if (s) {
        const ack = await s.send({ type: "desktop.cloud_folder" });
        if (ack.status === "refused") throw new Error(ack.message || "Kyro Cloud's folder is not there.");
        dir = (ack.result as { folder?: string } | undefined)?.folder || dir;
      }
      await backend.openPath({ path: dir, how: "reveal" });
    } catch (e) {
      engine.say("cloud", e instanceof Error ? e.message : String(e), "error");
    }
  }
  /** The console's server, for its sign-in (the server's own row when the list is read). */
  const cloudServer = $derived(
    cloud?.console ? (servers.find((x) => x.name === cloud.console) ?? { name: cloud.console, address: "", account: "", kyro: true, local: false }) : undefined,
  );
  const agents = $derived(agentsValue(engine.value("agents")));
  const agentChoices = ["auto", "0", "1", "2", "3", "4", "8"].map((v) => ({ value: v, label: v === "auto" ? "Automatic" : v }));
</script>

{#if !engine.usable}
  <NeedSession />
{:else}
  <div class="group" {@attach seen(() => (visible = true))}>
    <div class="caption-row">
      <h3 class="caption">Servers</h3>
      <!-- while the list is read again after a change, the caption counts the rows shown, never more than them -->
      <span class="meta">{engine.stale.servers && engine.lists.servers ? `${servers.length} ${servers.length === 1 ? "server" : "servers"}` : engine.value("servers")}</span>
    </div>
    <div class="card servers">
      {#if !engine.lists.servers}
        <div class="skeleton" aria-busy="true"></div>
      {:else}
        {#each servers as s (s.name)}
          <div class="item srv">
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
                <!-- who, then when: each part whole on a line ("sign-in ends 24 Feb 2027" never breaks at its hyphen) -->
                <span class="parts">
                  {#each (s.account || "no key").split(" · ") as part, i (i)}
                    <span class="part" title={part.length > 34 ? part : undefined}>{i ? capital(part) : part}</span>
                  {/each}
                </span>
              </span>
            </div>
            <div class="item-acts">
              <button
                type="button"
                class="btn small"
                disabled={engine.busy !== "" || confirm === s.name}
                onclick={() => serverAct(s, "Test the connection")}>Test</button>
              <Menu label="More for {s.name}" items={serverMenu(s)} />
            </div>
            {#if confirm === s.name}
              <!-- on a line of its own: the row's columns stay where they were -->
              <div class="confirm kd-unfold" role="group" aria-label="Remove {s.name}?">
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
          {kept}
          {#if checkedAt}Checked {new Date(checkedAt).toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" })} ·{/if}
          <button type="button" class="link" disabled={pinging} onclick={ping}>{pinging ? "Checking…" : checkedAt ? "Check again" : "Check the servers"}</button>
        </span>
        {#if engine.said.servers}<span class={["saved", engine.said.servers.level]} role="status">{engine.said.servers.text}</span>{/if}
      </div>
    </div>
  </div>

  {#if cloud && cloud.state !== "no_console"}
    <div class="group" data-kind="kyro-cloud">
      <div class="caption-row">
        <h3 class="caption">Kyro Cloud</h3>
        <span class="meta">{cloud.state === "on" ? `through ${cloudServer?.address || cloud.console || "your Kyro console"} with your Kyro account` : "with your Kyro account only"}</span>
      </div>
      <div class="card">
        <div class="item cloudrow">
          <span class="item-icon" aria-hidden="true"><Icon name="cloud" size={18} /></span>
          <div class="item-main">
            <span class="item-name">Kyro Cloud</span>
            {#if cloud.state === "on"}
              <span class="item-sub">{cloudHas || "Sparky"}</span>
            {:else if cloud.state === "signed_out"}
              <span class="item-sub">Sign in to your Kyro console to use Kyro Cloud.</span>
            {:else if cloud.state === "key_console"}
              <span class="item-sub">Kyro Cloud needs your Kyro account sign-in; this server uses a key.</span>
            {:else}
              <span class="item-sub warnline">{cloud.line || "Kyro Cloud is not on for this account."}</span>
            {/if}
          </div>
          {#if cloud.state === "signed_out" && cloudServer}
            <div class="item-acts">
              <button type="button" class="btn primary small" disabled={engine.busy !== ""} onclick={() => serverAct(cloudServer!, /^Sign in with/)}>Sign in</button>
            </div>
          {/if}
        </div>
        {#if cloud.state === "on"}
          {#if cloud.folder}
            <div class="item cloudrow">
              <span class="item-icon" aria-hidden="true"><Icon name="folder" size={18} /></span>
              <div class="item-main">
                <span class="item-name">Pictures and songs are saved in</span>
                <span class="item-sub mono">{cloud.folder}</span>
              </div>
              <div class="item-acts">
                <button type="button" class="btn small" onclick={showCloudFolder}>Show folder</button>
              </div>
            </div>
          {/if}
          <div class="foot"><span class="hint">Songs are for personal use only.{cloud.licence && !/^personal use only/i.test(cloud.licence) ? " " + cloud.licence : ""}</span></div>
        {/if}
        {#if engine.said.cloud}<div class="foot"><span class={["saved", engine.said.cloud.level]} role="status">{engine.said.cloud.text}</span></div>{/if}
      </div>
    </div>
  {/if}

  <div class="group">
    <h3 class="caption">Models</h3>
    <div class="card">
      <Row label="Main model" desc="The model for the conversation in new sessions." said={engine.said.model}>
        <Pick key="model" label="Main model" value={rowValue("model", engine.value("model"))} loaded={status?.model_loaded} />
      </Row>
      <Row
        label="Subagent model"
        desc="The model every helper starts on: explorer, reviewer, critic, builder, the bench judge and your own agents."
        said={engine.said.submodel}>
        <Pick key="submodel" label="Subagent model" value={rowValue("submodel", engine.value("submodel"))} />
      </Row>
      <Row label="Vision model" desc="Describes pictures when the main model cannot see. Automatic: a model on your servers that reads images." said={engine.said.vision}>
        <Pick key="vision" label="Vision model" value={rowValue("vision", engine.value("vision"))} />
      </Row>
      <Row
        label="Subagents at once"
        desc={agents.console
          ? "Most helpers working beside the main agent. The Kyro console sets how many its models run."
          : `Most helpers working beside the main agent.${agents.now ? ` Now: ${agents.now}.` : ""}`}
        said={engine.said.agents}>
        {#if agents.console}
          <span class="readonly">{agents.console}</span>
        {:else}
          <Segmented
            label="Subagents at once"
            options={agentChoices}
            value={agents.choice}
            busy={engine.busy === "agents"}
            disabled={engine.busy !== "" && engine.busy !== "agents"}
            onchange={(v) => engine.change("agents", [{ pick: v === "auto" ? "Automatic" : v }])} />
        {/if}
      </Row>
      <Row
        label="Reasoning effort"
        desc="Saved for new sessions; Options changes it for one session. Default sends no level, so the server's own applies."
        said={engine.said.effort}>
        <Pick key="effort" label="Reasoning effort" value={rowValue("effort", engine.value("effort"))} />
      </Row>
      <Row
        label="Context window"
        desc="How much of the model's window Kyro uses. A smaller cap compacts sooner; faster on local hardware."
        said={engine.said.ctxlimit}>
        <Pick key="ctxlimit" label="Context window" value={rowValue("ctxlimit", engine.value("ctxlimit"), facts.window || status?.context_max || 0)} />
      </Row>
      {#if status?.model_name}
        <Row label="What {status.model_name} offers" desc="Read from its server when it answers; nothing to set here.">
          {#snippet extra()}
            {const win = $derived(facts.window || status.context_max || 0)}
            <div class="facts">
              {#if win}<span class="fact">Context <b>{contextSize(win)}</b></span>{/if}
              {#if status.context_max && facts.window && status.context_max < facts.window}
                <span class="fact">Kyro uses <b>{contextSize(status.context_max)}</b></span>
              {/if}
              {#if facts.tools}<span class="fact yes"><Icon name="check" size={14} />Native tool calls</span>{/if}
              {#if subCount}
                <span class="fact"><b>{subCount}</b>{subCount === "1" ? "subagent" : "subagents"} at once</span>
              {:else if facts.subagents}
                <span class="fact">{capital(facts.subagents)}</span>
              {/if}
              {#if effortLevels}<span class="fact">Levels <b>{effortLevels}</b></span>{/if}
              {#if status.provider}<span class="fact">On <b>{status.provider}</b></span>{/if}
              {#if status.model_loaded}<span class="fact yes"><span class="dot ok" aria-hidden="true"></span>Loaded</span>{/if}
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
            {#snippet lead()}
              <!-- the board's Ultracode mark: still pixel bars in Ultracode's colours -->
              <span class="ultra-mark" aria-hidden="true">
                {#each ultraBars as [h, c], i (i)}<i style:height="{h}px" style:background="var({c})"></i>{/each}
              </span>
            {/snippet}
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
        desc="Optional. Web search goes through your Kyro console's free search first; Exa is only the fallback. Empty uses Exa's free access."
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
            placeholder={engine.value("exa") || "not needed: only the fallback"}
            bind:value={exa} />
          <button type="submit" class="btn small" disabled={engine.busy !== ""}>{exa.trim() ? "Save" : "Use the free access"}</button>
        </form>
      </Row>
      <Row
        label="SearXNG address (optional)"
        labelFor="kds-searxng"
        desc="A SearXNG with its JSON format on, searched when your Kyro console does not answer, before Exa. Not needed with a Kyro console; empty for none."
        note="Searches use it within a minute."
        said={engine.said.searxng}>
        <form
          class="keyform"
          onsubmit={(e) => {
            e.preventDefault();
            void engine.change("searxng", [{ text: searxng.trim() }]).then((r) => {
              // a refused address stays in the box to be mended
              if (r.ok && r.said.at(-1)?.level !== "error") searxng = "";
            });
          }}>
          <input
            id="kds-searxng"
            class="input mono"
            type="text"
            inputmode="url"
            autocomplete="off"
            spellcheck="false"
            placeholder={engine.value("searxng") || "http://192.168.1.20:8888"}
            bind:value={searxng} />
          <button type="submit" class="btn small" disabled={engine.busy !== ""}>{searxng.trim() ? "Save" : "Use none"}</button>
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
  /* A server's row: the server, its account (who, then when the sign-in
     ends, each part whole on its line), Test and the menu, on one line.
     Where the card is too narrow for that (the window at its smallest), the
     account goes on its own line under the server's name, Test and the
     menu staying beside the name: nothing is cut and nothing wraps alone. */
  .servers {
    container: servers / inline-size;
  }
  .srv .item-main {
    flex: 1 1 160px;
  }
  .srv .item-acts {
    flex: none;
  }
  .acct {
    flex: 0 1 264px;
    min-width: 0;
    font: 400 12.5px/18px var(--k-font);
    color: var(--k-text3);
  }
  @container servers (max-width: 640px) {
    .acct {
      order: 1;
      flex: 1 1 100%;
      padding-left: 48px;
    }
    .confirm {
      order: 2;
    }
  }
  .acct-line {
    display: flex;
    align-items: baseline;
    gap: 6px;
  }
  .acct-line > .dot {
    align-self: center;
  }
  .parts {
    min-width: 0;
    display: flex;
    flex-direction: column;
  }
  .part {
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .part + .part {
    color: var(--k-text3);
  }
  .confirm {
    flex-basis: 100%;
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: flex-end;
    gap: 4px;
  }
  .acct-line.ok {
    color: var(--k-text2);
  }
  .acct-line.warn {
    color: var(--k-warn-text);
  }
  .cloudrow .item-sub {
    white-space: normal;
    overflow-wrap: anywhere;
  }
  .warnline {
    color: var(--k-warn-text);
  }
  .readonly {
    font: 400 13px/18px var(--k-font);
    color: var(--k-text2);
  }
  .facts {
    display: flex;
    flex-wrap: wrap;
    gap: 6px;
    margin-top: 8px;
  }
  .fact {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    height: 26px;
    padding: 0 10px;
    border-radius: 7px;
    background: var(--k-s1);
    border: 1px solid var(--k-line-soft);
    font: 400 12.5px/1 var(--k-font);
    color: var(--k-text2);
  }
  .fact b {
    color: var(--k-text);
    font-weight: 600;
  }
  .fact.yes {
    color: var(--k-text);
  }
  .fact.yes :global(svg) {
    color: var(--k-ok);
  }
  .ultra-mark {
    display: inline-flex;
    align-items: flex-end;
    gap: 1.5px;
    height: 10px;
  }
  .ultra-mark i {
    width: 3px;
    border-radius: 1px;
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
