<script lang="ts">
  // The Options popover (design spec 6b): every per-session option under
  // one button, in two columns. Left: permission mode, the models (each row
  // opens the model flyout on its role), subagents at once, where it runs.
  // Right: reasoning effort, show thinking, the Kyro console's switches
  // (when its model offers them), the work style (plan first, goal, review
  // plans). Each change is the engine's own setter (set_control, a
  // /settings row's picker, a command); the window's own (thinking) is a
  // pref.
  import { onMount } from "svelte";
  import type { Control, Mode, ThinkingShow } from "../../../lib/contract";
  import type { Session } from "../../../lib/session/store.svelte";
  import Icon from "../../../lib/ui/Icon.svelte";
  import Kbd from "../../../lib/ui/Kbd.svelte";
  import Segmented from "../../../lib/ui/Segmented.svelte";
  import Toggle from "../../../lib/ui/Toggle.svelte";
  import { runCommand, setSetting, settingValues } from "../actions.svelte";
  import { catalogueCommand } from "../commands";
  import type { Draft } from "../draft.svelte";
  import { host } from "../host.svelte";
  import UltraWave from "../../../lib/ui/UltraWave.svelte";
  import ModelFlyout from "./ModelFlyout.svelte";

  let {
    session,
    draft,
    role = $bindable(),
    onclose,
    onsetgoal,
  }: {
    session: Session;
    draft: Draft;
    /** The model flyout's role while it is open. */
    role?: "model" | "submodel" | "vision";
    onclose: () => void;
    onsetgoal: () => void;
  } = $props();

  const st = $derived(session.t.state);
  const status = $derived(st.status);
  const controls = $derived(st.controls ?? []);
  const control = (name: string): Control | undefined => controls.find((c) => c.name === name);
  const mode = $derived<Mode>((control("mode")?.value as Mode) ?? status?.mode ?? "ask");
  const effort = $derived(control("effort"));
  const effortValue = $derived(String(effort?.value ?? status?.reasoning ?? "default"));
  const agents = $derived(control("agents"));
  const ultra = $derived(control("ultracode"));
  const filters = $derived(control("filters"));
  const goal = $derived(st.desktop?.goal);
  const working = $derived(status?.state === "working");

  let rows = $state<Record<string, string>>({});
  let problem = $state("");
  let machine = $state(false);
  let address = $state("");
  let worktree = $state(false);

  let box = $state<HTMLElement>();

  onMount(() => {
    void settingValues(session).then((v) => (rows = v));
    // the keyboard starts on the mode chosen now
    if (!role) box?.querySelector<HTMLElement>('[role="radio"][aria-checked="true"]')?.focus();
  });

  async function set(name: string, value: unknown) {
    problem = "";
    const ack = await session.send({ type: "set_control", name, value });
    if (ack.status === "refused") problem = ack.message || "That did not change.";
  }

  const modeLines: Record<Mode, string> = {
    ask: "Reads freely; asks before every edit and any command that can change something.",
    auto: "Free hand in the project; asks before deleting, pushing, stopping or system changes.",
    bypass: "Tools and commands run unasked; its questions and plans still come to you. This session only.",
  };

  const effortWords: Record<string, string> = {
    default: "the server's own default, no level sent",
    none: "no thinking, the fastest answer",
    off: "no thinking, the fastest answer",
    minimal: "the least thinking",
    low: "thinks briefly",
    medium: "balanced",
    high: "thinks with care",
    xhigh: "thinks deeply, best quality",
    max: "thinks the longest",
  };
  const efforts = $derived(
    (effort?.options ?? []).map((o) => ({ value: o.value, label: o.value === "default" ? "Default" : o.value === "off" ? "none" : o.value, disabled: o.disabled, description: o.description })),
  );
  const effortLine = $derived.by(() => {
    const o = efforts.find((x) => x.value === effortValue);
    if (effortValue === "default") {
      // "Default · the server's own default (high), no level sent" (design spec 6b), in
      // the same lower case as "high · thinks with care"
      const own = /^The model's own: (\S+)/i.exec(o?.description ?? "")?.[1];
      if (own) return `Default · the server's own default (${own}), no level sent`;
      const d = o?.description || effortWords.default;
      return "Default · " + d.charAt(0).toLowerCase() + d.slice(1);
    }
    return `${o?.label ?? effortValue} · ${effortWords[effortValue] ?? o?.description ?? ""}`;
  });
  const ultraWaits = $derived(ultra?.value === true && (effortValue === "off" || effortValue === "none"));

  const agentOptions = $derived(
    (agents?.options ?? []).filter((o) => ["auto", "0", "1", "2", "3", "4", "8"].includes(o.value)).map((o) => ({ value: o.value, label: o.value === "auto" ? "Auto" : o.label })),
  );
  const agentsFixed = $derived(!agents || !agents.options?.length || agents.options.every((o) => o.disabled));

  const thinking = $derived<ThinkingShow>(host.prefs?.thinking ?? "collapsed");
  const thinkingLines: Record<ThinkingShow, string> = {
    collapsed: "One line; Ctrl T shows it, live and in full.",
    full: "All of it, dimmed, above the answer.",
    hidden: "Only the answer.",
  };

  // the models' rows
  const modelCtl = $derived(control("model"));
  const mainOpt = $derived(modelCtl?.options?.find((o) => o.value === modelCtl.value));
  const mainMeta = $derived(mainOpt?.meta?.split(" · ").slice(0, 2).join(" · "));
  const sub = $derived(control("submodel"));
  const subValue = $derived.by(() => {
    const v = sub?.value as string | undefined;
    if (!v || v === "same") return "Same as main";
    return sub?.options?.find((o) => o.value === v)?.label ?? v.split("/").pop();
  });
  const vision = $derived(control("vision"));
  const visionValue = $derived.by(() => {
    const v = vision?.value as string | undefined;
    if (!v || v === "auto" || v === "automatic") return "Automatic";
    return vision?.options?.find((o) => o.value === v)?.label ?? v.split("/").pop();
  });

  const planReview = $derived(/^on/i.test(rows.planreview ?? ""));
  const sandbox = $derived(rows.sandbox ? rows.sandbox.split(":")[0] : "off");

  async function run(name: string, args = "") {
    const cmd = catalogueCommand(name);
    if (!cmd) return;
    const ack = await runCommand(session, { ...cmd, how: "engine" }, args);
    if (ack?.status === "refused") problem = ack.message || "";
    else onclose();
  }

  async function togglePlanReview(on: boolean) {
    rows.planreview = on ? "on" : "off";
    const ack = await setSetting(session, "planreview", on ? /^on/i : /^off/i);
    if (ack.status === "refused") problem = ack.message || "";
    rows = await settingValues(session);
  }

  async function saveEffort() {
    const want = new RegExp("^" + (effortValue === "default" ? "default" : effortValue.replace(/[.*+?^${}()|[\]\\]/g, "\\$&")) + "\\b", "i");
    const ack = await setSetting(session, "effort", want);
    if (ack.status === "refused") problem = ack.message || "";
  }
