<script lang="ts">
  // The right panel's Work tab (design spec 5f): GOAL, CHECKLIST (the locked
  // checklist of a big task), WORKFLOW, TASKS and RUNNING, from the
  // session's items and its desktop part; empty, one line says what shows
  // here.
  import ChecklistSection from "./ChecklistSection.svelte";
  import GoalSection from "./GoalSection.svelte";
  import RunningSection from "./RunningSection.svelte";
  import Mark from "../Mark.svelte";
  import { duration, phaseName, plural } from "../lib/format";
  import { navigate, type Toasts } from "../lib/host.svelte";
  import { useNow, wakeAt } from "../lib/live.svelte";
  import { justEnded, phaseAgents, readWork, workMoves, type AgentView } from "../lib/work";
  import type { Session } from "../../../lib/session/store.svelte";

  let { session, toasts }: { session: Session; toasts: Toasts } = $props();

  const work = $derived(readWork(session.t.items));
  const goal = $derived(session.t.state.desktop?.goal);
  const checklist = $derived(session.t.state.desktop?.checklist);
  const working = $derived(session.status?.state === "working");
  const waiting = $derived(session.status?.state === "waiting");
  // The bench (/bench) runs beside the conversation: RUNNING lists it.
  const bench = $derived(session.t.state.desktop?.bench);
  const benchRuns = $derived(!!bench && !bench.ended_at);
  const clock = useNow(() => {
    void session.t.state.status; // a state frame sets the clock too
    return working || workMoves(work) || benchRuns;
  });
  const now = $derived(clock.now);

  const runningJobs = $derived(work.jobs.filter((j) => !j.ended_at && (j.state === "running" || !j.state)));
  // every agent at work (the status bar counts them all); a background one
  // can be stopped from here
  const runningAgents = $derived(work.agents.filter((a) => a.state === "running"));
  // the agent a permission card waits on ("for the explorer")
  const asking = $derived(session.prompt?.kind === "permission" ? String((session.prompt.fields as { sub?: string }).sub ?? "") : "");
  const ended = $derived([...justEnded(work.jobs, now), ...justEnded(work.agents.filter((a) => a.background), now)]);

  // A row leaves JUST ENDED 8 s after it ended, even when nothing else moves.
  $effect(() => wakeAt(ended.map((x) => (x.ended_at ?? 0) + 8000), () => clock.touch()));

  const wf = $derived(work.workflow);
  const byPhase = $derived(wf ? phaseAgents(wf, work.agents) : new Map<string, AgentView[]>());
  const wfTime = $derived(wf?.started_at ? duration((wf.ended_at ?? now) - wf.started_at) : "");
  const wfAgents = $derived(wf ? [...byPhase.values()].reduce((n, l) => n + l.length, 0) : 0);
  const currentPhase = $derived(wf?.phases.find((p) => p.state === "running" || p.state === "stopped" || p.state === "failed"));
  const workflowLine = $derived(currentPhase ? `${phaseName(currentPhase.name)} · ${currentPhase.state}` : wf ? wf.state : undefined);

  const todosDone = $derived(work.todos.filter((t) => t.status === "completed").length);
  const todosTime = $derived(
    work.todos.reduce((s, t) => s + (t.took ?? (t.status === "in_progress" && t.started_at ? now - t.started_at : 0)), 0),
  );

  const nothing = $derived(!goal && !checklist && !wf && !work.todos.length && !runningJobs.length && !runningAgents.length && !ended.length && !benchRuns);
</script>

