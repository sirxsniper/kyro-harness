<script lang="ts">
  // The work view's workflow (WorkLinux board): its goal, figures and plan,
  // Stop the workflow (two-step; the turn it runs in and its agents and
  // jobs stop, also between turns), and its
  // steps, each folding open to its agents: progress squares, a table of
  // Agent · Tools · Time with a two-step stop, and what the main agent does.
  import Icon from "../Icon.svelte";
  import Mark from "../Mark.svelte";
  import StopButton from "./StopButton.svelte";
  import { send, stopTarget } from "../lib/commands";
  import { duration, phaseName, plural } from "../lib/format";
  import { openFile, type Toasts } from "../lib/host.svelte";
  import { phaseAgents, workflowPosition, type AgentView, type WorkflowView } from "../lib/work";
  import type { Session } from "../../../lib/session/store.svelte";

  let {
    session,
    wf,
    agents,
    now,
    toasts,
    stopArmed = $bindable(false),
    allOpen = $bindable<boolean | undefined>(undefined),
    onagent,
  }: {
    session: Session;
    wf: WorkflowView;
    agents: AgentView[];
    now: number;
    toasts: Toasts;
    stopArmed?: boolean;
    /** Enter folds every step open or shut. */
    allOpen?: boolean;
    onagent: (id: string) => void;
  } = $props();

  const byPhase = $derived(phaseAgents(wf, agents));
  const pos = $derived(workflowPosition(wf));
  const agentCount = $derived([...byPhase.values()].reduce((n, l) => n + l.length, 0));
  const took = $derived(wf.started_at ? (wf.ended_at ?? now) - wf.started_at : undefined);
  const working = $derived(session.status?.state === "working");
  const waiting = $derived(session.status?.state === "waiting");
  let opened = $state<Record<string, boolean>>({});

  function isOpen(name: string, state: string): boolean {
    if (allOpen !== undefined) return allOpen;
    return opened[name] ?? (state === "running" || state === "stopped" || state === "failed");
  }

  function toggle(name: string, state: string) {
    const was = isOpen(name, state);
    allOpen = undefined;
    opened[name] = !was;
  }

  function square(a: AgentView): string {
    return a.state === "running" ? "run" : a.state === "failed" ? "fail" : a.state === "finished" ? "done" : "halted";
  }
</script>

