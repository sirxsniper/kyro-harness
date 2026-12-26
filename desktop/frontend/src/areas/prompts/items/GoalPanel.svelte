<script lang="ts">
  // The goal while one is set (Goal board, the right panel's GOAL section):
  // its status, its turns, how many criteria pass after the last change and
  // each criterion's mark, and Pause, Resume and Clear (/goal pause, resume,
  // clear). Drawn from the session's desktop part.
  import type { Session } from "../../../lib/session/store.svelte";
  import Icon from "../Icon.svelte";
  import { plural } from "../logic";

  let { session }: { session: Session } = $props();
  const goal = $derived(session.t.state.desktop?.goal);
  const passed = $derived(goal ? goal.criteria.filter((c) => c.met || c.last === "pass").length : 0);
  const total = $derived(goal?.criteria.length ?? 0);
  const tone = $derived(!goal ? "" : goal.status === "met" ? "ok" : goal.status === "active" || goal.status === "agreeing" ? "info" : "warn");
  const statusWord = $derived(goal ? goal.status.replace(/_/g, " ") : "");
  let busy = $state(false);
  let error = $state("");

  async function run(args: string) {
    busy = true;
    error = "";
    const ack = await session.send({ type: "run_command", name: "goal", args }).catch((e) => ({ status: "refused" as const, message: String(e) }));
    if (ack.status === "refused") error = ack.message || "The goal did not change.";
    busy = false;
  }
</script>

{#if goal}
  <section class="goal" data-kdp="goal-panel" aria-labelledby="kdp-goal-h">
    <div class="cap">
      <Icon name="target" size={14} />
      <h3 id="kdp-goal-h">Goal</h3>
      <span class={["kdp-chip", tone]}>{statusWord}</span>
    </div>
    <p class="text">{goal.text}</p>
    <p class="meta">{statusWord} · {plural(goal.turns, "turn", "turns")}{goal.auto ? `, ${goal.auto} automatic` : ""}</p>
    {#if goal.why}<p class="why">{goal.why}</p>{/if}
    {#if total}
      <div class="pass-row"><span class="pass">{passed} of {total} pass</span><span class="dim">checked after the last change</span></div>
      <div class="bar" role="progressbar" aria-valuemin="0" aria-valuemax={total} aria-valuenow={passed} aria-label="Criteria that pass">
        <span style:transform={`scaleX(${total ? passed / total : 0})`}></span>
      </div>
      <ul class="criteria">
        {#each goal.criteria as c, i (i)}
          {const state = $derived(c.met || c.last === "pass" ? "pass" : c.last === "fail" ? "fail" : "open")}
          <li class={state}>
            <span class="mark" aria-label={state === "pass" ? "passes" : state === "fail" ? "fails" : "not run"}>{state === "pass" ? "✓" : state === "fail" ? "✗" : "○"}</span>
            <span class="body">
              <span class="row"><code>{c.text}</code>{#if c.when}<span class="when">{c.when}</span>{/if}</span>
              {#if state === "fail" && c.proves}<span class="fail-text">{c.proves}</span>{:else if state === "open"}<span class="dim">not run since the last change</span>{/if}
            </span>
          </li>
        {/each}
      </ul>
    {/if}
    {#if error}<p class="kdp-error" role="alert">{error}</p>{/if}
    <div class="actions">
      {#if goal.status === "paused"}
        <button type="button" class="kdp-btn small" disabled={busy} onclick={() => run("resume")}><Icon name="play" size={14} />Resume</button>
      {:else if goal.status !== "met" && goal.status !== "stopped"}
        <button type="button" class="kdp-btn small" disabled={busy} onclick={() => run("pause")}><Icon name="pause" size={14} />Pause</button>
      {/if}
      <button type="button" class="kdp-btn ghost small" disabled={busy} onclick={() => run("clear")}>Clear</button>
    </div>
  </section>
{/if}

<style>
  .goal {
    display: flex;
    flex-direction: column;
    gap: 8px;
    color: var(--text);
  }
  .cap {
    display: flex;
    align-items: center;
    gap: 8px;
    color: var(--text-3);
  }
  h3 {
    margin: 0;
    font: 600 11px/16px var(--font);
    letter-spacing: 0.06em;
    text-transform: uppercase;
    color: var(--text-3);
  }
  .cap .kdp-chip {
    margin-left: auto;
  }
  p {
    margin: 0;
  }
  .text {
    font: 600 14px/20px var(--font);
  }
  .meta,
  .why {
    font: 400 12.5px/18px var(--font);
    color: var(--text-2);
  }
  .why {
    color: var(--warn-text);
  }
  .pass-row {
    display: flex;
    align-items: baseline;
    gap: 8px;
    font: 400 12.5px/18px var(--font);
  }
  .pass {
    font-weight: 600;
  }
  .pass-row .dim {
    margin-left: auto;
  }
  .dim {
    color: var(--text-3);
  }
  .bar {
    height: 4px;
    border-radius: 2px;
    background: var(--track);
    overflow: hidden;
  }
  .bar span {
    display: block;
    height: 100%;
    background: var(--ok);
    transform-origin: left;
    transition: transform 300ms cubic-bezier(0.2, 0.8, 0.2, 1);
  }
  .criteria {
    list-style: none;
    margin: 0;
    padding: 0;
    display: flex;
    flex-direction: column;
    gap: 6px;
  }
  .criteria li {
    display: flex;
    gap: 8px;
    font: 400 12.5px/18px var(--font);
  }
  .mark {
    width: 14px;
    flex: none;
    text-align: center;
    color: var(--text-3);
  }
  .pass .mark {
    color: var(--ok);
  }
  .fail .mark {
    color: var(--warn);
  }
  .body {
    min-width: 0;
    flex: 1;
    display: flex;
    flex-direction: column;
  }
  .row {
    display: flex;
    gap: 8px;
    align-items: baseline;
  }
  code {
    font: 500 12.5px var(--mono);
    color: var(--text);
    overflow-wrap: anywhere;
  }
  .when {
    margin-left: auto;
    flex: none;
    color: var(--text-3);
  }
  .fail-text {
    color: var(--warn-text);
  }
  .actions {
    display: flex;
    gap: 8px;
  }
</style>
