<script lang="ts">
  // The work strip (design spec 6g): while the right panel is closed, one
  // row above the activity strip with the workflow's phases (or the task
  // list's progress), what runs in the background, and Open (the work
  // view, Ctrl E). Mounted only while the panel is closed.
  import type { Item, PanelPart, WorkflowFields } from "../../../lib/contract";
  import type { Session } from "../../../lib/session/store.svelte";
  import Kbd from "../../../lib/ui/Kbd.svelte";
  import ProgressBar from "../../../lib/ui/ProgressBar.svelte";
  import { elapsed } from "../format";

  let { session, onopen }: { session: Session; onopen: () => void } = $props();

  const panels = $derived(session.t.state.panels ?? []);
  const tasks = $derived(panels.find((p: PanelPart) => p.id === "tasks"));
  const running = $derived(panels.find((p: PanelPart) => p.id === "running"));

  // the newest workflow, while it runs (looked for from the end)
  const workflow = $derived.by(() => {
    const items = session.t.items;
    for (let i = items.length - 1; i >= 0; i--) {
      const it = items[i];
      if (it.kind === "workflow") return (it as Item<"workflow">).fields.state === "running" ? (it as Item<"workflow">).fields : undefined;
      if (it.kind === "user_message") return undefined;
    }
    return undefined;
  });

  const mark = (s: string) => (s === "done" ? "✓" : s === "running" ? "●" : s === "failed" ? "✗" : s === "skipped" ? "–" : "○");
  const began = $derived((workflow as WorkflowFields | undefined)?.phases.find((p) => p.started_at)?.started_at);
  const current = $derived(tasks?.rows.find((r) => r.mark === "doing"));
  const doneCount = $derived(tasks?.rows.filter((r) => r.mark === "done").length ?? 0);
  const shown = $derived(!!workflow || !!tasks?.rows.length || !!running?.rows.length);
</script>

{#if shown}
  <div class="strip kd-unfold">
    {#if workflow}
      <span class="phases" aria-label="Workflow phases">
        {#each workflow.phases as p, i (p.name)}
          {#if i}<span class="dash" aria-hidden="true">—</span>{/if}
          <span class={["ph", p.state]}><span aria-hidden="true">{mark(p.state)}</span> {p.name}</span>
        {/each}
        {#if began}<span class="dim tnum">· {elapsed(Date.now() - began)}</span>{/if}
      </span>
    {:else if tasks?.rows.length}
      <span class="cap">Tasks</span>
      <span class="tnum">{doneCount} of {tasks.rows.length}</span>
      <span class="bar"><ProgressBar value={tasks.progress ?? doneCount / tasks.rows.length} label="Tasks" /></span>
      {#if current?.text}<span class="now">{current.text}</span>{/if}
    {/if}
    {#if running?.rows.length}
      <span class="run">{running.figure ?? `${running.rows.length} running`}</span>
    {/if}
    <button type="button" onclick={onopen} title="Open the work view (Ctrl E)">Open<Kbd keys="Ctrl+E" /></button>
  </div>
{/if}

<style>
  .strip {
    width: 100%;
    max-width: 760px;
    margin: 0 auto;
    height: 36px;
    display: flex;
    align-items: center;
    gap: 10px;
    font: 400 12.5px/18px var(--font);
    color: var(--text-2);
    min-width: 0;
  }
  .phases {
    display: flex;
    align-items: center;
    gap: 6px;
    min-width: 0;
    overflow: hidden;
    white-space: nowrap;
  }
  .ph.done {
    color: var(--ok-text);
  }
  .ph.running {
    color: var(--cyan-text);
    font-weight: 600;
  }
  .ph.failed {
    color: var(--bad);
  }
  .ph.todo,
  .ph.skipped,
  .dash,
  .dim {
    color: var(--text-3);
  }
  .cap {
    font: 600 11px/16px var(--font);
    letter-spacing: 0.06em;
    text-transform: uppercase;
    color: var(--text-3);
  }
  .bar {
    width: 120px;
    flex: none;
  }
  .now {
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    color: var(--text);
  }
  .run {
    margin-left: auto;
    white-space: nowrap;
  }
  button {
    height: 28px;
    padding: 0 10px;
    border-radius: var(--r-btn);
    border: 0;
    background: transparent;
    color: var(--text-2);
    font: 500 12.5px/1 var(--font);
    display: inline-flex;
    align-items: center;
    gap: 6px;
    flex: none;
  }
  .run + button,
  .now + button {
    margin-left: 0;
  }
  button:hover {
    background: var(--surface-3);
    color: var(--text);
  }
  .strip > :first-child + button,
  .phases + button,
  .bar + button {
    margin-left: auto;
  }
</style>
