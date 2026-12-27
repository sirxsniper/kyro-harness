<script lang="ts">
  // The Context popover (design spec 6i): what fills the context window:
  // used and left, a bar of its parts with the compaction mark and the
  // reserve after it, the legend, the cache, instructions, model, server,
  // subagents, sandbox, the largest items, what Kyro waited for, the
  // weekly allowance; then Compact now (with what to keep word for word),
  // compaction when idle, and the context window's cap. It reads
  // desktop.context when it opens; the figures that change come from the
  // status part.
  import { onMount } from "svelte";
  import type { DesktopResults } from "../../../lib/contract";
  import type { Session } from "../../../lib/session/store.svelte";
  import { contextColor } from "../../../lib/ui/context";
  import Icon from "../../../lib/ui/Icon.svelte";
  import Kbd from "../../../lib/ui/Kbd.svelte";
  import ProgressBar from "../../../lib/ui/ProgressBar.svelte";
  import { runCommand, setSetting, settingValues } from "../actions.svelte";
  import { catalogueCommand } from "../commands";
  import { clock, contextFigures, resetsAt, tokens, windowSize } from "../format";
  import { host } from "../host.svelte";
  import CompactionBar from "../parts/CompactionBar.svelte";

  let { session, light = false, onclose }: { session: Session; light?: boolean; onclose: () => void } = $props();

  type Ctx = DesktopResults["desktop.context"];
  let detail = $state<Ctx | undefined>();
  let rows = $state<Record<string, string>>({});
  let keep = $state("");
  let problem = $state("");
  let windowMenu = $state(false);

  const st = $derived(session.t.state);
  const status = $derived(st.status);
  const working = $derived(status?.state === "working");
  const compaction = $derived(st.live?.compaction);
  const used = $derived(status?.context_used ?? detail?.used ?? 0);
  const max = $derived(status?.context_max ?? detail?.max ?? 0);
  const compactAt = $derived(status?.compact_at ?? detail?.compact_at);
  const f = $derived(contextFigures(used, max, compactAt));
  const color = $derived(contextColor(f.p, light ? "light" : "dark"));
  const messages = $derived(session.t.items.filter((i) => i.kind === "user_message" || i.kind === "assistant_message").length);

  let box = $state<HTMLElement>();

  onMount(() => {
    box?.focus();
    void session.send({ type: "desktop.context" }).then((ack) => {
      if (ack.status !== "refused") detail = ack.result as Ctx;
    });
    void settingValues(session).then((v) => (rows = v));
  });

  const parts = $derived.by(() => {
    const out: { key: string; label: string; tokens: number; color: string }[] = [];
    const colors: Record<string, string> = { system: "var(--light)", summary: "var(--warn)", conversation: "var(--accent)", tools: "var(--orange)" };
    for (const r of detail?.rows ?? []) {
      if (r.key === "free" || !r.tokens) continue;
      out.push({ key: r.key, label: r.label, tokens: r.tokens, color: colors[r.key] ?? "var(--text-3)" });
    }
    return out;
  });
  const free = $derived(Math.max(0, f.at - used));
  const reserve = $derived(f.tick !== undefined ? Math.max(0, max - (compactAt ?? max)) : 0);
  const barLabel = $derived(
    parts.map((p) => `${p.label} ${tokens(p.tokens)}`).join(", ") +
      `; ${tokens(free)} free${f.tick !== undefined ? ` before compaction at ${tokens(compactAt)}; ${tokens(reserve)} reserve` : ""}`,
  );

  const weekly = $derived(status?.week_used_percent);
  const server = $derived(detail?.server ?? status?.provider);

  async function compact() {
    problem = "";
    const cmd = catalogueCommand("compact");
    if (!cmd) return;
    const ack = await runCommand(session, cmd, keep.trim());
    if (ack?.status === "refused") problem = ack.message || "It cannot compact now.";
    else keep = "";
  }

  async function stop() {
    await session.send({ type: "stop" });
  }

  async function cap(label: string) {
    windowMenu = false;
    const ack = await setSetting(session, "ctxlimit", new RegExp("^" + label.replace(/[.*+?^${}()|[\]\\]/g, "\\$&"), "i"));
    if (ack.status === "refused") problem = ack.message || "";
    rows = await settingValues(session);
  }

  const caps = $derived(["All of it", ...["32k", "64k", "128k", "256k"].filter((k) => parseInt(k) * 1000 < max)]);
  const capShown = $derived(!rows.ctxlimit || /^all/i.test(rows.ctxlimit) ? `All of it · ${windowSize(max)}` : rows.ctxlimit.replace(/^at most /i, "At most "));
