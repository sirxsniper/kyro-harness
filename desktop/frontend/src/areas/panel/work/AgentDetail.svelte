<script lang="ts">
  // The work view's agent (AgentsJobs board): who it is, where it started,
  // its figures, Copy the report and a two-step Stop, ITS TASK, WHAT IT HAS
  // DONE (every step as a tool row), what it does now, ITS REPORT.
  import Icon from "../Icon.svelte";
  import StepRow from "./StepRow.svelte";
  import StopButton from "./StopButton.svelte";
  import { stopTarget } from "../lib/commands";
  import { ago, phaseName, plural, stepDuration } from "../lib/format";
  import { copyText, type Toasts } from "../lib/host.svelte";
  import type { AgentView } from "../lib/work";
  import type { Session } from "../../../lib/session/store.svelte";

  let { session, agent, now, toasts, stopArmed = $bindable(false) }: { session: Session; agent: AgentView; now: number; toasts: Toasts; stopArmed?: boolean } = $props();

  let allTask = $state(false);
  const report = $derived(typeof agent.report === "string" ? agent.report : (agent.report?.preview ?? ""));
  const running = $derived(agent.state === "running");
  // never fewer than the steps listed (the engine's count can lag them)
  const tools = $derived(Math.max(agent.tool_calls ?? 0, agent.steps.length));
  // How long it has run: never shorter than its steps took (the engine's and
  // the window's clocks may differ by a little); short spans to a tenth.
  const took = $derived.by(() => {
    let end = agent.ended_at ?? now;
    for (const s of agent.steps) {
      const f = s.fields;
      if (f.started_at && f.duration_ms !== undefined) end = Math.max(end, f.started_at + f.duration_ms);
    }
    return stepDuration(Math.max(0, end - agent.started_at));
  });
  const longTask = $derived((agent.task ?? "").split("\n").length > 4 || (agent.task ?? "").length > 360);

  export function copyReport() {
    if (!report) {
      toasts.show({ title: "Nothing to copy yet: this agent has not reported." });
      return;
    }
    void copyText(report, "the report", toasts);
  }
</script>

