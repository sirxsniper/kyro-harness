<script lang="ts">
  // A subagent or a background job in the conversation (design spec 7): one
  // row; the work view shows it step by step. A working agent has the
  // spinner; a job running for hours is not "working", its dot is still.
  import { Chip, Icon, Spinner, duration } from "../../lib/ui";
  import type { AgentFields, Item, JobFields } from "../../lib/contract";
  import { getApp } from "../shell/app.svelte";

  let { item }: { item: Item } = $props();
  const app = getApp();
  const agent = $derived(item.kind === "agent" ? (item.fields as AgentFields) : undefined);
  const job = $derived(item.kind === "job" ? (item.fields as JobFields) : undefined);
  const took = $derived(agent?.ended_at && agent.started_at ? duration(agent.ended_at - agent.started_at) : job?.ended_at && job.started_at ? duration(job.ended_at - job.started_at) : "");
  // "Started background job: job 1 · php -S localhost:8123" (design spec 7):
  // the job's name, then its command; a label that is only the command is
  // not said twice
  const jobName = $derived.by(() => {
    if (!job) return "";
    const label = (job.label ?? "").trim();
    if (label && label !== (job.command ?? "").trim()) return label;
    const n = /^job(\d+)$/.exec(item.id)?.[1];
    return n ? `job ${n}` : label;
  });
</script>

<button type="button" class="row" data-kind={item.kind} onclick={() => app.openView("work", { item: item.id })}>
  <span class="flag"></span>
  {#if agent}
    <Icon name="agent" size={16} style="color: var(--purple); flex: none" />
    <span class="label">Agent</span>
    {#if agent.role}<Chip kind="role">{agent.role}</Chip>{/if}
    <span class="what">{agent.title}{agent.activity && agent.state === "running" ? ` · ${agent.activity}` : agent.task ? ` · ${agent.task}` : ""}</span>
    {#if agent.background}<span class="tag">bg</span>{/if}
    <span class="time tnum">{took}</span>
    {#if agent.state === "running"}<Spinner size={14} />
    {:else if agent.state === "finished"}<Icon name="check" size={14} style="color: var(--ok)" />
    {:else if agent.state === "failed"}<Icon name="close" size={14} style="color: var(--bad)" />
    {:else}<Icon name="stop" size={14} style="color: var(--warn)" />{/if}
  {:else if job}
    <Icon name="job" size={16} style="color: var(--warn); flex: none" />
    <span class="label">Job</span>
    <span class="what">{job.state === "running" ? "Started background job" : "Background job"}: {jobName}{jobName && job.command ? " · " : ""}<span class="mono">{job.command}</span></span>
    <span class="time tnum">{took}</span>
    {#if job.state === "running"}<span class="dot" aria-label="running"></span>
    {:else if job.exit_code === 0}<span class="ok">exit 0</span>
    {:else if job.exit_code !== undefined}<span class="bad">exit {job.exit_code}</span>{/if}
  {/if}
</button>

<style>
  .row {
    display: flex;
    align-items: center;
    gap: 8px;
    min-height: 28px;
    padding: 0 8px;
    margin: 0 -8px;
    width: calc(100% + 16px);
    border: 0;
    border-radius: 8px;
    background: transparent;
    text-align: left;
    font: 400 13px/18px var(--font);
    color: var(--text-2);
    min-width: 0;
  }
  .row:hover {
    background: var(--surface-1);
  }
  .flag {
    width: 14px;
    flex: none;
  }
  .label {
    font-weight: 600;
    color: var(--text);
    min-width: 56px;
    flex: none;
  }
  .what {
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .mono {
    font: 400 12.5px var(--mono);
    color: var(--text);
  }
  .tag {
    font-size: 11px;
    color: var(--text-3);
    border: 1px solid var(--line);
    border-radius: 4px;
    padding: 0 4px;
    flex: none;
  }
  .time {
    margin-left: auto;
    color: var(--text-3);
    font-size: 12px;
    flex: none;
    padding-left: 8px;
  }
  .dot {
    width: 7px;
    height: 7px;
    border-radius: 50%;
    background: var(--ok);
    flex: none;
  }
  .ok {
    color: var(--ok-text);
    flex: none;
  }
  .bad {
    color: var(--bad);
    flex: none;
  }
</style>