{#if goal}
  <GoalSection {session} {goal} {toasts} {now} workflowLine={wf ? workflowLine : undefined} />
{/if}

{#if checklist}
  <ChecklistSection {session} list={checklist} {toasts} />
{/if}

{#if wf}
  <section class="wf kdp-unfold" aria-labelledby="kdp-wf-h">
    <div class="kdp-head">
      <h2 class="kdp-caps" id="kdp-wf-h">Workflow</h2>
      <span class="kdp-meta">{wfTime}{wfAgents ? " · " + plural(wfAgents, "agent") : ""}</span>
    </div>
    {#if wf.goal}
      <button type="button" class="wf-goal" onclick={() => navigate("work", { item: wf.id })}>{wf.goal}</button>
    {/if}
    <ol class="phases">
      {#each wf.phases as p (p.name)}
        {const agents = $derived(byPhase.get(p.name) ?? [])}
        <li>
          <button type="button" class="phase" onclick={() => navigate("work", { item: wf.id })}>
            <Mark state={p.state} moving={working} />
            <span class={["pname", p.state === "running" && "now"]}>{phaseName(p.name)}</span>
            <span class="kdp-meta">
              {#if p.took_ms !== undefined}{duration(p.took_ms)}{:else if p.state === "running" && p.started_at}{duration(now - p.started_at)}{:else if p.state === "todo"}waits{:else if p.state === "skipped"}skipped{/if}
            </span>
          </button>
          {#if p.state === "running"}
            {#each agents.filter((a) => a.state === "running") as a (a.id)}
              <div class="sub">
                <span class="kdp-chip role">{a.role}</span>
                <span class="kdp-num">{a.tool_calls ? plural(a.tool_calls, "tool") + " · " : ""}{duration(now - a.started_at)}</span>
              </div>
              {#if a.activity}<div class="sub dim">{a.activity}</div>{/if}
            {:else}
              <div class="sub dim">
                {#if waiting || session.prompt}<span class="warn">waiting for your {session.prompt?.kind === "permission" ? "permission" : "answer"}</span>{:else}main · working on it{/if}
              </div>
            {/each}
          {/if}
        </li>
      {/each}
    </ol>
    {#if wf.state !== "running"}
      <p class={["wf-end", wf.state]}>
        {wf.state === "finished" ? "Finished" : wf.state === "failed" ? "Failed" : "Stopped"}{wf.stopped_in ? " in " + phaseName(wf.stopped_in) : ""}{wf.state === "failed" ? " · checks failed" : ""}
      </p>
    {/if}
  </section>
{/if}

{#if work.todos.length}
  <section class="tasks kdp-unfold" aria-labelledby="kdp-tasks-h">
    <div class="kdp-head">
      <h2 class="kdp-caps" id="kdp-tasks-h">Tasks</h2>
      <span class="kdp-meta">{todosDone} of {work.todos.length}{todosTime ? " · " + duration(todosTime) : ""}</span>
    </div>
    <div class="kdp-bar" role="progressbar" aria-label="Tasks done" aria-valuemin="0" aria-valuemax={work.todos.length} aria-valuenow={todosDone}>
      <span style:transform={`scaleX(${todosDone / work.todos.length})`}></span>
    </div>
    <ol class="todos">
      {#each work.todos as t, i (i)}
        <li class={t.status}>
          <Mark state={t.status === "completed" ? "done" : t.status === "in_progress" ? "doing" : t.status === "cancelled" ? "skipped" : "todo"} moving={working} />
          <span class="ttext">{t.text}</span>
          <span class="kdp-meta">
            {#if t.took !== undefined}{duration(t.took)}{:else if t.status === "in_progress" && t.started_at}{duration(now - t.started_at)}{/if}
          </span>
        </li>
      {/each}
    </ol>
  </section>
{/if}

{#if runningJobs.length || runningAgents.length || ended.length || benchRuns}
  <RunningSection {session} jobs={runningJobs} agents={runningAgents} {ended} {now} {toasts} {asking} bench={benchRuns ? bench : undefined} />
{/if}

{#if nothing}
  <p class="empty">Nothing is running. A workflow, a task list, agents and background jobs show here.</p>
{/if}

<style>
  section {
    display: flex;
    flex-direction: column;
    gap: 8px;
  }
  .wf-goal {
    border: 0;
    padding: 0 2px;
    background: transparent;
    text-align: left;
    font: 500 13px/18px var(--p-ui);
    color: var(--p-text);
  }
  .wf-goal:hover {
    color: var(--p-cyan-text);
  }
  .phases,
  .todos {
    list-style: none;
    margin: 0;
    padding: 0;
    display: flex;
    flex-direction: column;
  }
  .phase {
    width: 100%;
    display: flex;
    align-items: center;
    gap: 8px;
    min-height: 28px;
    padding: 0 6px;
    margin: 0 -6px;
    width: calc(100% + 12px);
    border: 0;
    border-radius: 7px;
    background: transparent;
    text-align: left;
    font: 400 13px/18px var(--p-ui);
    color: var(--p-text-2);
  }
  .phase:hover {
    background: var(--p-s3);
  }
  .pname {
    flex: 1;
    min-width: 0;
  }
  .pname.now {
    color: var(--p-text);
    font-weight: 600;
  }
  .sub {
    display: flex;
    align-items: center;
    gap: 8px;
    padding: 2px 0 2px 22px;
    font: 400 12.5px/18px var(--p-ui);
    color: var(--p-text);
  }
  .sub.dim {
    color: var(--p-text-2);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    display: block;
  }
  .warn {
    color: var(--p-warn);
  }
  .wf-end {
    margin: 0;
    font: 500 12.5px/18px var(--p-ui);
    color: var(--p-text-2);
  }
  .wf-end.failed,
  .wf-end.stopped {
    color: var(--p-warn);
  }
  .wf-end.finished {
    color: var(--p-ok);
  }
  .todos li {
    display: flex;
    align-items: center;
    gap: 8px;
    min-height: 30px;
    font: 400 13px/18px var(--p-ui);
    color: var(--p-text-2);
  }
  .todos li.in_progress {
    color: var(--p-text);
  }
  .todos li.cancelled .ttext {
    text-decoration: line-through;
  }
  .ttext {
    flex: 1;
    min-width: 0;
  }
  .empty {
    margin: 0;
    font: 400 13px/20px var(--p-ui);
    color: var(--p-text-3);
  }
</style>
