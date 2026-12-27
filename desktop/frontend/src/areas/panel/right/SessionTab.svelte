<script lang="ts">
  // The right panel's Session tab (design spec 5f): how long it has run,
  // the context meter with what fills it (desktop.context, read when the
  // tab opens and after each turn), the session's figures, and the tip.
  import Icon from "../Icon.svelte";
  import { desktop } from "../lib/commands";
  import { clockTime, num, sessionAge, tokens } from "../lib/format";
  import { lightTheme, rampColour } from "../lib/ramp";
  import { windowSize } from "../../../lib/ui/context";
  import type { DesktopResults } from "../../../lib/contract";
  import type { Session } from "../../../lib/session/store.svelte";

  let { session, onContext }: { session: Session; onContext?: () => void } = $props();

  const status = $derived(session.t.state.status);
  const desk = $derived(session.t.state.desktop);
  const panelRows = $derived(session.t.state.panels?.find((p) => p.id === "session")?.rows ?? []);
  let ctx = $state<DesktopResults["desktop.context"] | undefined>();
  let ext = $state<DesktopResults["desktop.extensions"] | undefined>();

  // Read what fills the context now, and again whenever a turn ends.
  let lastState = "";
  let asked = false;
  $effect(() => {
    const st = status?.state ?? "";
    const turnEnded = lastState === "working" && st !== "working";
    lastState = st;
    if (asked && !turnEnded) return;
    asked = true;
    void desktop(session, { type: "desktop.context" }).then((r) => r && (ctx = r));
    // What the session loaded, once (a /reload or a new session makes a new panel).
    if (!ext) void desktop(session, { type: "desktop.extensions" }).then((r) => r && (ext = r));
  });

  // "MCP 2 · skills 3 · memory 4 · KYRO.md · gopls"
  const loaded = $derived.by(() => {
    if (!ext) return undefined;
    const parts: string[] = [];
    const mcp = ext.mcp.filter((m) => m.state === "connected").length;
    if (mcp) parts.push(`MCP ${mcp}`);
    if (ext.skills.length) parts.push(`skills ${ext.skills.length}`);
    if (ext.memory.length) parts.push(`memory ${ext.memory.length}`);
    if (ctx?.instructions) parts.push(ctx.instructions);
    parts.push(...ext.code.filter((c) => c.installed).slice(0, 3).map((c) => c.name));
    return parts.join(" · ") || undefined;
  });

  const used = $derived(ctx?.used ?? status?.context_used ?? 0);
  const max = $derived(ctx?.max ?? status?.context_max ?? 0);
  const compactAt = $derived(ctx?.compact_at ?? status?.compact_at);
  const until = $derived(compactAt ?? max);
  const p = $derived(until ? used / until : 0);
  const colour = $derived(rampColour(p, lightTheme()));
  const left = $derived(Math.max(until - used, 0));

  const parts: Record<string, { label: string; colour: string }> = {
    system: { label: "System", colour: "var(--p-light)" },
    summary: { label: "Summary", colour: "var(--p-purple)" },
    conversation: { label: "Conversation", colour: "var(--p-accent)" },
    tools: { label: "Tool output", colour: "var(--p-orange)" },
  };
  const segs = $derived(
    (ctx?.rows ?? []).filter((r) => r.key !== "free" && r.tokens > 0).map((r) => ({ ...r, ...parts[r.key], share: max ? (r.tokens / max) * 100 : 0 })),
  );

  const since = $derived(session.info?.started ?? 0);
  // Turns are your messages, as the Sessions view counts them (the engine's
  // figure counts its own automatic turns too: "Turns 5" beside 4 messages);
  // the engine's words after the number stay
  const mine = $derived.by(() => {
    let n = 0;
    for (const it of session.t.items) {
      if (it.kind === "compacted") return undefined; // earlier messages are in the summary: the engine's count stands
      if (it.kind === "history") n += ((it.fields as { turns?: unknown[] }).turns ?? []).length;
      else if (it.kind === "user_message" && !it.parent) {
        const f = it.fields as { shell?: boolean; private?: boolean };
        if (!f.shell && !f.private) n++;
      }
    }
    return n;
  });
  const turns = $derived.by(() => {
    const t = panelRows.find((r) => r.label === "Turns")?.text;
    return t && mine !== undefined && mine > 0 ? t.replace(/^\d+/, String(mine)) : t;
  });

  const facts = $derived(
    [
      ["Turns", turns],
      ["Model", status?.model_name ?? ctx?.model],
      ["Speed", status?.last_tps ? `${status.last_tps.toFixed(1)} tok/s` : undefined],
      ["Prefill", status?.prefill_tps ? `${num(status.prefill_tps)} tok/s` : undefined],
      ["First token", status?.ttft_ms ? `${(status.ttft_ms / 1000).toFixed(1)} s` : undefined],
      ["Cache", status?.cache_percent !== undefined ? `${status.cache_percent}% of the last prompt` : undefined],
      ["Server", ctx?.server ?? status?.provider],
      ["Subagents", ctx?.subagents],
      ["Loaded", loaded],
      ["Instructions", loaded ? undefined : ctx?.instructions],
      ["Sandbox", ctx?.sandbox],
    ].filter((f): f is [string, string] => !!f[1]),
  );

  // A tip's commands, keys and line ranges drawn as code.
  const tipParts = $derived((desk?.tip ?? "").split(/((?:^|(?<=\s))(?:[/!#@][\w:#.-]+|!!))/g).filter(Boolean));
</script>

<section class="sess kdp-unfold" aria-labelledby="kdp-sess-h">
  <div class="kdp-head">
    <h2 class="kdp-caps" id="kdp-sess-h">Session</h2>
    {#if since}<span class="kdp-meta">{sessionAge(Date.now() - since)} · since {clockTime(since)}</span>{/if}
  </div>

  {#if max}
    <div class="ctx">
      <div class="ctx-top">
        <span class="lbl">Context</span>
        <span class="fig kdp-num">{tokens(used)} of {windowSize(max)}</span>
        <button type="button" class="details" onclick={() => (onContext ? onContext() : window.dispatchEvent(new CustomEvent("kd:panel-context")))}>
          Details<kbd>Ctrl I</kbd>
        </button>
      </div>
      <div class="meter" role="img" aria-label={`Context: ${tokens(used)} of ${windowSize(max)} used${compactAt ? `, compaction at ${tokens(compactAt)}` : ""}`}>
        {#if segs.length}
          {#each segs as s (s.key)}
            <span class="seg" style:flex-basis={s.share + "%"} style:background={s.colour}></span>
          {/each}
        {:else}
          <span class="seg" style:flex-basis={(max ? (used / max) * 100 : 0) + "%"} style:background={colour}></span>
        {/if}
        {#if compactAt && max}
          <span class="reserve" style:left={(compactAt / max) * 100 + "%"}></span>
          <span class="tick" style:left={(compactAt / max) * 100 + "%"}></span>
        {/if}
      </div>
      {#if segs.length}
        <div class="legend">
          {#each segs as s (s.key)}
            <span><span class="sw" style:background={s.colour}></span>{s.label} {tokens(s.tokens)}</span>
          {/each}
        </div>
      {/if}
      <div class="left kdp-num" style:color={colour}>
        {#if compactAt}{used >= compactAt ? "Past the compaction point: it compacts at the next turn" : `${tokens(left)} left until compaction`}{:else}{tokens(left)} left{/if}
      </div>
    </div>
  {/if}

  {#if facts.length || status?.host}
    <dl class="facts">
      {#each facts as [k, v] (k)}
        <dt>{k}</dt>
        <dd>{v}</dd>
      {/each}
      {#if status?.host}
        <dt>Host</dt>
        <dd class="warn">{status.host}</dd>
      {/if}
    </dl>
  {/if}
</section>

{#if desk?.tip}
  <section class="tip kdp-unfold" aria-labelledby="kdp-tip-h">
    <h2 class="kdp-caps" id="kdp-tip-h">Tip</h2>
    <p>
      <Icon name="sparkle" size={14} />
      <span>
        {#each tipParts as part, i (i)}
          {#if /^([/!#@][\w:#.-]+|!!)$/.test(part)}<span class="kdp-code">{part}</span>{:else}{part}{/if}
        {/each}
      </span>
    </p>
  </section>
{/if}

<style>
  section {
    display: flex;
    flex-direction: column;
    gap: 10px;
  }
  .ctx {
    display: flex;
    flex-direction: column;
    gap: 8px;
    padding: 12px;
    border-radius: 10px;
    background: var(--p-s2);
    border: 1px solid var(--p-line-soft);
  }
  .ctx-top {
    display: flex;
    align-items: baseline;
    gap: 6px;
  }
  .lbl {
    font: 500 13px/18px var(--p-ui);
    color: var(--p-text);
  }
  .fig {
    font: 400 12.5px/18px var(--p-ui);
    color: var(--p-text-2);
  }
  .details {
    margin-left: auto;
    height: 24px;
    padding: 0 8px;
    border-radius: 6px;
    border: 0;
    background: transparent;
    color: var(--p-cyan-text);
    font: 500 12px/1 var(--p-ui);
    display: inline-flex;
    align-items: center;
    gap: 6px;
  }
  .details:hover {
    background: var(--p-s3);
  }
  .meter {
    position: relative;
    height: 10px;
    border-radius: 5px;
    background: var(--p-track);
    overflow: hidden;
    display: flex;
  }
  .seg {
    flex: 0 0 auto;
    box-shadow: inset -1px 0 0 var(--p-s2);
  }
  .reserve {
    position: absolute;
    top: 0;
    bottom: 0;
    right: 0;
    background: var(--p-reserve);
  }
  .tick {
    position: absolute;
    top: 0;
    bottom: 0;
    width: 2px;
    background: var(--p-text);
  }
  .legend {
    display: flex;
    flex-wrap: wrap;
    gap: 4px 12px;
    font: 400 12px/16px var(--p-ui);
    color: var(--p-text-2);
  }
  .legend > span {
    display: inline-flex;
    align-items: center;
    gap: 5px;
  }
  .sw {
    width: 8px;
    height: 8px;
    border-radius: 2px;
  }
  .left {
    font: 500 12.5px/18px var(--p-ui);
  }
  .facts {
    margin: 0;
    display: grid;
    grid-template-columns: 92px minmax(0, 1fr);
    gap: 6px 12px;
    font: 400 12.5px/18px var(--p-ui);
  }
  .facts dt {
    color: var(--p-text-3);
  }
  .facts dd {
    margin: 0;
    color: var(--p-text);
    font-variant-numeric: tabular-nums;
    overflow-wrap: anywhere;
  }
  .facts dd.warn {
    color: var(--p-warn);
  }
  .tip {
    gap: 6px;
    padding-top: 14px;
    border-top: 1px solid var(--p-line-soft);
  }
  .tip p {
    margin: 0;
    display: flex;
    gap: 8px;
    font: 400 13px/20px var(--p-ui);
    color: var(--p-text-2);
  }
  .tip p > :global(.kdp-icon) {
    margin-top: 3px;
    color: var(--p-text-3);
  }
</style>
