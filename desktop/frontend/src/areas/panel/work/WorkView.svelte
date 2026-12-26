<script lang="ts">
  // The work view (design spec 8a; WorkLinux and AgentsJobs boards): it
  // takes the conversation's and the right panel's place. A head with the
  // way back and how the work stands, the list (workflow, task list,
  // agents, jobs), the chosen one's detail, an inspector for a job an agent
  // started, and the keys: ↑↓ choose · Enter folds the phases · S stops ·
  // C copies · Esc back.
  import "../panel.css";
  import Icon from "../Icon.svelte";
  import Mark from "../Mark.svelte";
  import ToastStack from "../ToastStack.svelte";
  import AgentDetail from "./AgentDetail.svelte";
  import BenchDetail from "./BenchDetail.svelte";
  import JobDetail from "./JobDetail.svelte";
  import WorkflowDetail from "./WorkflowDetail.svelte";
  import Wordmark from "../../../lib/ui/Wordmark.svelte";
  import { runCommand } from "../lib/commands";
  import { ago, duration, phaseName, plural, stepDuration } from "../lib/format";
  import { getBackend, navigate, Toasts } from "../lib/host.svelte";
  import { useHidden, useNow } from "../lib/live.svelte";
  import { jobAddress, jobName, jobState, readWork, workflowPosition, workMoves, type AgentView, type JobView } from "../lib/work";
  import type { Session } from "../../../lib/session/store.svelte";

  let { session, select }: { session: Session; /** The item to show first (job1, run2, the workflow's id, "tasks"). */ select?: string } = $props();

  const toasts = new Toasts();
  const vis = useHidden();
  const work = $derived(readWork(session.t.items));
  const working = $derived(session.status?.state === "working");
  // The bench (/bench) runs beside the conversation: the last one stays listed.
  const bench = $derived(session.t.state.desktop?.bench);
  const benchRuns = $derived(!!bench && !bench.ended_at);
  const clock = useNow(() => {
    void session.t.state.status;
    return working || workMoves(work) || benchRuns;
  });
  const now = $derived(clock.now);

  interface Row {
    id: string;
    kind: "workflow" | "tasks" | "agent" | "job" | "bench";
    section: string;
  }
  const rows = $derived.by(() => {
    const out: Row[] = [];
    if (work.workflow) out.push({ id: work.workflow.id, kind: "workflow", section: "Workflow" });
    if (work.todos.length) out.push({ id: "tasks", kind: "tasks", section: "Tasks" });
    for (const a of work.agents) out.push({ id: a.id, kind: "agent", section: "Agents" });
    // Ended jobs go under JUST ENDED, after the running ones (the board).
    for (const j of work.jobs) out.push({ id: j.id, kind: "job", section: jobState(j) === "running" ? "Jobs" : "Just ended" });
    if (bench) out.push({ id: "bench", kind: "bench", section: "Bench" });
    return out;
  });

  let chosen = $state<string | undefined>();
  $effect(() => {
    if (select) chosen = select;
  });
  const current = $derived(rows.find((r) => r.id === chosen) ?? rows[0]);
  const agent = $derived(current?.kind === "agent" ? work.agents.find((a) => a.id === current.id) : undefined);
  const job = $derived(current?.kind === "job" ? work.jobs.find((j) => j.id === current.id) : undefined);

  // The jobs an agent started ("Started background job: job 2" in its steps) go in the inspector.
  function jobsOf(a: AgentView): JobView[] {
    const ids = new Set<string>();
    for (const s of a.steps) {
      const said = `${s.fields.display ?? ""} ${typeof s.fields.result === "string" ? s.fields.result.slice(0, 200) : ""}`;
      for (const m of said.matchAll(/\bjob (\d+)\b/g)) ids.add("job" + m[1]);
    }
    return work.jobs.filter((j) => ids.has(j.id));
  }
  function starterOf(j: JobView): string | undefined {
    return work.agents.find((a) => jobsOf(a).some((x) => x.id === j.id))?.title;
  }
  const inspected = $derived(agent ? (jobsOf(agent).find((j) => jobState(j) === "running") ?? jobsOf(agent)[0]) : undefined);

  // How the work stands, every listed item counted: the task list (running
  // while it has items to do, finished once all are) and the bench too.
  const summary = $derived.by(() => {
    let running = work.running,
      finished = work.finished,
      stopped = work.stopped,
      failed = work.failed;
    if (work.todos.length) {
      if (work.todos.every((t) => t.status === "completed" || t.status === "cancelled")) finished++;
      else running++;
    }
    if (bench) {
      if (benchRuns) running++;
      else if (bench.stopped) stopped++;
      else if (/^failed/i.test(bench.outcome ?? "")) failed++;
      else finished++;
    }
    return [running ? `${running} running` : "", finished ? `${finished} finished` : "", stopped ? `${stopped} stopped` : "", failed ? `${failed} failed` : ""]
      .filter(Boolean)
      .join(" · ");
  });
  const anyBackground = $derived(work.jobs.some((j) => jobState(j) === "running") || work.agents.some((a) => a.state === "running" && a.background));

  let stopArmed = $state(false);
  // What S can stop: a running workflow (its turn), a background agent at work, a running job.
  const stoppable = $derived(
    (current?.kind === "workflow" && work.workflow?.state === "running") ||
      (agent?.state === "running" && !!agent.background) ||
      (!!job && jobState(job) === "running") ||
      (current?.kind === "bench" && benchRuns),
  );
  let allOpen = $state<boolean | undefined>(undefined);
  let stopAllArmed = $state(false);
  let agentDetail: AgentDetail | undefined = $state();
  let jobDetail: JobDetail | undefined = $state();
  let benchDetail: BenchDetail | undefined = $state();
  let listEl: HTMLElement | undefined = $state();

  function choose(id: string) {
    chosen = id;
    stopArmed = false;
  }

  function move(d: number) {
    if (!rows.length) return;
    const i = Math.max(0, rows.findIndex((r) => r.id === current?.id));
    choose(rows[(i + d + rows.length) % rows.length].id);
    // The focus follows the choice (its ring is where ↑↓ put it).
    queueMicrotask(() => {
      const el = listEl?.querySelector<HTMLElement>('[aria-selected="true"]');
      el?.scrollIntoView({ block: "nearest" });
      if (listEl?.contains(document.activeElement) || document.activeElement === rootEl) el?.focus({ preventScroll: true });
    });
  }

  function keys(e: KeyboardEvent) {
    const t = e.target as HTMLElement;
    if (t.closest("input, textarea, [contenteditable]") || e.ctrlKey || e.altKey || e.metaKey) return;
    switch (e.key) {
      case "ArrowDown":
        move(1);
        break;
      case "ArrowUp":
        move(-1);
        break;
      case "Enter":
        // On the list's item (where the focus is) Enter folds the phases
        // rather than choosing the item again; another button keeps it.
        if (current?.kind !== "workflow" || (t.closest("button, a") && !t.closest('[role="option"]'))) return;
        allOpen = !(allOpen ?? false);
        break;
      case "s":
      case "S":
        if (stopArmed || !stoppable) return; // the confirm's own buttons take it from here
        stopArmed = true;
        break;
      case "c":
      case "C":
        if (agent) agentDetail?.copyReport();
        else if (job) jobDetail?.copyOutput();
        else if (current?.kind === "bench") benchDetail?.copyFolder();
        break;
      case "Escape":
        if (stopArmed) stopArmed = false;
        else navigate("conversation");
        break;
      default:
        return;
    }
    e.preventDefault();
  }

  function stopAll() {
    stopAllArmed = false;
    void runCommand(session, "jobs", "stop all", toasts);
  }

  // The work view in a window of its own (spec 8a); a window opened so has
  // no such button again.
  const ownWindow = typeof location !== "undefined" && new URLSearchParams(location.search).get("view") === "work";
  async function popOut() {
    try {
      await (await getBackend()).window(`work:${session.id}`);
    } catch (e) {
      toasts.show({ title: "Could not open another window", body: String(e), level: "error" });
    }
  }

  const sections = $derived([...new Set(rows.map((r) => r.section))]);

  // The view takes the keys when it opens: the chosen item has the focus.
  // It takes them back when the focused button went with what it stopped.
  // The view gives that focus itself, so it draws no ring (the selection's
  // fill and pill mark the item); ↑↓ and Tab show it as they move it.
  let rootEl: HTMLElement | undefined = $state();
  const quietly = { preventScroll: true, focusVisible: false } as FocusOptions;
  $effect(() => {
    const el = listEl?.querySelector<HTMLElement>('[aria-selected="true"]') ?? rootEl;
    el?.focus(quietly);
  });
  $effect(() => {
    void stoppable;
    queueMicrotask(() => {
      if (document.activeElement === document.body) (listEl?.querySelector<HTMLElement>('[aria-selected="true"]') ?? rootEl)?.focus(quietly);
    });
  });
