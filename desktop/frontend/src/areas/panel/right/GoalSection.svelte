<script lang="ts">
  // The Work tab's GOAL (Goal board): the goal, how it stands, its criteria
  // with their last checks, Pause / Resume / Clear (/goal's own verbs).
  import Icon from "../Icon.svelte";
  import Mark from "../Mark.svelte";
  import { runCommand } from "../lib/commands";
  import { ago } from "../lib/format";
  import type { Toasts } from "../lib/host.svelte";
  import type { DesktopPart } from "../../../lib/contract";
  import type { Session } from "../../../lib/session/store.svelte";

  let { session, goal, workflowLine, toasts, now }: { session: Session; goal: NonNullable<DesktopPart["goal"]>; workflowLine?: string; toasts: Toasts; now: number } = $props();

  const statusChip: Record<string, string> = { active: "info", agreeing: "info", met: "ok", paused: "warn", blocked: "warn", not_met: "bad", stopped: "warn" };
  const statusWord: Record<string, string> = { not_met: "not met", agreeing: "agreeing on the criteria" };
  const met = $derived(goal.criteria.filter((c) => c.met).length);
  const total = $derived(goal.criteria.length);
  const working = $derived(session.status?.state === "working");
  let busy = $state(false);

  function criterionState(c: (typeof goal.criteria)[number]): string {
    if (c.met) return "done";
    if (c.last && /^fail/i.test(c.last)) return "failed";
    return "todo";
  }

  function failWords(c: (typeof goal.criteria)[number]): string {
    if (c.met || !c.last) return "";
    return c.last.replace(/^(fail(ed)?|not met)\s*[:·-]?\s*/i, "");
  }

  async function verb(v: "pause" | "resume" | "clear") {
    busy = true;
    await runCommand(session, "goal", v, toasts);
    busy = false;
  }
</script>

<section class="goal kdp-unfold" aria-labelledby="kdp-goal-h">
  <div class="kdp-head">
    <Icon name="target" size={14} class="dim" />
    <h2 class="kdp-caps" id="kdp-goal-h">Goal</h2>
    <span class={["kdp-chip", statusChip[goal.status] ?? "info"]} style="margin-left: auto">{statusWord[goal.status] ?? goal.status}</span>
  </div>
  <!-- capitalised as the session's name is (the title bar, the header, the rail) -->
  <p class="text">{goal.text.charAt(0).toUpperCase() + goal.text.slice(1)}</p>
  <p class="line kdp-num">
    {statusWord[goal.status] ?? goal.status} · {goal.turns}
    {goal.turns === 1 ? "turn" : "turns"}{#if goal.auto > 0}, {goal.auto} automatic{/if}
  </p>
  {#if goal.why}<p class="why">{goal.why}</p>{/if}

  {#if total > 0}
    <div class="pass">
      <span class="kdp-num"><strong>{met} of {total}</strong> pass</span>
      <span class="kdp-meta">checked after the last change</span>
    </div>
    <div class="kdp-bar" role="progressbar" aria-label="Criteria met" aria-valuemin="0" aria-valuemax={total} aria-valuenow={met}>
      <span style:transform={`scaleX(${total ? met / total : 0})`}></span>
    </div>
    <ul class="criteria">
      {#each goal.criteria as c, i (i)}
        {const st = $derived(criterionState(c))}
        <li>
          <Mark state={st} moving={working} />
          <div class="crit">
            <span class="check" title={c.proves}>{c.text}</span>
            {#if st === "failed" && failWords(c)}
              <span class="fail">{failWords(c)}</span>
            {:else if st === "todo"}
              <span class="sub">{c.proves || "not run since the last change"}</span>
            {/if}
          </div>
          {#if c.when}<span class="kdp-meta">{ago(Date.parse(c.when), now)}</span>{/if}
        </li>
      {/each}
    </ul>
  {/if}

  {#if workflowLine}
    <dl class="facts">
      <dt>Workflow</dt>
      <dd>{workflowLine}</dd>
    </dl>
  {/if}

  <div class="acts">
    {#if goal.status === "paused" || goal.status === "blocked" || goal.status === "stopped"}
      <button type="button" class="kdp-btn small" disabled={busy} onclick={() => verb("resume")}><Icon name="play" size={14} />Resume</button>
    {:else if goal.status === "active" || goal.status === "agreeing"}
      <button type="button" class="kdp-btn small" disabled={busy} onclick={() => verb("pause")}><Icon name="pause" size={14} />Pause</button>
    {/if}
    <button type="button" class="kdp-btn ghost small" disabled={busy} onclick={() => verb("clear")}>Clear</button>
  </div>
</section>

<style>
  .goal {
    display: flex;
    flex-direction: column;
    gap: 8px;
  }
  .goal :global(.dim) {
    color: var(--p-text-3);
  }
  .text {
    margin: 0;
    font: 600 15px/20px var(--p-ui);
    color: var(--p-text);
  }
  .line,
  .why {
    margin: 0;
    font: 400 12.5px/18px var(--p-ui);
    color: var(--p-text-2);
  }
  .why {
    color: var(--p-warn);
  }
  .pass {
    display: flex;
    align-items: baseline;
    justify-content: space-between;
    gap: 8px;
    font: 400 13px/18px var(--p-ui);
    color: var(--p-text);
    margin-top: 2px;
  }
  .pass strong {
    font-weight: 600;
  }
  .criteria {
    list-style: none;
    margin: 2px 0 0;
    padding: 0;
    display: flex;
    flex-direction: column;
    gap: 2px;
  }
  .criteria li {
    display: flex;
    align-items: flex-start;
    gap: 8px;
    padding: 4px 0;
  }
  .criteria li > :global(.mark) {
    margin-top: 2px;
  }
  .crit {
    flex: 1;
    min-width: 0;
    display: flex;
    flex-direction: column;
    gap: 1px;
  }
  .check {
    font: 400 12.5px/18px var(--p-mono);
    color: var(--p-text);
    overflow-wrap: anywhere;
  }
  .fail {
    font: 400 12.5px/18px var(--p-ui);
    color: var(--p-warn);
  }
  .sub {
    font: 400 12.5px/18px var(--p-ui);
    color: var(--p-text-3);
  }
  .facts {
    margin: 4px 0 0;
    display: grid;
    grid-template-columns: 76px minmax(0, 1fr);
    gap: 6px 12px;
    font: 400 12.5px/18px var(--p-ui);
  }
  .facts dt {
    color: var(--p-text-3);
  }
  .facts dd {
    margin: 0;
    color: var(--p-text);
  }
  .acts {
    display: flex;
    gap: 8px;
    margin-top: 4px;
  }
</style>
