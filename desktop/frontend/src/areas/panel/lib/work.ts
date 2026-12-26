// The session's work as the panel and the work view show it, read from its
// transcript: the newest workflow, the task list, the agents (each with its
// steps: the tool calls under it) and the background jobs. Plain data, so
// the tests read it without a window.

import type { AgentFields, Item, JobFields, ToolCallFields, WorkflowFields } from "../../../lib/contract";

export type TodoStatus = "pending" | "in_progress" | "completed" | "cancelled";
export interface Todo {
  text: string;
  status: TodoStatus;
  started_at?: number;
  /** How long a finished task took, when the next one's start says it. */
  took?: number;
}

export interface WorkflowView extends WorkflowFields {
  id: string;
  goal?: string;
  phase?: string;
  started_at?: number;
  ended_at?: number;
  plan_file?: string;
  stopped_in?: string;
  checks?: string[];
}

export interface AgentView extends AgentFields {
  id: string;
  steps: Item<"tool_call">[];
}

export interface JobView extends JobFields {
  id: string;
}

export type WorkKind = "workflow" | "tasks" | "agent" | "job";

export interface WorkModel {
  workflow?: WorkflowView;
  todos: Todo[];
  agents: AgentView[];
  jobs: JobView[];
  /** Background jobs and agents running now. */
  running: number;
  finished: number;
  stopped: number;
  failed: number;
}

/** Reads the work out of the transcript's items. */
export function readWork(items: Item[]): WorkModel {
  let workflow: WorkflowView | undefined;
  let todo: Item<"todo"> | undefined;
  const agents = new Map<string, AgentView>();
  const jobs: JobView[] = [];
  const steps = new Map<string, Item<"tool_call">[]>();
  for (const it of items) {
    switch (it.kind) {
      case "workflow":
        workflow = { ...(it.fields as WorkflowFields), id: it.id } as WorkflowView;
        break;
      case "todo":
        todo = it as Item<"todo">;
        break;
      case "agent": {
        const f = it.fields as AgentFields;
        agents.set(it.id, { ...f, task: agentTask(f.task), id: it.id, steps: [] });
        break;
      }
      case "job":
        jobs.push({ ...(it.fields as JobFields), id: it.id });
        break;
      case "tool_call":
        if (it.parent) {
          let list = steps.get(it.parent);
          if (!list) steps.set(it.parent, (list = []));
          list.push(it as Item<"tool_call">);
        }
        break;
    }
  }
  for (const [id, list] of steps) {
    const a = agents.get(id);
    if (a) a.steps = list;
  }
  const agentList = [...agents.values()].sort(byRunningThenNewest);
  jobs.sort(byRunningThenNewest);
  const todos = readTodos(todo);
  const all = [...agentList.map((a) => a.state), ...jobs.map(jobState)];
  return {
    workflow,
    todos,
    agents: agentList,
    jobs,
    running: all.filter((s) => s === "running").length + (workflow?.state === "running" ? 1 : 0),
    finished: all.filter((s) => s === "finished").length + (workflow?.state === "finished" ? 1 : 0),
    stopped: all.filter((s) => s === "stopped").length + (workflow?.state === "stopped" ? 1 : 0),
    failed: all.filter((s) => s === "failed").length + (workflow?.state === "failed" ? 1 : 0),
  };
}

function readTodos(todo: Item<"todo"> | undefined): Todo[] {
  const list = (todo?.fields.items ?? []).map((t) => ({ ...t }) as Todo);
  for (let i = 0; i < list.length; i++) {
    const t = list[i];
    if (t.status !== "completed" || !t.started_at) continue;
    const next = list.slice(i + 1).find((n) => n.started_at)?.started_at;
    if (next && next >= t.started_at) t.took = next - t.started_at;
  }
  return list;
}

function byRunningThenNewest(a: { state: string; started_at: number }, b: { state: string; started_at: number }): number {
  const ra = a.state === "running" ? 0 : 1;
  const rb = b.state === "running" ? 0 : 1;
  return ra - rb || (b.started_at ?? 0) - (a.started_at ?? 0);
}