</script>

<div class="wrap" bind:this={box}>
  <header>
    <h2>Options</h2>
    <span class="dim">this session</span>
    <button type="button" class="link" onclick={() => (host.open("settings", "models"), onclose())}>Defaults in Settings<Icon name="external" size={12} /></button>
  </header>

  <div class="cols kd-thin-scroll">
    <div class="col">
      <section>
        <div class="cap"><h3>Permission mode</h3><Kbd keys="Shift+Tab" /></div>
        <Segmented
          full
          label="Permission mode"
          value={mode}
          options={[
            { value: "ask", label: "Ask" },
            { value: "auto", label: "Auto" },
            { value: "bypass", label: "Bypass", bypass: true },
          ]}
          onchange={(v) => set("mode", v)} />
        <p class="line">{modeLines[mode]}</p>
      </section>

      <section class="tight">
        <h3>Models</h3>
        <button type="button" class={["drill", { on: role === "model" }]} aria-haspopup="dialog" aria-expanded={role === "model"} onclick={() => (role = role === "model" ? undefined : "model")}>
          <span>Main</span>
          <span class="val">
            {#if mainOpt?.loaded}<span class="dot" aria-hidden="true"></span><span class="sr-only">loaded</span>{/if}
            {status?.model_name ?? mainOpt?.label ?? "No model chosen"}
            {#if mainMeta}<span class="meta">· {mainMeta}</span>{/if}
          </span>
          <Icon name="chevron-right" size={14} />
        </button>
        <button type="button" class={["drill", { on: role === "submodel" }]} aria-haspopup="dialog" aria-expanded={role === "submodel"} onclick={() => (role = role === "submodel" ? undefined : "submodel")}>
          <span>Subagents</span><span class="val">{subValue}</span><Icon name="chevron-right" size={14} />
        </button>
        <button type="button" class={["drill", { on: role === "vision" }]} aria-haspopup="dialog" aria-expanded={role === "vision"} onclick={() => (role = role === "vision" ? undefined : "vision")}>
          <span>Vision</span><span class="val">{visionValue}</span><Icon name="chevron-right" size={14} />
        </button>
      </section>

      <section>
        <h3>Subagents at once</h3>
        {#if agentsFixed}
          <div class="fixed"><Icon name="lock" size={14} /><span>{agents?.value && agents.value !== "auto" ? `${agents.value} at once` : "Automatic"} · {agents?.help ?? "set by the Kyro console"}</span></div>
        {:else}
          <Segmented small label="Subagents at once" value={String(agents?.value ?? "auto")} options={agentOptions} onchange={(v) => set("agents", v)} />
        {/if}
      </section>

      <section class="tight">
        <h3>Where it runs</h3>
        <button type="button" class="drill" aria-expanded={machine} onclick={() => ((machine = !machine), (address = status?.host ?? ""))}>
          <Icon name="host" size={16} /><span>Machine</span>
          <span class={["val", { warn: status?.host }]}>{status?.host || "This computer"}</span><Icon name="chevron-right" size={14} />
        </button>
        {#if machine}
          <form
            class="inline kd-unfold"
            onsubmit={(e) => {
              e.preventDefault();
              if (address.trim()) void run("host", address.trim());
            }}>
            <label>Address<input bind:value={address} placeholder="user@host:/path" spellcheck="false" /></label>
            <div class="btns">
              {#if status?.host}<button type="button" class="ghost" onclick={() => run("host", "off")}>Back to this computer</button>{/if}
              <button type="submit" class="primary" disabled={working}>Connect</button>
            </div>
            <p class="small">The file tools and commands work there over ssh; diffs, permission checks and backups stay.</p>
          </form>
        {/if}
        <button type="button" class="drill" aria-haspopup="menu" aria-expanded={worktree} onclick={() => (worktree = !worktree)}>
          <Icon name="worktree" size={16} /><span>Worktree</span><span class="val">Main folder</span><Icon name="chevron-right" size={14} />
        </button>
        {#if worktree}
          <div class="inline menu kd-unfold" role="menu">
            <button type="button" role="menuitem" onclick={() => run("worktree", "new")}>Go on in a new worktree…</button>
            <button type="button" role="menuitem" onclick={() => run("worktree", "list")}>Worktrees…</button>
          </div>
        {/if}
        <div class="drill static"><Icon name="shield" size={16} /><span>Sandbox</span><span class="val dim">{sandbox} · set in Settings</span></div>
      </section>
    </div>

    <div class="col right">
      <section>
        <h3>Reasoning effort</h3>
        {#if efforts.length}
          <div class="track" role="radiogroup" aria-label="Reasoning effort" style="grid-template-columns: repeat({efforts.length}, minmax(0, 1fr))">
            {#each efforts as e (e.value)}
              <button
                type="button"
                role="radio"
                aria-checked={e.value === effortValue}
                class={{ on: e.value === effortValue }}
                disabled={e.disabled}
                title={effortWords[e.value] ?? e.description}
                onclick={() => set("effort", e.value)}>{e.label}</button>
            {/each}
          </div>
          <div class="under"><span class="line">{effortLine}</span><button type="button" class="ghost" onclick={saveEffort}>Save as default</button></div>
          {#if ultraWaits}
            <div class="warnline"><Icon name="warn" size={14} /><span>Ultracode works only with thinking on, so it waits.</span></div>
          {/if}
        {:else if effort}
          <p class="line">This model has no reasoning levels.</p>
        {:else}
          <!-- the session's first state has not come yet: its levels are not known, not missing -->
          <p class="line">Reading the model's levels…</p>
        {/if}
      </section>

      <section>
        <h3>Show thinking</h3>
        <Segmented
          full
          label="Show thinking"
          value={thinking}
          options={[
            { value: "collapsed", label: "Collapsed" },
            { value: "full", label: "Full" },
            { value: "hidden", label: "Hidden" },
          ]}
          onchange={(v) => host.setPrefs({ thinking: v })} />
        <p class="line">{thinkingLines[thinking]}</p>
      </section>

      {#if ultra || filters}
        <section class="tight">
          <h3>Kyro console</h3>
          {#if ultra}
            <div class="sw">
              <span class="thinwave"><UltraWave /></span>
              <div class="words"><span class="name">Ultracode</span><span class="desc">{ultra.help ?? "Extra passes, slower and smarter"}</span></div>
              <Toggle checked={ultra.value === true} label="Ultracode" onchange={(v) => set("ultracode", v)} />
            </div>
          {/if}
          {#if filters}
            <div class="sw">
              <Icon name="filter" size={16} />
              <div class="words">
                <span class="name">Filters</span>
                {#if filters.value === false}
                  <span class="desc warn"><Icon name="triangle-up" size={10} />Off: replies are uncensored</span>
                {:else}
                  <span class="desc">On: the model's filter applies</span>
                {/if}
              </div>
              <Toggle checked={filters.value !== false} label="Filters" onchange={(v) => set("filters", v)} />
            </div>
          {/if}
        </section>
      {/if}

      <!-- rows with a two-line description: the section's own 8 px between them -->
      <section class="styles">
        <h3>Work style</h3>
        <div class="sw">
          <div class="words"><span class="name">Plan first</span><span class="desc">Your next message plans before anything changes (/plan)</span></div>
          <Toggle checked={draft.planFirst} label="Plan first" onchange={(v) => (draft.planFirst = v)} />
        </div>
        <div class="sw">
          <div class="words">
            <span class="name">Goal</span>
            {#if goal && !["met", "stopped", "not_met"].includes(goal.status)}
              <span class="desc">goal {goal.criteria.filter((c) => c.met || c.last === "pass").length}/{goal.criteria.length} · {goal.status}</span>
            {:else}
              <span class="desc">Work until it is met, criteria agreed first</span>
            {/if}
          </div>
          {#if goal && !["met", "stopped", "not_met"].includes(goal.status)}
            {#if goal.status === "paused"}
              <button type="button" class="secondary" onclick={() => run("goal", "resume")}><Icon name="play" size={14} />Resume</button>
            {:else}
              <button type="button" class="secondary" onclick={() => run("goal", "pause")}><Icon name="pause" size={14} />Pause</button>
            {/if}
            <button type="button" class="ghost" onclick={() => run("goal", "clear")}>Clear</button>
          {:else}
            <button type="button" class="secondary" onclick={onsetgoal}><Icon name="target" size={14} />Set a goal…</button>
          {/if}
        </div>
        <div class="sw">
          <div class="words"><span class="name">Review plans first</span><span class="desc">A fresh reviewer reads each plan before you approve it</span></div>
          <Toggle checked={planReview} label="Review plans first" onchange={togglePlanReview} />
        </div>
      </section>
    </div>
  </div>

  {#if problem}
    <p class="problem" role="alert"><Icon name="warn" size={14} />{problem}</p>
  {/if}
  <footer><Kbd keys="Ctrl+." /><span>opens Options · changes here last for this session; Settings keeps defaults</span></footer>

  {#if role}
    <ModelFlyout {session} bind:role onclose={() => (role = undefined)} />
  {/if}
</div>

<style>
  .wrap {
    position: relative;
    display: flex;
    flex-direction: column;
    max-height: inherit;
  }
  header {
    height: 44px;
    flex: none;
    display: flex;
    align-items: center;
    gap: 8px;
    padding: 0 8px 0 16px;
    border-bottom: 1px solid var(--line-soft);
  }
  h2 {
    font: 600 14px/20px var(--font);
    color: var(--text);
  }
  .dim {
    font: 400 12px/16px var(--font);
    color: var(--text-3);
  }
  .link {
    margin-left: auto;
    height: 28px;
    padding: 0 10px;
    border-radius: var(--r-btn);
    border: 0;
    background: transparent;
    color: var(--text-2);
    font: 500 12.5px/1 var(--font);
    display: inline-flex;
    align-items: center;
    gap: 6px;
  }
  .link:hover {
    background: var(--surface-3);
    color: var(--text);
  }
  .cols {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(min(320px, 100%), 1fr));
    overflow-y: auto;
    min-height: 0;
  }
  .col {
    padding: 14px 16px;
    display: flex;
    flex-direction: column;
    gap: 18px;
    min-width: 0;
  }
  .col.right {
    border-left: 1px solid var(--line-soft);
  }
  section {
    display: flex;
    flex-direction: column;
    gap: 8px;
  }
  section.tight {
    gap: 2px;
  }
  h3,
  .cap h3 {
    font: 600 11px/16px var(--font);
    letter-spacing: 0.06em;
    text-transform: uppercase;
    color: var(--text-3);
  }
  section.tight > h3 {
    margin-bottom: 4px;
  }
  section.styles {
    gap: 8px;
  }
  section.styles .sw {
    min-height: 40px;
  }
  .cap {
    display: flex;
    align-items: center;
    gap: 8px;
    height: 16px;
  }
  .cap :global(kbd) {
    margin-left: auto;
  }
  .line {
    font: 400 12.5px/18px var(--font);
    color: var(--text-2);
  }
  .drill {
    display: flex;
    align-items: center;
    gap: 10px;
    height: 40px;
    padding: 0 8px 0 10px;
    margin: 0 -10px;
    border: 0;
    border-radius: var(--r-btn);
    background: transparent;
    text-align: left;
    width: calc(100% + 20px);
    font: 500 13px/1 var(--font);
    color: var(--text);
  }
  section:last-child .drill {
    height: 36px;
  }
  .drill:hover,
  .drill.on {
    background: var(--surface-3);
  }
  .drill.static:hover {
    background: transparent;
  }
  .drill > :global(svg) {
    color: var(--text-2);
    flex: none;
  }
  .drill > :global(svg:last-child) {
    color: var(--text-3);
  }
  .val {
    margin-left: auto;
    display: inline-flex;
    align-items: center;
    gap: 6px;
    color: var(--text-2);
    font-weight: 400;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
    min-width: 0;
  }
  .val.warn {
    color: var(--warn-text);
  }
  .val.dim {
    color: var(--text-3);
    padding-right: 8px;
  }
  .meta {
    font-size: 12px;
    color: var(--text-3);
  }
  .dot {
    width: 7px;
    height: 7px;
    border-radius: 50%;
    background: var(--ok);
    flex: none;
  }
  .fixed {
    display: flex;
    align-items: center;
    gap: 8px;
    font: 400 13px/18px var(--font);
    color: var(--text-2);
  }
  .inline {
    margin: 2px 0 6px;
    padding: 10px 12px;
    border-radius: var(--r-btn);
    background: var(--surface-1);
    border: 1px solid var(--line-soft);
    display: flex;
    flex-direction: column;
    gap: 8px;
  }
  .inline label {
    display: flex;
    flex-direction: column;
    gap: 6px;
    font: 500 12.5px var(--font);
    color: var(--text-2);
  }
  .inline input {
    height: 32px;
    padding: 0 10px;
    border-radius: var(--r-btn);
    border: 1px solid var(--line-strong);
    background: var(--bg);
    color: var(--text);
    font: 400 13px var(--mono);
  }
  .btns {
    display: flex;
    justify-content: flex-end;
    gap: 8px;
  }
  .small {
    font: 400 12px/16px var(--font);
    color: var(--text-3);
  }
  .inline.menu {
    padding: 4px;
    gap: 1px;
  }
  .inline.menu button {
    height: 32px;
    padding: 0 10px;
    border: 0;
    border-radius: 7px;
    background: transparent;
    color: var(--text);
    font: 400 13px/1 var(--font);
    text-align: left;
  }
  .inline.menu button:hover {
    background: var(--surface-3);
  }
  .track {
    display: grid;
    gap: 2px;
    border-radius: 6px;
    box-shadow: inset 0 -2px 0 var(--track);
  }
  .track button {
    height: 28px;
    min-width: 0;
    padding: 0;
    border: 0;
    border-radius: 6px 6px 0 0;
    background: transparent;
    color: var(--text-2);
    font: 500 11.5px/1 var(--font);
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .track button:hover {
    color: var(--text);
  }
  .track button.on {
    background: var(--surface-3);
    color: var(--text);
    box-shadow: inset 0 -2px 0 var(--cyan);
  }
  .track button:disabled {
    opacity: 0.45;
  }
  .under {
    display: flex;
    align-items: center;
    gap: 8px;
  }
  .under .line {
    flex: 1;
    min-width: 0;
  }
  .warnline,
  .problem {
    display: flex;
    gap: 6px;
    align-items: flex-start;
    font: 400 12.5px/18px var(--font);
    color: var(--warn-text);
  }
  .warnline :global(svg),
  .problem :global(svg) {
    flex: none;
    margin-top: 2px;
  }
  .problem {
    padding: 8px 16px 0;
  }
  .sw {
    display: flex;
    align-items: center;
    gap: 10px;
    min-height: 44px;
  }
  .thinwave {
    width: 16px;
    display: inline-flex;
    justify-content: center;
    overflow: hidden;
  }
  .thinwave :global(.wave) {
    transform: scaleX(0.5);
  }
  .sw > :global(svg) {
    color: var(--text-2);
  }
  .words {
    flex: 1;
    min-width: 0;
    display: flex;
    flex-direction: column;
    gap: 1px;
  }
  .name {
    font: 500 13px/18px var(--font);
    color: var(--text);
  }
  .desc {
    font: 400 12px/16px var(--font);
    color: var(--text-3);
    display: inline-flex;
    align-items: center;
    gap: 4px;
  }
  .desc.warn {
    color: var(--warn-text);
  }
  .primary,
  .secondary,
  .ghost {
    height: 28px;
    padding: 0 10px;
    border-radius: var(--r-btn);
    font: 500 12.5px/1 var(--font);
    display: inline-flex;
    align-items: center;
    gap: 6px;
    white-space: nowrap;
    flex: none;
  }
  .primary {
    border: 0;
    background: var(--cyan);
    color: var(--on-cyan);
    font-weight: 600;
  }
  .primary:disabled {
    opacity: 0.45;
  }
  .secondary {
    border: 1px solid var(--line);
    background: var(--surface-3);
    color: var(--text);
  }
  .secondary :global(svg) {
    color: var(--light);
  }
  .secondary:hover {
    background: var(--surface-3-hover);
  }
  .ghost {
    border: 0;
    background: transparent;
    color: var(--text-2);
  }
  .ghost:hover {
    background: var(--surface-3);
    color: var(--text);
  }
  footer {
    min-height: 40px;
    flex: none;
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 6px;
    padding: 8px 16px;
    border-top: 1px solid var(--line-soft);
    font: 400 12px/16px var(--font);
    color: var(--text-3);
  }
  @media (max-width: 760px) {
    .col.right {
      border-left: 0;
      border-top: 1px solid var(--line-soft);
    }
  }
</style>
