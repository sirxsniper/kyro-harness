<script lang="ts">
  // The status bar (design spec 5g): every segment is a button. Left: the
  // mode pill (cycles like Shift Tab), the model, the context meter, the
  // chips that apply, cache, the weekly allowance, Bypass's unasked count.
  // Right: what Kyro does now, your status line, the branch and the
  // machine's meters (with their popover). Nothing here animates except
  // the Ultracode wave and the Bypass pulse while Kyro works.
  import { Chip, Icon, Meter, Popover, UltraWave, contextColor, contextFigures, look, resetsAt, tokens, tooltip, windowSize } from "../../lib/ui";
  import type { Session } from "../../lib/session/store.svelte";
  import { thinksNow } from "../../lib/session/live";
  import { getApp } from "./app.svelte";
  import { openPopover, toggleRight } from "./actions";
  import { working as isWorking } from "./session";

  let { session }: { session: Session | undefined } = $props();
  const app = getApp();

  const st = $derived(session?.status);
  const desk = $derived(session?.t.state.desktop);
  const controls = $derived(session?.t.state.controls ?? []);
  const ctl = (name: string) => controls.find((c) => c.name === name);
  const mode = $derived(String(ctl("mode")?.value ?? st?.mode ?? "ask") as "ask" | "auto" | "bypass");
  const ultra = $derived(ctl("ultracode")?.value === true);
  const filtersOff = $derived(ctl("filters") !== undefined && ctl("filters")?.value === false);
  const effort = $derived(String(ctl("effort")?.value ?? st?.reasoning ?? ""));
  const thinkingOff = $derived(effort === "off" || effort === "none");
  const working = $derived(isWorking(session));
  const fig = $derived(contextFigures(st?.context_used ?? 0, st?.context_max ?? 0, st?.compact_at ?? 0));

  const items = $derived(session?.t.items ?? []);
  const jobs = $derived(items.filter((i) => i.kind === "job" && (i.fields as { state?: string }).state === "running").length);
  const agents = $derived(items.filter((i) => i.kind === "agent" && (i.fields as { state?: string }).state === "running").length);
  const benchRuns = $derived(!!desk?.bench && !desk.bench.ended_at);
  const unasked = $derived(mode === "bypass" ? items.filter((i) => i.kind === "tool_call" && (i.fields as { unasked?: boolean }).unasked).length : 0);
  const lastEnd = $derived.by(() => {
    for (let i = items.length - 1; i >= 0; i--) if (items[i].kind === "turn_end") return items[i].fields as { checks?: string };
    return undefined;
  });
  const goal = $derived(desk?.goal);
  const goalMet = $derived(goal ? goal.criteria.filter((c) => c.met || c.last === "pass").length : 0);
  // The locked checklist, as the terminal's narrow line counts it (Kyro's own count): the Work tab shows it whole.
  const cl = $derived(desk?.checklist);
  const clWhole = $derived(cl ? Math.max(0, cl.counts.must - cl.counts.for_you) : 0);
  const remote = $derived(desk?.remote && desk.remote.state !== "ended" ? desk.remote : undefined);
  const week = $derived(st?.week_used_percent);

  // The pulse on the BYPASS pill: once per call that ran unasked.
  let pulse = $state(0);
  let lastUnasked = 0;
  $effect(() => {
    if (unasked > lastUnasked && lastUnasked > 0) pulse += 1;
    lastUnasked = unasked;
  });

  // a boolean of its own: the words change only when it does, not at every streamed frame
  const thinkingNow = $derived(st?.state === "working" && !!session && thinksNow(session.t.items));
  const stateText = $derived.by(() => {
    if (!session) return { text: "", tps: "", cls: "" };
    if (session.info.state === "ended") return { text: "ended", tps: "", cls: "" };
    const a = st?.activity ?? "";
    // a card that just opened says so at once (the status part can come
    // up to 2 s after it)
    switch (session.prompt && st?.state === "working" ? "waiting" : st?.state) {
      case "waiting":
        return { text: "waiting for your answer", tps: "", cls: "warn" };
      case "connecting":
        return { text: "connecting…", tps: "", cls: "" };
      case "no_model":
        return { text: "no model chosen", tps: "", cls: "warn" };
      case "working": {
        const m = /^(thinking|writing)\s+([\d.]+\s*tok\/s)/.exec(a);
        // a thought streaming says thinking (also inside the reply's <think> block)
        if (thinkingNow) return { text: "thinking", tps: m?.[2] ?? "", cls: "" };
        if (m) return { text: m[1], tps: m[2], cls: "" };
        return { text: a && !/tok\/s/.test(a) ? a : "working", tps: "", cls: "" };
      }
      default:
        return { text: a ? `ready · ${a}` : "ready", tps: "", cls: "" };
    }
  });

  const m = $derived(st?.machine);
  // every GPU, one row each (an engine that sends only the first: that one)
  const gpus = $derived(m?.gpus?.length ? m.gpus : m?.gpu ? [{ name: m.gpu, load: m.gpu_load, mem_used: m.gpu_mem_used, mem_total: m.gpu_mem_total }] : []);
  const sys = $derived(m ? [m.host, m.system].filter(Boolean).join(" · ") : "");
  const level = (v: number | undefined) => (v === undefined ? "" : v >= 85 ? "bad" : v >= 60 ? "warn" : "ok");
  const gb = (b: number | undefined) => (b === undefined ? "…" : Math.round(b / 1024 ** 3).toString());
  let machineBtn = $state<HTMLButtonElement>();
  let machineOpen = $state(false);