</script>

<!-- svelte-ignore a11y_no_noninteractive_element_interactions -->
<div class={["kdp", "wv", vis.hidden && "kdp-paused"]} role="region" aria-label="Work" tabindex="-1" bind:this={rootEl} onkeydown={keys}>
  <header class="head">
    <button type="button" class="back" onclick={() => navigate("conversation")}><Icon name="chevron-left" size={16} />Conversation<kbd>Esc</kbd></button>
    <span class="sep" aria-hidden="true"></span>
    <!-- The rail's pixel wordmark at 60 wide; its working light runs while anything works. -->
    <span class="mark"><Wordmark height={12} word={false} working={working || work.running > 0 || benchRuns} /></span>
    <h1 class="title">Work</h1>
    <span class="summary">{rows.length ? summary : "nothing yet"}</span>
    <span class="grow"></span>
    {#if anyBackground}
      {#if stopAllArmed}
        <span class="confirm kdp-pop" role="group" aria-label="Stop every background job and agent?">
          <span>Stop every background job and agent?</span>
          <button type="button" class="kdp-btn danger-solid small" onclick={stopAll}>Stop all</button>
          <button type="button" class="kdp-btn ghost small" onclick={() => (stopAllArmed = false)}>Keep them</button>
        </span>
      {:else}
        <button type="button" class="kdp-btn danger" onclick={() => (stopAllArmed = true)}><Icon name="stop" size={14} />Stop all</button>
      {/if}
    {/if}
    {#if !ownWindow}
      <!-- while Stop all asks, its question has the room: this one keeps its icon -->
      <button type="button" class={["kdp-btn", "ghost", { iconly: stopAllArmed }]} aria-label={stopAllArmed ? "Open in its own window" : undefined} title={stopAllArmed ? "Open in its own window" : undefined} onclick={popOut}
        ><Icon name="window" size={16} />{#if !stopAllArmed}Open in its own window{/if}</button>
    {/if}
  </header>

  <div class="body">
    <nav class="list kdp-scroll" aria-label="Work items" bind:this={listEl}>
      {#if !rows.length}
        <p class="empty">Nothing is running. A workflow, a task list, agents and background jobs show here.</p>
      {/if}
      {#each sections as sec (sec)}
        <h2 class="kdp-caps sec">{sec}</h2>
        <div role="listbox" aria-label={sec} tabindex="-1">
          {#each rows.filter((r) => r.section === sec) as r (r.id)}
            {const sel = $derived(r.id === current?.id)}
            <button type="button" role="option" aria-selected={sel} class={["item", sel && "sel"]} onclick={() => choose(r.id)}>
              {#if sel}<span class="kdp-pill" aria-hidden="true"></span>{/if}
              {#if r.kind === "workflow" && work.workflow}
                {const wf = $derived(work.workflow!)}
                {const pos = $derived(workflowPosition(wf))}
                <span class="l1">
                  <Icon name="workflow" size={14} class="accent" />
                  <span class="name">{wf.goal || "Workflow"}</span>
                  <span class="t kdp-num">{wf.started_at ? duration((wf.ended_at ?? now) - wf.started_at) : ""}</span>
                </span>
                <span class="l2">
                  <span class="marks" aria-hidden="true">
                    {#each wf.phases as p (p.name)}<Mark state={p.state} size={11} moving={false} />{/each}
                  </span>
                  {phaseName(pos.name)} · {pos.index + 1} of {pos.total}
                </span>
              {:else if r.kind === "tasks"}
                {const done = $derived(work.todos.filter((t) => t.status === "completed").length)}
                <span class="l1">
                  <Icon name="tasks" size={14} class="accent" />
                  <span class="name">Task list</span>
                  <span class="t kdp-num">{done}/{work.todos.length}</span>
                </span>
                <!-- the 10-cell progress (design spec 8a), filled as far as the list is done -->
                {const filled = $derived(work.todos.length ? Math.round((done / work.todos.length) * 10) : 0)}
                <span class="l2 cells" role="img" aria-label={`${done} of ${work.todos.length} done`}>
                  {#each { length: 10 } as _, i (i)}<span class={["cell", i < filled ? "completed" : "pending"]}></span>{/each}
                </span>
              {:else if r.kind === "agent"}
                {const a = $derived(work.agents.find((x) => x.id === r.id)!)}
                <span class="l1">
                  <Mark state={a.state} size={14} moving={working || a.background} />
                  <span class="name">{a.title} · {a.role}</span>
                  {#if a.background}<span class="bg">bg</span>{/if}
                  <span class="t kdp-num">{duration((a.ended_at ?? now) - a.started_at)}</span>
                </span>
                <span class="l2">{a.state === "running" ? a.activity || a.task || "working" : a.state === "finished" ? "reported" : a.state}</span>
              {:else if r.kind === "bench" && bench}
                <span class={["l1", !benchRuns && "ended"]}>
                  <Mark state={benchRuns ? "running" : bench.stopped ? "stopped" : "finished"} size={14} moving={benchRuns} />
                  <span class="name">{bench.name}</span>
                  <span class="t kdp-num">{duration((bench.ended_at ?? now) - bench.started_at)}</span>
                </span>
                <span class="l2">{benchRuns ? [bench.category, bench.doing].filter(Boolean).join(" · ") || "starting" : bench.outcome || "ended"}</span>
              {:else}
                {const j = $derived(work.jobs.find((x) => x.id === r.id)!)}
                {const st = $derived(jobState(j))}
                <span class={["l1", st !== "running" && "ended"]}>
                  {#if st === "running"}<Icon name="job" size={14} class="warnc" />{:else}<Mark state={st} size={14} />{/if}
                  <span class="name">{jobName(j)}</span>
                  <span class="cmdh kdp-mono">{j.command || j.label}</span>
                  <!-- how long it ran (runs), as its detail says it -->
                  <span class="t kdp-num">{stepDuration(Math.max(0, (j.ended_at ?? now) - j.started_at))}</span>
                </span>
                <span class="l2">
                  {#if st === "running"}{starterOf(j) ? "started by " + starterOf(j) : jobAddress(j) ? "serving " + jobAddress(j) : j.label !== j.command ? j.label : "running"}{:else}<span class={st === "failed" ? "bad" : ""}>{st === "stopped" ? "stopped" : j.exit_code !== undefined ? "exit " + j.exit_code : st}</span>{j.ended_at ? " · ended " + ago(Math.min(j.ended_at, now), now) : ""}{/if}
                </span>
              {/if}
            </button>
          {/each}
        </div>
      {/each}
    </nav>

    <main class="detail kdp-scroll" aria-label="Detail">
      {#if current?.kind === "workflow" && work.workflow}
        <WorkflowDetail {session} wf={work.workflow} agents={work.agents} {now} {toasts} bind:stopArmed bind:allOpen onagent={choose} />
      {:else if agent}
        <AgentDetail bind:this={agentDetail} {session} {agent} {now} {toasts} bind:stopArmed />
      {:else if job}
        <JobDetail bind:this={jobDetail} {session} {job} {now} {toasts} startedBy={starterOf(job)} bind:stopArmed />
      {:else if current?.kind === "bench" && bench}
        <BenchDetail bind:this={benchDetail} {session} {bench} {now} {toasts} bind:stopArmed />
      {:else if current?.kind === "tasks"}
        <div class="tasks">
          <span class="caps"><Icon name="tasks" size={14} />Task list</span>
          <h2 class="dtitle">{work.todos.filter((t) => t.status === "completed").length} of {plural(work.todos.length, "task")} done</h2>
          <ol>
            {#each work.todos as t, i (i)}
              <li class={t.status}>
                <Mark state={t.status === "completed" ? "done" : t.status === "in_progress" ? "doing" : t.status === "cancelled" ? "skipped" : "todo"} moving={working} />
                <span class="tt">{t.text}</span>
                <span class="kdp-meta">{t.took !== undefined ? duration(t.took) : t.status === "in_progress" && t.started_at ? duration(now - t.started_at) : ""}</span>
              </li>
            {/each}
          </ol>
        </div>
      {/if}
    </main>

    {#if agent && inspected}
      <aside class="insp kdp-scroll" aria-label="Inspector">
        <JobDetail {session} job={inspected} {now} {toasts} startedBy={agent.title} inspector />
      </aside>
    {/if}
  </div>

  <footer class="keys" aria-label="Keys">
    <span><kbd>↑↓</kbd> choose</span>
    <span><kbd>Enter</kbd> folds the phases</span>
    <span><kbd>S</kbd> stops</span>
    <span><kbd>C</kbd> copies</span>
    <span><kbd>Esc</kbd> back</span>
  </footer>
  <ToastStack {toasts} />
</div>

<style>
  .wv {
    container-type: inline-size;
    position: relative;
    height: 100%;
    min-height: 0;
    display: flex;
    flex-direction: column;
    background: var(--p-bg);
  }
  .wv:focus {
    outline: none;
  }
  .head {
    height: 56px;
    flex: none;
    display: flex;
    align-items: center;
    gap: 12px;
    padding: 0 16px 0 12px;
    border-bottom: 1px solid var(--p-line-soft);
    min-width: 0;
  }
  .back {
    height: 32px;
    padding: 0 8px;
    border: 0;
    border-radius: 8px;
    background: transparent;
    color: var(--p-text);
    font: 500 13px/1 var(--p-ui);
    display: inline-flex;
    align-items: center;
    gap: 6px;
    white-space: nowrap;
  }
  .back:hover {
    background: var(--p-s3);
  }
  .sep {
    width: 1px;
    height: 20px;
    background: var(--p-line-soft);
  }
  .mark {
    display: inline-flex;
    flex: none;
  }
  .title {
    margin: 0;
    font: 600 20px/26px var(--p-display);
    color: var(--p-text);
  }
  .summary {
    font: 400 13px/18px var(--p-ui);
    color: var(--p-text-2);
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
    min-width: 0;
  }
  .grow {
    flex: 1;
  }
  .iconly {
    padding: 0 8px;
  }
  .confirm {
    flex: none;
    white-space: nowrap;
    display: inline-flex;
    align-items: center;
    gap: 8px;
    padding: 4px 4px 4px 12px;
    border-radius: 8px;
    background: var(--p-warn-bg);
    color: var(--p-warn);
    font: 600 13px/18px var(--p-ui);
  }
  .body {
    flex: 1;
    min-height: 0;
    display: flex;
  }
  .list {
    width: 280px;
    flex: none;
    background: var(--p-s1);
    border-right: 1px solid var(--p-line-soft);
    padding: 12px 8px;
    display: flex;
    flex-direction: column;
    gap: 2px;
  }
  .sec {
    padding: 8px 8px 6px;
  }
  .sec:first-child {
    padding-top: 0;
  }
  [role="listbox"] {
    display: flex;
    flex-direction: column;
    gap: 2px;
  }
  .item {
    position: relative;
    display: flex;
    flex-direction: column;
    gap: 3px;
    min-height: 52px;
    padding: 7px 10px 7px 14px;
    border: 1px solid transparent;
    border-radius: 8px;
    background: transparent;
    text-align: left;
    color: var(--p-text-2);
    width: 100%;
  }
  .item:hover {
    background: var(--p-s3);
  }
  .item.sel {
    background: var(--p-sel);
  }
  /* the ring inside the row: rows stand 2 px apart */
  .item:focus-visible {
    outline-offset: -2px;
  }
  .l1,
  .l2 {
    display: flex;
    align-items: center;
    gap: 8px;
    min-width: 0;
    font: 400 12.5px/17px var(--p-ui);
  }
  .l1 {
    font-size: 13px;
    color: var(--p-text);
  }
  .l1.ended {
    color: var(--p-text-2);
  }
  .l2 {
    padding-left: 22px;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
    display: block;
  }
  .name {
    font-weight: 600;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
    min-width: 0;
  }
  .cmdh {
    flex: 1;
    min-width: 0;
    font-size: 12px;
    color: var(--p-text-2);
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  /* the AgentsJobs board's "bg" chip */
  .bg {
    flex: none;
    height: 16px;
    padding: 0 5px;
    border-radius: 4px;
    background: var(--p-s3);
    color: var(--p-text-2);
    font: 600 11px/16px var(--p-ui);
  }
  .t {
    margin-left: auto;
    font-size: 12px;
    color: var(--p-text-3);
    flex: none;
  }
  .item :global(.accent) {
    color: var(--p-accent);
  }
  .item :global(.warnc) {
    color: var(--p-warn);
  }
  .bad {
    color: var(--p-bad);
  }
  .marks {
    display: inline-flex;
    gap: 3px;
    vertical-align: -2px;
    margin-right: 6px;
  }
  .cells {
    display: flex;
    gap: 3px;
    padding-top: 2px;
  }
  .cell {
    width: 14px;
    height: 5px;
    border-radius: 1px;
    background: var(--p-track);
  }
  .cell.completed {
    background: var(--p-ok);
  }
  .cell.in_progress {
    background: var(--p-cyan);
  }
  .empty {
    margin: 8px;
    font: 400 13px/20px var(--p-ui);
    color: var(--p-text-3);
  }
  .detail {
    flex: 1;
    min-width: 0;
    padding: 20px 32px 32px;
  }
  .insp {
    width: 380px;
    flex: none;
    border-left: 1px solid var(--p-line-soft);
    padding: 20px;
  }
  .tasks {
    display: flex;
    flex-direction: column;
    gap: 10px;
    max-width: 720px;
  }
  .caps {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    font: 600 11px/16px var(--p-ui);
    letter-spacing: 0.06em;
    text-transform: uppercase;
    color: var(--p-accent);
  }
  .dtitle {
    margin: 0;
    font: 600 20px/26px var(--p-display);
  }
  .tasks ol {
    list-style: none;
    margin: 0;
    padding: 0;
  }
  .tasks li {
    display: flex;
    align-items: center;
    gap: 10px;
    min-height: 36px;
    font: 400 14px/20px var(--p-ui);
    color: var(--p-text-2);
    border-bottom: 1px solid var(--p-line-soft);
  }
  .tasks li.in_progress {
    color: var(--p-text);
  }
  .tt {
    flex: 1;
  }
  .keys {
    height: 28px;
    flex: none;
    display: flex;
    align-items: center;
    gap: 16px;
    padding: 0 16px;
    border-top: 1px solid var(--p-line-soft);
    font: 400 12px/1 var(--p-ui);
    color: var(--p-text-3);
    overflow: hidden;
    white-space: nowrap;
  }
  .keys span {
    display: inline-flex;
    align-items: center;
    gap: 6px;
  }
  @container (max-width: 1100px) {
    .insp {
      display: none;
    }
  }
  @container (max-width: 760px) {
    .body {
      flex-direction: column;
    }
    .list {
      width: auto;
      max-height: 40%;
      border-right: 0;
      border-bottom: 1px solid var(--p-line-soft);
    }
    .detail {
      padding: 16px;
    }
  }
</style>
