import { describe, expect, it } from "vitest";
import type { Item } from "../../../lib/contract";
import { agentTask, jobAddress, jobState, phaseAgents, readWork, taskHead, workflowPosition } from "./work";

const t0 = 1_766_700_000_000;
const items = [
  { id: "u1", kind: "user_message", fields: { text: "go", from: "terminal" } },
  {
    id: "wf1",
    kind: "workflow",
    fields: {
      state: "running",
      goal: "Build the jobs panel",
      started_at: t0,
      phases: [
        { name: "build", state: "done", started_at: t0, ended_at: t0 + 1000, took_ms: 1000 },
        { name: "critique", state: "running", started_at: t0 + 1000 },
        { name: "review", state: "todo" },
        { name: "fix", state: "todo" },
        { name: "final_checks", state: "todo" },
      ],
    },
  },
  {
    id: "todo1",
    kind: "todo",
    fields: {
      items: [
        { text: "Read", status: "completed", started_at: t0 },
        { text: "Write", status: "in_progress", started_at: t0 + 18_000 },
        { text: "Test", status: "pending" },
      ],
    },
  },
  { id: "run2", kind: "agent", fields: { role: "critic", title: "agent 2", state: "running", view: "work", started_at: t0 + 1500, phase: "critique", background: true } },
  { id: "run1", kind: "agent", fields: { role: "builder", title: "agent 1", state: "finished", view: "work", started_at: t0 + 100, ended_at: t0 + 900, phase: "build" } },
  { id: "t.c1", kind: "tool_call", parent: "run2", fields: { name: "read_file", label: "Read", icon: "◇", family: "read", status: "done" } },
  { id: "job1", kind: "job", fields: { view: "work", state: "running", started_at: t0, label: "port 8123", command: "php -S localhost:8123", pid: 1, log: "job-1.log" } },
  { id: "job3", kind: "job", fields: { view: "work", state: "exited", started_at: t0, ended_at: t0 + 5000, label: "npm test", command: "npm test", pid: 2, log: "job-3.log", exit_code: 1 } },
] as unknown as Item[];

describe("readWork", () => {
  it("reads the workflow, the tasks, the agents with their steps and the jobs", () => {
    const w = readWork(items);
    expect(w.workflow?.goal).toBe("Build the jobs panel");
    expect(w.todos.map((t) => t.status)).toEqual(["completed", "in_progress", "pending"]);
    expect(w.todos[0].took).toBe(18_000);
    expect(w.agents.map((a) => a.id)).toEqual(["run2", "run1"]);
    expect(w.agents[0].steps.map((s) => s.id)).toEqual(["t.c1"]);
    expect(w.jobs.map((j) => j.id)).toEqual(["job1", "job3"]);
    expect(w.running).toBe(3);
    expect(w.failed).toBe(1);
  });

  it("puts agents under their phase and knows where the workflow is", () => {
    const w = readWork(items);
    const by = phaseAgents(w.workflow!, w.agents);
    expect(by.get("critique")!.map((a) => a.id)).toEqual(["run2"]);
    expect(by.get("build")!.map((a) => a.id)).toEqual(["run1"]);
    expect(workflowPosition(w.workflow!)).toEqual({ index: 1, total: 5, name: "critique" });
  });

  it("reads a job's state and its address", () => {
    const w = readWork(items);
    expect(jobState(w.jobs[0])).toBe("running");
    expect(jobState(w.jobs[1])).toBe("failed");
    expect(jobAddress(w.jobs[0])).toBe("localhost:8123");
  });

  it("leaves out of an agent's task the lines Kyro adds for the agent", () => {
    const task = "Critique: compare greet.txt with the plan. Say what is missing.\n\n[Kyro] The workflow this step belongs to is in .kyro/plans/x.md.";
    expect(agentTask(task)).toBe("Critique: compare greet.txt with the plan. Say what is missing.");
    expect(taskHead(task)).toBe("Critique: compare greet.txt with the plan.");
    expect(taskHead("Fix step: capitalise greet.txt. [Kyro] The workflow this step belong…")).toBe("Fix step: capitalise greet.txt.");
    const w = readWork([{ id: "run9", kind: "agent", fields: { role: "critic", title: "agent 9", task, state: "running", view: "work", started_at: t0 } } as unknown as Item]);
    expect(w.agents[0].task).not.toContain("[Kyro]");
  });
});
