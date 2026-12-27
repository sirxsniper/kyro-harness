<script lang="ts">
  // One step of an agent (a tool call under it), as the conversation's tool
  // rows draw it (design spec 4, Tool call row): ⚑, icon, name, what it ran
  // on, its result, danger flags, its time; a click folds its output open.
  import DiffLines from "../DiffLines.svelte";
  import Icon from "../Icon.svelte";
  import { parseNumbered } from "../lib/diff";
  import { stepDuration } from "../lib/format";
  import { toolLook } from "../lib/icons";
  import { stepTime } from "../lib/work";
  import type { Item, TextOrBlob } from "../../../lib/contract";

  let { step, now }: { step: Item<"tool_call">; now: number } = $props();

  const f = $derived(step.fields);
  const look = $derived(toolLook(f.name, f.family, f.status));
  const live = $derived(f.status === "running" || f.status === "writing");
  const failed = $derived(f.status === "error" || (f.status !== "stopped" && f.exit_code !== undefined && f.exit_code !== 0));
  const time = $derived(stepTime(f, now));
  let open = $state(false);

  const flagWords: Record<string, string> = { delete: "DELETES", leave: "SENDS OUT", stop: "STOPS", system: "SYSTEM", discard: "DISCARDS", secrets: "SECRETS", disaster: "DISASTER" };

  function text(t: TextOrBlob | undefined): string {
    if (!t) return "";
    return typeof t === "string" ? t : (t.preview ?? "");
  }
  const result = $derived(text(f.result));
  const diffText = $derived(text(f.diff));
  const hunks = $derived(open && diffText ? parseNumbered(diffText) : []);
  const outLines = $derived(open && !diffText ? result.split("\n").slice(0, 40) : []);
  const canOpen = $derived(!!(result || diffText || f.reason || (live && f.progress?.length)));
  // The display without what the row says already, as the conversation's
  // tool rows do: what it ran on, the counts, the exit code, the time.
  const display = $derived.by(() => {
    let d = f.display ?? "";
    if (f.exit_code !== undefined) d = d.replace(/\bexit -?\d+\b/, "");
    if (f.duration_ms !== undefined) d = d.replace(/(?:^|·)\s*\d+(?:\.\d+)?(?:ms|s)\s*$/, "");
    d = d.trim();
    if (f.summary && d.startsWith(f.summary)) d = d.slice(f.summary.length);
    return d.replace(/^[\s·]+|[\s·]+$/g, "");
  });
</script>

<div class="step">
  <button type="button" class="row" aria-expanded={canOpen ? open : undefined} disabled={!canOpen} onclick={() => (open = !open)}>
    <span class="flag">{#if f.flags?.length || f.unasked}<Icon name="flag" size={14} />{/if}</span>
    <span class={["ic", look.tone]}><Icon name={look.icon} /></span>
    <span class="label">{f.label || f.name}</span>
    {#if f.summary}<span class="sum kdp-mono" title={f.summary}>{f.summary}</span>{/if}
    {#if f.status === "writing" && f.size}
      <span class="res">· {(f.size / 1000).toFixed(1)}k characters so far</span>
    {:else if f.added || f.removed}
      <span class="res">{#if f.added}<span class="ok">+{f.added}</span>{/if} {#if f.removed}<span class="bad">−{f.removed}</span>{/if}</span>
    {:else if display}
      <span class={["res", failed && "bad", f.status === "attention" && "warn"]}>· {display}</span>
    {/if}
    {#each f.flags ?? [] as fl (fl)}<span class="kdp-chip danger">{flagWords[fl] ?? fl.toUpperCase()}</span>{/each}
    {#if f.unasked}<span class="kdp-chip unasked">UNASKED</span>{/if}
    <span class="time kdp-num">{stepDuration(time)}</span>
    {#if live}<Icon name="spinner" size={14} spin />{:else if canOpen}<Icon name={open ? "chevron-down" : "chevron-right"} size={14} />{:else}<span class="sp"></span>{/if}
  </button>
  {#if live && f.progress?.length && !open}
    <div class="progress kdp-mono">{#each f.progress.slice(-2) as p, i (i)}<div>{p}</div>{/each}</div>
  {/if}
  {#if f.status === "error" && f.reason && !open}
    <div class="reason">{f.reason.split("\n").slice(0, 2).join(" · ")}</div>
  {/if}
  {#if open}
    <div class="out kdp-unfold">
      {#if hunks.length}
        <div class="diffbox kdp-scroll">
          {#each hunks as h, i (i)}<DiffLines lines={h.lines} />{/each}
        </div>
      {:else if outLines.length}
        <pre class={["lines", failed && "failing"]}>{outLines.join("\n")}{result.split("\n").length > 40 ? "\n…" : ""}</pre>
      {:else if f.reason}
        <pre class="lines failing">{f.reason}</pre>
      {:else if f.progress?.length}
        <pre class="lines">{f.progress.join("\n")}</pre>
      {/if}
    </div>
  {/if}
</div>

<style>
  .step {
    display: flex;
    flex-direction: column;
    gap: 4px;
  }
  .row {
    display: flex;
    align-items: center;
    gap: 8px;
    min-height: 30px;
    padding: 0 8px;
    margin: 0 -8px;
    width: calc(100% + 16px);
    border: 0;
    border-radius: 8px;
    background: transparent;
    text-align: left;
    font: 400 13px/18px var(--p-ui);
    color: var(--p-text-2);
    min-width: 0;
  }
  .row:not(:disabled):hover {
    background: var(--p-s3);
  }
  .row:disabled {
    cursor: default;
  }
  .flag {
    width: 14px;
    flex: none;
    color: var(--p-orange);
  }
  .ic {
    display: inline-flex;
  }
  .accent {
    color: var(--p-accent);
  }
  .orange {
    color: var(--p-orange);
  }
  .ok {
    color: var(--p-ok);
  }
  .cyan {
    color: var(--p-cyan);
  }
  .purple {
    color: var(--p-purple);
  }
  .light {
    color: var(--p-light);
  }
  .warn {
    color: var(--p-warn);
  }
  .bad {
    color: var(--p-bad);
  }
  .label {
    font-weight: 600;
    color: var(--p-text);
    min-width: 56px;
    white-space: nowrap;
  }
  .sum {
    font-size: 12.5px;
    color: var(--p-text);
    flex: 0 1 auto;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .res {
    white-space: nowrap;
  }
  .unasked {
    background: var(--p-purple);
    color: var(--p-on-fill);
  }
  .time {
    margin-left: auto;
    font-size: 12px;
    color: var(--p-text-3);
    padding-left: 8px;
  }
  .sp {
    width: 14px;
  }
  .progress {
    margin-left: 22px;
    padding-left: 8px;
    border-left: 1px solid var(--p-line);
    font-size: 12px;
    line-height: 16px;
    color: var(--p-text-3);
    white-space: pre;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .reason {
    margin-left: 22px;
    font: 400 12.5px/18px var(--p-ui);
    color: var(--p-bad);
  }
  .out {
    margin-left: 22px;
  }
  .diffbox {
    background: var(--p-code-box);
    border: 1px solid var(--p-line-soft);
    border-radius: 10px;
    max-height: 360px;
  }
  .lines {
    margin: 0;
    font: 400 12.5px/20px var(--p-mono);
    color: var(--p-text-2);
    white-space: pre-wrap;
    overflow-wrap: anywhere;
    max-height: 360px;
    overflow: auto;
  }
  .lines.failing {
    color: var(--p-bad);
  }
</style>