</script>

<div class="wrap" bind:this={box} tabindex="-1">
  <div class="head">
    <h2>Context</h2>
    <span class="src">{detail?.window_from_server === false ? `capped at ${windowSize(max)} in Settings` : "window read from the server"}</span>
  </div>

  {#if max}
    <div class="figure">
      <span class="big tnum">{tokens(used)}</span><span class="of">of {windowSize(max)} used</span>
      <span class={["left", { over: f.over }]} style:color={f.over ? undefined : color}>{f.leftWords}</span>
    </div>

    <div class="bar" role="img" aria-label={barLabel}>
      {#each parts as p (p.key)}
        <span style="flex: 0 0 {(100 * p.tokens) / max}%; background: {p.color}"></span>
      {:else}
        <span style="flex: 0 0 {100 * f.fill}%; background: {color}"></span>
      {/each}
      {#if f.tick !== undefined}
        <span class="reserve" style="left: {100 * f.tick}%"></span>
        <span class="tick" style="left: {100 * f.tick}%"></span>
      {/if}
    </div>

    <div class="legend">
      {#each parts as p (p.key)}
        <!-- the system prompt's row is the whole width (the board), its long label on one line -->
        <div class={{ wide: p.key === "system" }}><span class="sq" style="background: {p.color}"></span><span class="l">{p.label}</span><span class="n tnum">{tokens(p.tokens)}</span></div>
      {/each}
      <div><span class="sq freebox"></span><span class="l">{f.tick !== undefined ? "Free until compaction" : "Free"}</span><span class="n tnum">{tokens(free)}</span></div>
      {#if f.tick !== undefined}
        <div><span class="sq res"></span><span class="l">Reserve after the mark</span><span class="n tnum">{tokens(reserve)}</span></div>
      {/if}
    </div>
  {:else}
    <p class="muted">The model's context window is not known yet.</p>
  {/if}

  <dl>
    {#if status?.cache_percent !== undefined || detail?.cache_percent !== undefined}<dt>Prompt cache</dt><dd>{detail?.cache_percent ?? status?.cache_percent}% of the last prompt</dd>{/if}
    {#if detail?.instructions}<dt>Instructions</dt><dd>{detail.instructions}</dd>{/if}
    {#if detail?.model || status?.model_name}<dt>Model</dt><dd>{detail?.model ?? status?.model_name}{status?.provider ? ` on ${status.provider}` : ""}</dd>{/if}
    {#if server}<dt>Server</dt><dd>{server}</dd>{/if}
    {#if detail?.subagents}<dt>Subagents</dt><dd>{detail.subagents}</dd>{/if}
    {#if detail?.sandbox}<dt>Sandbox</dt><dd>{detail.sandbox}</dd>{/if}
  </dl>

  {#if detail?.largest?.length}
    <section>
      <h3>Largest items</h3>
      {#each detail.largest as l (l)}
        {const m = $derived(/^(.*?)\s*[·:]\s*([\d.]+[kM]?)$/.exec(l))}
        <div class="li"><span>{m ? m[1] : l}</span>{#if m}<span class="n tnum">{m[2]}</span>{/if}</div>
      {/each}
    </section>
  {/if}

  {#if detail?.waits?.length}
    <section class="tnum">
      <h3>Waited</h3>
      {#each detail.waits.slice(-5).reverse() as w (w.at + w.agent)}
        <div class="li">{clock(w.at)} · {w.agent} · {w.took_ms < 10_000 ? (w.took_ms / 1000).toFixed(1) : Math.round(w.took_ms / 1000)} s · {w.why}</div>
      {/each}
    </section>
  {/if}

  {#if weekly !== undefined}
    <section class="week">
      <div class="wh"><h3>Weekly</h3><span class="tnum">{status?.provider ?? "Allowance"} {Math.round(weekly)}%{status?.week_resets_at ? ` · resets ${resetsAt(status.week_resets_at)}` : ""}</span></div>
      <ProgressBar value={weekly / 100} label="Weekly allowance used" height={6} color={weekly >= 90 ? "var(--bad)" : "var(--cyan)"} />
      <p class="muted small">The turn that reaches 100% is the last; later messages wait for the reset.</p>
    </section>
  {/if}

  <div class="acts">
    {#if compaction}
      <CompactionBar c={compaction} startedAt={st.live?.working?.started_at} onstop={stop} />
    {:else if working}
      <p class="muted">Kyro is working; it compacts by itself when needed.</p>
    {:else}
      <div class="go">
        <label>Keep in full (optional)<input bind:value={keep} placeholder="what the summary must keep word for word" onkeydown={(e) => e.key === "Enter" && compact()} /></label>
        <button type="button" class="primary" aria-disabled={messages < 4 ? "true" : undefined} title={messages < 4 ? "Nothing to compact yet" : undefined} onclick={() => messages >= 4 && compact()}
          ><Icon name="thinking" size={14} />Compact now</button>
      </div>
      {#if messages < 4}<p class="muted small">Nothing to compact yet.</p>{/if}
    {/if}
    {#if problem}<p class="problem" role="alert">{problem}</p>{/if}
    <div class="quiet">
      <span>Compact when idle: {rows.idlecompact ?? "…"}</span><span class="d">·</span>
      <button type="button" class="link" onclick={() => (host.open("settings", "behaviour"), onclose())}>Change</button>
    </div>
    <div class="quiet cw">
      <span id="kdc-cw">Context window</span>
      <span class="selwrap">
        <button type="button" class="select" aria-haspopup="listbox" aria-expanded={windowMenu} aria-labelledby="kdc-cw" onclick={() => (windowMenu = !windowMenu)}>{capShown}<Icon name="chevron-down" size={14} /></button>
        {#if windowMenu}
          <div class="options kd-pop" role="listbox" aria-label="Context window">
            {#each caps as c (c)}
              <button type="button" role="option" aria-selected={capShown.startsWith(c)} onclick={() => cap(c === "All of it" ? "All" : c)}>{c === "All of it" ? `All of it · ${windowSize(max)}` : `At most ${c}`}</button>
            {/each}
          </div>
        {/if}
      </span>
    </div>
  </div>
  <p class="keys"><Kbd keys="Ctrl+I" /> opens this · /context too</p>
</div>

<style>
  .wrap {
    outline: 0;
    padding: 14px 16px;
    display: flex;
    flex-direction: column;
    gap: 12px;
  }
  .head {
    display: flex;
    align-items: baseline;
    gap: 8px;
  }
  h2 {
    font: 600 14px/20px var(--font);
    color: var(--text);
  }
  .src {
    margin-left: auto;
    font: 400 12px/16px var(--font);
    color: var(--text-3);
  }
  .figure {
    display: flex;
    flex-wrap: wrap;
    align-items: baseline;
    gap: 2px 8px;
  }
  .big {
    font: 600 28px/30px var(--display);
    color: var(--text);
  }
  .of {
    font: 400 14px/20px var(--font);
    color: var(--text-2);
  }
  .left {
    margin-left: auto;
    font: 500 13px/20px var(--font);
  }
  .left.over {
    color: var(--bad);
    font-weight: 600;
  }
  .bar {
    position: relative;
    height: 10px;
    border-radius: 5px;
    background: var(--track);
    overflow: hidden;
    display: flex;
  }
  .bar > span:not(.tick, .reserve) {
    box-shadow: inset -1px 0 0 var(--surface-2);
  }
  .reserve {
    position: absolute;
    top: 0;
    bottom: 0;
    right: 0;
    background: var(--reserve);
  }
  .tick {
    position: absolute;
    top: 0;
    bottom: 0;
    width: 2px;
    background: var(--text);
  }
  .legend {
    display: grid;
    grid-template-columns: repeat(2, minmax(0, 1fr));
    gap: 4px 16px;
    font: 400 12.5px/18px var(--font);
    color: var(--text-2);
  }
  .legend > div {
    display: flex;
    align-items: center;
    gap: 6px;
  }
  .legend .wide {
    grid-column: 1 / -1;
  }
  .sq {
    width: 8px;
    height: 8px;
    border-radius: 2px;
    flex: none;
  }
  .freebox {
    background: var(--track);
    box-shadow: inset 0 0 0 1px var(--line-strong);
  }
  .res {
    background: var(--reserve);
    box-shadow: inset 0 0 0 1px var(--danger-line);
  }
  .l {
    flex: 1;
    min-width: 0;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .n {
    color: var(--text);
  }
  dl {
    margin: 0;
    display: grid;
    grid-template-columns: 120px minmax(0, 1fr);
    gap: 2px 12px;
    font: 400 13px/18px var(--font);
  }
  dt {
    color: var(--text-3);
  }
  dd {
    margin: 0;
    color: var(--text);
  }
  section {
    display: flex;
    flex-direction: column;
    gap: 2px;
    font: 400 12.5px/18px var(--font);
    color: var(--text-2);
  }
  h3 {
    margin: 0 0 2px;
    font: 600 11px/16px var(--font);
    letter-spacing: 0.06em;
    text-transform: uppercase;
    color: var(--text-3);
  }
  .li {
    display: flex;
    gap: 8px;
  }
  .li > span:first-child {
    flex: 1;
    min-width: 0;
  }
  .week {
    gap: 6px;
  }
  .wh {
    display: flex;
    align-items: center;
    gap: 8px;
  }
  .wh h3 {
    margin: 0;
  }
  .wh span {
    margin-left: auto;
    font: 500 12.5px/18px var(--font);
    color: var(--text);
  }
  .muted {
    font: 400 13px/18px var(--font);
    color: var(--text-2);
  }
  .muted.small {
    font-size: 12px;
    line-height: 16px;
    color: var(--text-3);
  }
  .acts {
    border-top: 1px solid var(--line-soft);
    padding-top: 12px;
    display: flex;
    flex-direction: column;
    gap: 8px;
  }
  .go {
    display: flex;
    align-items: flex-end;
    gap: 8px;
  }
  .go label {
    flex: 1;
    min-width: 0;
    display: flex;
    flex-direction: column;
    gap: 4px;
    font: 500 12px/16px var(--font);
    color: var(--text-2);
  }
  .go input {
    height: 32px;
    padding: 0 10px;
    border-radius: var(--r-btn);
    border: 1px solid var(--line-strong);
    background: var(--bg);
    color: var(--text);
    font: 400 12.5px/1 var(--font);
    min-width: 0;
  }
  .primary {
    height: 32px;
    padding: 0 14px;
    border-radius: var(--r-btn);
    border: 0;
    background: var(--cyan);
    color: var(--on-cyan);
    font: 600 13px/1 var(--font);
    display: inline-flex;
    align-items: center;
    gap: 6px;
    white-space: nowrap;
  }
  .primary[aria-disabled="true"] {
    opacity: 0.45;
  }
  .problem {
    font: 400 12.5px/18px var(--font);
    color: var(--warn-text);
  }
  .quiet {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 4px 8px;
    font: 400 12.5px/18px var(--font);
    color: var(--text-2);
  }
  .d {
    color: var(--text-3);
  }
  .link {
    border: 0;
    padding: 0;
    background: transparent;
    color: var(--cyan-text);
    font: inherit;
  }
  .cw {
    gap: 10px;
  }
  .selwrap {
    margin-left: auto;
    position: relative;
  }
  .select {
    height: 32px;
    min-width: 160px;
    padding: 0 10px 0 12px;
    border-radius: var(--r-btn);
    border: 1px solid var(--line-strong);
    background: var(--bg);
    color: var(--text);
    font: 400 13px/1 var(--font);
    display: inline-flex;
    align-items: center;
    justify-content: space-between;
    gap: 10px;
  }
  .options {
    position: absolute;
    right: 0;
    bottom: calc(100% + 4px);
    min-width: 180px;
    background: var(--surface-2);
    border: 1px solid var(--line);
    border-radius: var(--r-pop);
    box-shadow: var(--shadow-pop);
    padding: 6px;
    display: flex;
    flex-direction: column;
    gap: 1px;
    z-index: 3;
  }
  .options button {
    height: 32px;
    padding: 0 10px;
    border: 0;
    border-radius: 7px;
    background: transparent;
    color: var(--text);
    font: 400 13px/1 var(--font);
    text-align: left;
  }
  .options button:hover,
  .options button[aria-selected="true"] {
    background: var(--surface-3);
  }
  .keys {
    display: flex;
    align-items: center;
    gap: 6px;
    font: 400 12px/16px var(--font);
    color: var(--text-3);
  }
</style>