</script>

<footer class="status" aria-label="Status">
  {#if session}
    <div class="left">
      <button
        type="button"
        class="seg pillseg"
        aria-label="Mode: {mode}. Change it (Shift Tab)"
        {@attach tooltip(`${mode === "ask" ? "Ask" : mode === "auto" ? "Auto" : "Bypass"}: click or Shift Tab for the next mode`)}
        onclick={() => app.cycleMode(session)}>
        <span class={["mode", mode]}>
          {mode.toUpperCase()}
          {#key pulse}{#if pulse}<span class="pulse kd-pulse" aria-hidden="true"></span>{/if}{/key}
        </span>
      </button>
      <button type="button" class="seg strong" onclick={() => openPopover("model")} {@attach tooltip(st?.model_description || "Choose the model (Options)")}>
        {#if st?.model_loaded}<span class="ldot" aria-label="loaded"></span>{/if}
        {st?.model_name || st?.model || "No model"}
      </button>
      {#if st?.context_max}
        <button type="button" class="seg" aria-label="Context: {tokens(st.context_used)} of {windowSize(st.context_max)} used, {fig.leftText}" onclick={() => openPopover("context")}>
          <Meter used={st.context_used} max={st.context_max} compactAt={st.compact_at} />
          <span class="tnum">{tokens(st.context_used)} / {windowSize(st.context_max)} ·</span>
          <span class="tnum" style="color: {contextColor(fig.p, look.resolved)}">{fig.past ? "compacts next" : tokens(fig.left) + " left"}</span>
        </button>
      {/if}
      {#if ultra}
        <Chip kind="ultra" onclick={() => app.setControl("ultracode", false, session)} title="Ultracode: extra passes, slower and smarter. Click to turn it off.">
          <UltraWave moving={working && !thinkingOff} dim={thinkingOff} />ULTRACODE{thinkingOff ? " · thinking off" : ""}
        </Chip>
      {/if}
      {#if filtersOff}
        <Chip kind="uncensored" icon="triangle-up" onclick={() => app.setControl("filters", true, session)} title="Filters are off: replies are uncensored. Click to turn them back on.">UNCENSORED</Chip>
      {/if}
      {#if goal}
        <Chip
          kind={goal.status === "met" ? "met" : goal.status === "paused" || goal.status === "blocked" ? "warn" : "info"}
          icon="target"
          onclick={() => toggleRight("work")}>
          {goal.status === "met" ? "goal met" : goal.status === "paused" ? "goal paused" : goal.status === "blocked" ? "goal blocked" : goal.criteria.length ? `goal ${goalMet}/${goal.criteria.length}` : "goal"}
        </Chip>
      {/if}
      {#if cl}
        <Chip kind={cl.counts.blocked ? "warn" : cl.done ? "met" : "info"} icon="checks" onclick={() => toggleRight("work")} title={"Locked checklist: " + cl.line}>
          {cl.counts.blocked ? `checklist ${cl.counts.proven}/${clWhole} · ${cl.counts.blocked} blocked` : cl.done ? "checklist done" : `checklist ${cl.counts.proven}/${clWhole}`}
        </Chip>
      {/if}
      {#if jobs}<Chip kind="warn" icon="job" onclick={() => app.openView("work")}>{jobs} job{jobs === 1 ? "" : "s"}</Chip>{/if}
      {#if agents}<Chip kind="info" icon="agent" onclick={() => app.openView("work")}>{agents} agent{agents === 1 ? "" : "s"}</Chip>{/if}
      {#if benchRuns}<Chip kind="info" icon="bench" onclick={() => app.openView("work", { item: "bench" })}>bench</Chip>{/if}
      {#if lastEnd?.checks === "failing"}<Chip kind="warn" onclick={() => window.dispatchEvent(new CustomEvent("kd:show-proof"))}>checks failing</Chip>
      {:else if lastEnd?.checks === "unchecked"}<Chip kind="muted" onclick={() => window.dispatchEvent(new CustomEvent("kd:show-proof"))}>not checked yet</Chip>{/if}
      {#if remote}
        <Chip kind={remote.state === "connected" ? "info" : "warn"} icon="remote" onclick={() => app.run("remote-control", "status", session)}>
          {remote.state === "connected" ? `remote · ${remote.viewers ?? 0} watching` : remote.state === "retrying" ? "remote · not connected" : "remote · connecting…"}
        </Chip>
      {/if}
      {#if app.update?.available}
        <Chip kind="info" icon="update" onclick={() => app.openView("settings", { arg: "updates" })}>
          {app.update.state === "ready" ? `Restart to use ${app.update.latest}` : `${app.update.latest} available`}
        </Chip>
      {/if}
      {#if st?.cache_percent !== undefined}
        <button type="button" class="seg d3" onclick={() => openPopover("context")}>cache {Math.round(st.cache_percent)}%</button>
      {/if}
      {#if week !== undefined}
        <button type="button" class={["seg", "d4", { bad: week >= 90 }]} onclick={() => openPopover("context")}>
          <Icon name="bench" size={14} />
          {week >= 100 ? `Kyro limit reached${st?.week_resets_at ? " · resets " + resetsAt(st.week_resets_at) : ""}` : `Kyro ${Math.round(week)}%${st?.week_resets_at ? " · resets " + resetsAt(st.week_resets_at) : ""}`}
        </button>
      {/if}
      {#if unasked}<span class="seg plain">{unasked} unasked</span>{/if}
    </div>
    <div class="rightg">
      <span class={["seg", "plain", "state", stateText.cls]}>{stateText.text}{#if stateText.tps}&nbsp;<b class="tnum">{stateText.tps}</b>{/if}</span>
      {#if st?.hint}<span class="seg plain hint d1">{st.hint}</span>{/if}
      {#if desk?.git?.branch || st?.branch}
        <button type="button" class="seg d2" onclick={() => toggleRight("changes")}><Icon name="branch" size={14} />{desk?.git?.branch || st?.branch}</button>
      {/if}
      {#if m}
        <button type="button" class="seg d0" bind:this={machineBtn} aria-haspopup="dialog" aria-expanded={machineOpen} aria-label="This computer's load" onclick={() => (machineOpen = !machineOpen)}>
          <Icon name="cpu" size={14} /><span class="tnum">{m.cpu_load === undefined ? "…" : Math.round(m.cpu_load) + "%"}</span>
          <span class={["mini", level(m.cpu_load)]}><span style="transform: scaleX({(m.cpu_load ?? 0) / 100})"></span></span>
          <Icon name="memory" size={14} /><span class="tnum">{gb(m.ram_used)}/{gb(m.ram_total)} GB</span>
          <span class={["mini", level(m.ram_total ? ((m.ram_used ?? 0) / m.ram_total) * 100 : undefined)]}><span style="transform: scaleX({m.ram_total ? (m.ram_used ?? 0) / m.ram_total : 0})"></span></span>
          {#if m.gpu}
            <Icon name="gpu" size={14} /><span class="tnum">{m.gpu_load === undefined ? "…" : Math.round(m.gpu_load) + "%"}</span>
            <span class={["mini", level(m.gpu_load)]}><span style="transform: scaleX({(m.gpu_load ?? 0) / 100})"></span></span>
          {:else}
            <Icon name="host" size={14} /><span>SYS {sys}</span>
          {/if}
        </button>
      {/if}
    </div>
  {:else}
    <div class="left"><span class="seg plain">Kyro Desktop{app.info?.version ? " " + app.info.version : ""}</span></div>
  {/if}
</footer>

{#if m}
  <Popover bind:open={machineOpen} anchor={machineBtn} placement="top-end" label="This computer" width="300px">
    <div class="machine">
      <div class="mh">{m.cpu}{m.threads ? ` · ${m.threads} threads` : ""}</div>
      <div class="mrow"><span>CPU</span><span class="bar"><span class={level(m.cpu_load)} style="transform: scaleX({(m.cpu_load ?? 0) / 100})"></span></span><b class="tnum">{m.cpu_load === undefined ? "…" : Math.round(m.cpu_load) + "%"}</b></div>
      <div class="mrow"><span>RAM</span><span class="bar"><span class={level(m.ram_total ? ((m.ram_used ?? 0) / m.ram_total) * 100 : 0)} style="transform: scaleX({m.ram_total ? (m.ram_used ?? 0) / m.ram_total : 0})"></span></span><b class="tnum">{gb(m.ram_used)} / {gb(m.ram_total)} GB</b></div>
      {#each gpus as g, i (i)}
        <div class="mrow"><span>GPU</span><span class="bar"><span class={level(g.load)} style="transform: scaleX({(g.load ?? 0) / 100})"></span></span><b class="tnum">{g.load === undefined ? "…" : Math.round(g.load) + "%"}</b></div>
        <div class="mnote">{g.name}{g.mem_total ? ` · ${gb(g.mem_used)} / ${gb(g.mem_total)} GB` : ""}</div>
      {/each}
      <div class="mnote">{sys}</div>
    </div>
  </Popover>
{/if}

<style>
  .status {
    height: 28px;
    flex: none;
    display: flex;
    flex-wrap: nowrap;
    align-items: center;
    gap: 2px 10px;
    padding: 3px 8px;
    background: var(--chrome);
    border-top: 1px solid var(--line-soft);
    font: 500 12px/1 var(--font);
    color: var(--text-2);
    user-select: none;
    /* a layer of its own whose changes stay inside it: the machine's
       figures change every 2 s, and redraw only this strip */
    contain: layout style;
    will-change: transform;
  }
  .left {
    display: flex;
    flex-wrap: nowrap;
    align-items: center;
    gap: 2px 8px;
    flex: 1 1 auto;
    min-width: 0;
    overflow: hidden;
  }
  .rightg {
    display: flex;
    align-items: center;
    gap: 2px 10px;
    margin-left: auto;
    min-width: 0;
    flex: 0 1 auto;
    overflow: hidden;
  }
  .seg {
    height: 22px;
    padding: 0 6px;
    border: 0;
    border-radius: 5px;
    background: transparent;
    color: var(--text-2);
    font: 500 12px/1 var(--font);
    display: inline-flex;
    align-items: center;
    gap: 6px;
    white-space: nowrap;
    font-variant-numeric: tabular-nums;
    flex: none;
  }
  button.seg:hover {
    background: var(--surface-2);
  }
  .plain {
    cursor: default;
  }
  .strong {
    color: var(--text);
    font-weight: 600;
  }
  .pillseg {
    padding: 0 2px;
  }
  .mode {
    position: relative;
    overflow: hidden;
    height: 18px;
    padding: 0 7px;
    border-radius: 6px;
    font: 700 10.5px/18px var(--font);
    letter-spacing: 0.06em;
  }
  .mode.ask {
    background: var(--ask-bg);
    color: var(--text);
  }
  .mode.auto {
    background: var(--ok-bg);
    color: var(--ok-text);
  }
  .mode.bypass {
    background: var(--bypass-grad);
    color: var(--on-fill);
  }
  .pulse {
    position: absolute;
    inset: 0;
    background: #fff;
    opacity: 0;
  }
  .ldot {
    width: 7px;
    height: 7px;
    border-radius: 50%;
    background: var(--ok);
  }
  .bad {
    color: var(--bad);
  }
  .state.warn {
    color: var(--warn-text);
  }
  .state b {
    color: var(--cyan-text);
    font-weight: 600;
  }
  .hint {
    color: var(--text-3);
    max-width: 30vw;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .mini {
    width: 24px;
    height: 4px;
    border-radius: 2px;
    background: var(--track);
    overflow: hidden;
    display: inline-flex;
  }
  .mini span,
  .bar span {
    display: block;
    width: 100%;
    height: 100%;
    transform-origin: left;
    background: var(--ok);
  }
  .mini.warn span,
  .bar .warn {
    background: var(--warn);
  }
  .mini.bad span,
  .bar .bad {
    background: var(--bad);
  }
  .machine {
    display: flex;
    flex-direction: column;
    gap: 8px;
    padding: 8px;
    font: 400 12.5px/18px var(--font);
  }
  .mh {
    font-weight: 600;
  }
  .mrow {
    display: grid;
    grid-template-columns: 40px 1fr auto;
    gap: 10px;
    align-items: center;
    color: var(--text-2);
  }
  .bar {
    height: 6px;
    border-radius: 3px;
    background: var(--track);
    overflow: hidden;
  }
  .mrow b {
    color: var(--text);
    font-weight: 500;
  }
  .mnote {
    color: var(--text-3);
    font-size: 12px;
  }
  @media (max-width: 1024px) {
    .d0,
    .d1 {
      display: none;
    }
  }
  @media (max-width: 900px) {
    .d2,
    .d3 {
      display: none;
    }
  }
  @media (max-width: 760px) {
    .d4 {
      display: none;
    }
  }
</style>