<div class="detail">
  <div class="intro">
    <span class="caps"><Icon name="agent" size={14} />Agent</span>
    <h2 class="title">{agent.title} <span class="kdp-chip role">{agent.role}</span></h2>
    <p class="where">
      {agent.phase ? `started in the ${phaseName(agent.phase)} phase` : "started by Kyro"}{agent.background ? " · in the background" : " · inside the turn"}{agent.stopped_by ? ` · stopped by ${agent.stopped_by}` : ""}
    </p>
    <p class="stats kdp-num">
      <span><strong>{tools}</strong> {tools === 1 ? "tool" : "tools"}</span>
      <span><strong>{took}</strong></span>
      {#if agent.files?.length}<span><strong>{agent.files.length}</strong> {agent.files.length === 1 ? "file" : "files"} changed</span>{/if}
    </p>
    <div class="acts">
      <button type="button" class="kdp-btn" disabled={!report} title={report ? undefined : "Nothing to copy yet: this agent has not reported."} onclick={copyReport}><Icon name="copy" size={14} />Copy the report<kbd>C</kbd></button>
      {#if running && agent.background}
        <StopButton question={`Stop ${agent.title} (${agent.role})?`} bind:armed={stopArmed} onstop={() => stopTarget(session, agent.id, toasts)} />
      {/if}
    </div>
  </div>

  {#if agent.task}
    <section>
      <h3 class="kdp-caps">Its task</h3>
      <p class={["task", !allTask && longTask && "clamp"]}>{agent.task}</p>
      {#if longTask}<button type="button" class="kdp-btn ghost small show" onclick={() => (allTask = !allTask)}>{allTask ? "Show less" : "Show all"}</button>{/if}
    </section>
  {/if}

  <section>
    <h3 class="kdp-caps">What it has done</h3>
    {#if agent.steps.length}
      <div class="steps">
        {#each agent.steps as s (s.id)}<StepRow step={s} {now} />{/each}
      </div>
    {:else if !running}
      <p class="dim">{agent.background ? "Its steps were not kept in this conversation." : "No steps."}</p>
    {/if}
    {#if running}
      <p class="now">
        <Icon name="spinner" size={14} spin />
        <em>{agent.activity || "thinking…"}</em>
      </p>
      {#if agent.words}<p class="words">{agent.words}</p>{/if}
    {/if}
  </section>

  {#if agent.files?.length}
    <section>
      <h3 class="kdp-caps">Files it changed</h3>
      <ul class="files">
        {#each agent.files as f (f.path)}
          <li><span class="kdp-mono">{f.path}</span>{#if f.added}<span class="add">+{f.added}</span>{/if}{#if f.removed}<span class="rem">−{f.removed}</span>{/if}</li>
        {/each}
      </ul>
    </section>
  {/if}

  <section>
    <h3 class="kdp-caps">Its report</h3>
    {#if report}
      <div class="report">{report}</div>
    {:else if agent.state === "stopped"}
      <p class="dim">Stopped before it reported.</p>
    {:else if agent.state === "failed"}
      <p class="dim bad">It failed before it reported.</p>
    {:else}
      <p class="dim">Not reported yet.</p>
    {/if}
  </section>
  {#if !running && agent.ended_at}
    <p class="small">{plural(tools, "tool call")} · ended {ago(Math.min(agent.ended_at, now), now)}</p>
  {/if}
</div>

<style>
  .detail {
    display: flex;
    flex-direction: column;
    gap: 18px;
    max-width: 860px;
  }
  .intro {
    display: flex;
    flex-direction: column;
    gap: 6px;
  }
  .caps {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    font: 600 11px/16px var(--p-ui);
    letter-spacing: 0.06em;
    text-transform: uppercase;
    color: var(--p-purple);
  }
  .title {
    margin: 0;
    display: flex;
    align-items: center;
    gap: 10px;
    font: 600 20px/26px var(--p-display);
    color: var(--p-text);
  }
  .where {
    margin: 0;
    font: 400 13px/18px var(--p-ui);
    color: var(--p-text-2);
  }
  .stats {
    margin: 0;
    display: flex;
    gap: 16px;
    font: 400 13px/18px var(--p-ui);
    color: var(--p-text-2);
  }
  .stats strong {
    color: var(--p-text);
    font-weight: 600;
  }
  .acts {
    display: flex;
    flex-wrap: wrap;
    gap: 8px;
    margin-top: 6px;
  }
  section {
    display: flex;
    flex-direction: column;
    gap: 8px;
  }
  .task {
    margin: 0;
    font: 400 14px/22px var(--p-ui);
    color: var(--p-text);
    white-space: pre-wrap;
    max-width: 72ch;
  }
  .clamp {
    display: -webkit-box;
    -webkit-line-clamp: 4;
    line-clamp: 4;
    -webkit-box-orient: vertical;
    overflow: hidden;
  }
  .show {
    align-self: flex-start;
    margin-left: -10px;
  }
  .steps {
    display: flex;
    flex-direction: column;
    gap: 2px;
  }
  .now {
    margin: 4px 0 0;
    display: flex;
    align-items: center;
    gap: 8px;
    font: 400 13px/18px var(--p-ui);
    color: var(--p-text-2);
    color: var(--p-cyan);
    min-width: 0;
  }
  .now em {
    color: var(--p-text-2);
  }
  .words {
    margin: 0 0 0 22px;
    font: 400 13px/20px var(--p-ui);
    color: var(--p-text-3);
    max-width: 72ch;
    display: -webkit-box;
    -webkit-line-clamp: 3;
    line-clamp: 3;
    -webkit-box-orient: vertical;
    overflow: hidden;
  }
  .files {
    list-style: none;
    margin: 0;
    padding: 0;
    display: flex;
    flex-direction: column;
    gap: 4px;
    font: 400 12.5px/18px var(--p-ui);
  }
  .files li {
    display: flex;
    gap: 8px;
  }
  .add {
    color: var(--p-ok);
  }
  .rem {
    color: var(--p-bad);
  }
  .report {
    font: 400 14px/22px var(--p-ui);
    color: var(--p-text);
    white-space: pre-wrap;
    max-width: 72ch;
    padding: 12px 14px;
    border-radius: 10px;
    background: var(--p-s2);
    border: 1px solid var(--p-line-soft);
  }
  .dim {
    margin: 0;
    font: 400 13px/18px var(--p-ui);
    color: var(--p-text-2);
  }
  .dim.bad {
    color: var(--p-bad);
  }
  .small {
    margin: 0;
    font: 400 12px/16px var(--p-ui);
    color: var(--p-text-3);
  }
</style>