/** An agent's task as the user reads it: without the lines Kyro adds for
 * the agent itself ("[Kyro] The workflow this step belongs to …"). */
export function agentTask(task: string | undefined): string | undefined {
  if (task === undefined) return undefined;
  const i = task.search(/\s*\[Kyro\]/);
  return (i >= 0 ? task.slice(0, i) : task).trim();
}

/** An agent's task in a row: its first sentence (or line). */
export function taskHead(task: string | undefined): string {
  const t = (agentTask(task) ?? "").split(/\r?\n/).find((l) => l.trim()) ?? "";
  const m = /^(.+?[.!?])(\s|$)/.exec(t.trim());
  return (m ? m[1] : t).trim();
}

/** A job's state in the agents' words: running, finished, stopped, failed. */
export function jobState(j: JobFields): "running" | "finished" | "stopped" | "failed" {
  const s = (j.state || "").toLowerCase();
  if (s === "running" || (!j.ended_at && !s)) return "running";
  if (s.includes("stop") || j.stopped_by) return "stopped";
  if (s.includes("fail") || (j.exit_code !== undefined && j.exit_code !== 0)) return "failed";
  return "finished";
}

/** A server address a job serves, from its label or command ("localhost:8123"). */
export function jobAddress(j: JobFields): string | undefined {
  const text = `${j.label ?? ""} ${j.command ?? ""} ${(j.tail ?? []).join(" ")}`;
  const m = /\b((?:localhost|127\.0\.0\.1|0\.0\.0\.0|\[::1\]):\d{2,5})\b/.exec(text);
  if (m) return m[1].replace("0.0.0.0", "localhost");
  const port = /\bport (\d{2,5})\b/i.exec(j.label ?? "");
  return port ? "localhost:" + port[1] : undefined;
}

/** "job 1" from a job item's id ("job1"). */
export function jobName(j: { id: string }): string {
  const m = /^job(\d+)$/.exec(j.id);
  return m ? "job " + m[1] : j.id;
}

/** The workflow's phases with the agents that worked in each. */
export function phaseAgents(w: WorkflowView, agents: AgentView[]): Map<string, AgentView[]> {
  const out = new Map<string, AgentView[]>();
  for (const p of w.phases) out.set(p.name, []);
  for (const a of agents) {
    if (!a.phase) continue;
    const name = a.phase.toLowerCase().replace(/ /g, "_");
    const list = out.get(name);
    if (list && (!w.started_at || a.started_at >= w.started_at - 1000)) list.push(a);
  }
  for (const list of out.values()) list.sort((a, b) => a.started_at - b.started_at);
  return out;
}

/** The phase the workflow is at, as its position: "Review · 3 of 5". */
export function workflowPosition(w: WorkflowView): { index: number; total: number; name: string } {
  const total = w.phases.length;
  let index = w.phases.findIndex((p) => p.state === "running" || p.state === "stopped" || p.state === "failed");
  if (index < 0) index = w.state === "finished" ? total - 1 : Math.max(0, w.phases.findIndex((p) => p.state === "todo"));
  return { index, total, name: w.phases[index]?.name ?? "" };
}

/** A step's time: its duration, or how long it has run. */
export function stepTime(f: ToolCallFields, now: number): number | undefined {
  if (f.duration_ms !== undefined) return f.duration_ms;
  if (f.started_at && (f.status === "running" || f.status === "writing")) return now - f.started_at;
  return undefined;
}

/** Whether anything in the work moves now (a clock worth ticking): a
 * workflow or an agent at work. A server running for hours is not work,
 * and a task left "in progress" by an ended turn does not tick. */
export function workMoves(w: WorkModel): boolean {
  return w.workflow?.state === "running" || w.agents.some((a) => a.state === "running");
}

/** Items that ended within the last ms (the "just ended" rows). */
export function justEnded<T extends { ended_at?: number }>(list: T[], now: number, ms = 8000): T[] {
  return list.filter((x) => x.ended_at !== undefined && now - x.ended_at < ms);
}