<div class="detail">
  <div class="top">
    <div class="intro">
      <span class="caps accent"><Icon name="workflow" size={14} />Workflow</span>
      <h2 class="title">{wf.goal || "The workflow"}</h2>
      <p class="stats kdp-num">
        {#if took !== undefined}<strong>{duration(took)}</strong> {wf.state === "running" ? "running" : wf.state}{/if}
        {#if agentCount}<span><strong>{agentCount}</strong> {agentCount === 1 ? "agent" : "agents"}</span>{/if}
      </p>
      <p class="plan">
        {#if wf.plan_file}
          <button type="button" class="link" onclick={() => openFile(wf.plan_file!, "editor", session.info?.folder, undefined, toasts)}>
            <Icon name="file" size={14} />Plan · <span class="kdp-mono">{wf.plan_file}</span>
          </button>
        {/if}
        <span class="dim">Phase {pos.index + 1} of {pos.total} · {phaseName(pos.name)}</span>
      </p>
      {#if wf.state === "stopped" || wf.state === "failed"}
        <p class="state warn">{wf.state === "failed" ? "Failed" : "Stopped"}{wf.stopped_in ? " in " + phaseName(wf.stopped_in) : ""}{wf.state === "failed" ? " · checks failed" : ""}</p>
      {:else if wf.state === "finished"}
        <p class="state ok">Finished</p>
      {/if}
    </div>
    {#if wf.state === "running"}
      <!-- a slot of its own at the top right: the wider question it opens
           lies over the intro, never reflowing its lines -->
      <div class="stop">
        <StopButton label="Stop the workflow" question="Stop the workflow? Its agents and jobs stop too." bind:armed={stopArmed} onstop={() => send(session, { type: "stop", target: "workflow" }, toasts)} />
      </div>
    {/if}
  </div>

  <h3 class="kdp-caps">Steps</h3>
  <ol class="steps">
    {#each wf.phases as p (p.name)}
      {const list = $derived(byPhase.get(p.name) ?? [])}
      {const open = $derived(isOpen(p.name, p.state))}
      {const done = $derived(list.filter((a) => a.state === "finished").length)}
      {const stoppedN = $derived(list.filter((a) => a.state === "stopped").length)}
      {const failedN = $derived(list.filter((a) => a.state === "failed").length)}
      {const head = $derived(list.find((a) => a.state === "running") ?? list[list.length - 1])}
      <li class={["step", open && "open", p.state === "running" && "now"]}>
        <button type="button" class="srow" aria-expanded={open} onclick={() => toggle(p.name, p.state)}>
          <Mark state={p.state} moving={working} />
          <span class="sname">
            <span class="n">{phaseName(p.name)}</span>
            <span class="what">
              {#if head}{head.title} · {head.role}{head.state === "running" && head.activity ? " · " + head.activity : typeof p.result === "string" && p.result ? " · " + p.result : ""}{:else if typeof p.result === "string" && p.result}{p.result}{:else if p.state === "todo"}waits{:else if p.state === "skipped"}{p.name === "fix" ? "nothing to fix" : "skipped"}{:else if p.state === "running"}main · working on it{/if}
            </span>
          </span>
          {#if list.length}<span class="count kdp-num">{done}/{list.length}</span>{/if}
          <span class="time kdp-num">
            {#if p.took_ms !== undefined}{duration(p.took_ms)}{:else if p.state === "running" && p.started_at}{duration(now - p.started_at)}{:else}–{/if}
          </span>
          <Icon name={open ? "chevron-down" : "chevron-right"} size={14} />
        </button>
        {#if open}
          <div class="sbody kdp-unfold">
            {#if list.length}
              <div class="squares">
                <span class="sq-row" role="img" aria-label={`${done} of ${list.length} agents done`}>
                  {#each list as a (a.id)}<span class={["sq", square(a)]}></span>{/each}
                </span>
                <span>{done} of {list.length} {list.length === 1 ? "agent" : "agents"} done{stoppedN ? ` · ${stoppedN} stopped` : ""}{failedN ? ` · ${failedN} failed` : ""}{head?.state === "running" && head.activity ? " · " + head.activity : ""}</span>
              </div>
              <div class="table" role="table" aria-label={`Agents of ${phaseName(p.name)}`}>
                <div class="tr th" role="row">
                  <span role="columnheader">Agent</span><span role="columnheader" class="r">Tools</span><span role="columnheader" class="r">Time</span><span role="columnheader"><span class="kdp-sr">Actions</span></span>
                </div>
                {#each list as a (a.id)}
                  <div class="tr" role="row">
                    <span role="cell" class="who">
                      <Mark state={a.state} size={12} moving={working} />
                      <span class="kdp-chip role">{a.role}</span>
                      <button type="button" class="aname" onclick={() => onagent(a.id)}>{a.title}</button>
                    </span>
                    <span role="cell" class="r kdp-num">{Math.max(a.tool_calls ?? 0, a.steps.length)}</span>
                    <span role="cell" class="r kdp-num">{duration(Math.max(0, (a.ended_at ?? now) - a.started_at))}</span>
                    <span role="cell" class="act">
                      {#if a.state === "running" && a.background}
                        <StopButton
                          small
                          keyHint=""
                          question={`Stop ${a.title} (${a.role})?`}
                          onstop={() => stopTarget(session, a.id, toasts)}
                        />
                      {/if}
                    </span>
                  </div>
                  {#if a.state === "running" && (a.activity || a.words)}
                    <div class="tr sub" role="row"><span role="cell">{a.activity || a.words}</span></div>
                  {/if}
                {/each}
              </div>
            {/if}
            <p class="main">
              <strong>main</strong>
              {#if p.state === "running"}
                · {#if waiting}<span class="warn">waiting for your permission</span>{:else if list.some((a) => a.state === "running")}waiting on the {head?.role ?? "agents"}{:else}working on it{/if}
              {:else if p.state === "stopped" || p.state === "failed"}
                · stopped here
              {:else if typeof p.result === "string" && p.result}
                · {p.result}
              {:else if p.state === "done"}
                · done
              {:else}
                · not started
              {/if}
            </p>
          </div>
        {/if}
      </li>
    {/each}
  </ol>
  {#if wf.checks?.length}
    <h3 class="kdp-caps">Final checks</h3>
    <p class="checks kdp-mono">{wf.checks.join(" · ")}</p>
  {/if}
</div>

<style>
  .detail {
    display: flex;
    flex-direction: column;
    gap: 12px;
    max-width: 920px;
  }
  .top {
    position: relative;
    display: flex;
    align-items: flex-start;
    gap: 16px;
  }
  .intro {
    flex: 1;
    min-width: 0;
    display: flex;
    flex-direction: column;
    gap: 6px;
  }
  .top:has(.stop) .intro {
    padding-right: 220px; /* the Stop the workflow button's room */
  }
  .stop {
    position: absolute;
    top: 0;
    right: 0;
    z-index: 1;
    max-width: 100%;
    display: flex;
    justify-content: flex-end;
  }
  @container (max-width: 760px) {
    .top:has(.stop) .intro {
      padding-right: 0;
      padding-top: 40px;
    }
  }
  .caps {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    font: 600 11px/16px var(--p-ui);
    letter-spacing: 0.06em;
    text-transform: uppercase;
  }
  .accent {
    color: var(--p-accent);
  }
  .title {
    margin: 0;
    font: 600 20px/26px var(--p-display);
    color: var(--p-text);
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
  .plan {
    margin: 0;
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 4px 14px;
    font: 400 13px/18px var(--p-ui);
  }
  .link {
    border: 0;
    padding: 0;
    background: transparent;
    color: var(--p-cyan-text);
    display: inline-flex;
    align-items: center;
    gap: 4px;
    font: inherit;
  }
  .link:hover {
    text-decoration: underline;
  }
  .link .kdp-mono {
    font-size: 12.5px;
  }
  .dim {
    color: var(--p-text-2);
  }
  .small {
    margin: 0;
    font: 400 12px/16px var(--p-ui);
    color: var(--p-text-3);
  }
  .state {
    margin: 0;
    font: 500 13px/18px var(--p-ui);
  }
  .warn {
    color: var(--p-warn);
  }
  .ok {
    color: var(--p-ok);
  }
  .steps {
    list-style: none;
    margin: 0;
    padding: 0;
    border: 1px solid var(--p-line-soft);
    border-radius: 10px;
    background: var(--p-s1);
    overflow: hidden;
  }
  .step + .step {
    border-top: 1px solid var(--p-line-soft);
  }
  .step.open {
    background: var(--p-s2);
  }
  .srow {
    width: 100%;
    display: flex;
    align-items: center;
    gap: 12px;
    min-height: 56px;
    padding: 8px 16px;
    border: 0;
    background: transparent;
    text-align: left;
    color: var(--p-text-2);
  }
  .srow:hover {
    background: var(--p-s3);
  }
  .sname {
    flex: 1;
    min-width: 0;
    display: flex;
    flex-direction: column;
    gap: 1px;
  }
  .n {
    font: 600 14px/20px var(--p-ui);
    color: var(--p-text);
  }
  .what {
    font: 400 13px/18px var(--p-ui);
    color: var(--p-text-2);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .count {
    font: 500 13px/18px var(--p-ui);
    color: var(--p-text);
  }
  .time {
    min-width: 64px;
    text-align: right;
    font: 400 13px/18px var(--p-ui);
    color: var(--p-text-2);
  }
  .sbody {
    padding: 0 16px 14px 46px;
    display: flex;
    flex-direction: column;
    gap: 10px;
  }
  .squares {
    display: flex;
    align-items: center;
    gap: 10px;
    font: 400 13px/18px var(--p-ui);
    color: var(--p-text-2);
  }
  .sq-row {
    display: inline-flex;
    gap: 4px;
  }
  .sq {
    width: 12px;
    height: 12px;
    border-radius: 2px;
    border: 1.5px solid var(--p-text-3);
  }
  .sq.done {
    background: var(--p-text-3);
  }
  .sq.run {
    background: var(--p-warn);
    border-color: var(--p-warn);
  }
  .sq.fail {
    background: var(--p-bad);
    border-color: var(--p-bad);
  }
  /* stopped: the warn ■ the agent's own mark has (not "stop": that is the
     stop slot's class, placed at the top right) */
  .sq.halted {
    background: var(--p-warn);
    border-color: var(--p-warn);
  }
  .table {
    border: 1px solid var(--p-line-soft);
    border-radius: 8px;
    background: var(--p-bg);
    overflow: hidden;
  }
  .tr {
    display: grid;
    grid-template-columns: minmax(0, 2.4fr) minmax(56px, 0.6fr) minmax(64px, 0.6fr) auto;
    gap: 12px;
    align-items: center;
    min-height: 40px;
    padding: 4px 12px;
    font: 400 13px/18px var(--p-ui);
    color: var(--p-text);
  }
  .tr + .tr {
    border-top: 1px solid var(--p-line-soft);
  }
  .th {
    min-height: 32px;
    font: 600 11px/16px var(--p-ui);
    letter-spacing: 0.06em;
    text-transform: uppercase;
    color: var(--p-text-3);
  }
  .tr.sub {
    display: block;
    min-height: 0;
    padding: 6px 12px 8px 34px;
    color: var(--p-text-2);
    font-size: 12.5px;
    border-top: 0;
  }
  .r {
    text-align: right;
  }
  .who {
    display: flex;
    align-items: center;
    gap: 8px;
    min-width: 0;
  }
  .aname {
    border: 0;
    padding: 0;
    background: transparent;
    color: var(--p-text);
    font: 500 13px/18px var(--p-ui);
    white-space: nowrap;
  }
  .aname:hover {
    color: var(--p-cyan-text);
    text-decoration: underline;
  }
  .act {
    display: flex;
    justify-content: flex-end;
  }
  .main {
    margin: 0;
    font: 400 13px/18px var(--p-ui);
    color: var(--p-text-2);
  }
  .main strong {
    color: var(--p-text);
    font-weight: 600;
  }
  .checks {
    margin: 0;
    font-size: 12.5px;
    color: var(--p-text-2);
  }
</style>
