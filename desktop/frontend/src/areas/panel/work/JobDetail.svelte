<script lang="ts">
  // The work view's job (AgentsJobs board, its inspector too): its state,
  // pid and age, the command, the output's last lines with the log's path
  // (Copy, Open), Copy the output and a two-step Stop.
  import Icon from "../Icon.svelte";
  import StopButton from "./StopButton.svelte";
  import { stopTarget } from "../lib/commands";
  import { ago, endOfPath, stepDuration } from "../lib/format";
  import { copyText, getBackend, openFile, type Toasts } from "../lib/host.svelte";
  import { jobAddress, jobName, jobState, type JobView } from "../lib/work";
  import type { Session } from "../../../lib/session/store.svelte";

  let {
    session,
    job,
    now,
    toasts,
    startedBy,
    inspector = false,
    stopArmed = $bindable(false),
  }: { session: Session; job: JobView; now: number; toasts: Toasts; startedBy?: string; inspector?: boolean; stopArmed?: boolean } = $props();

  const state = $derived(jobState(job));
  const tail = $derived(job.tail ?? []);
  const addr = $derived(jobAddress(job));
  const folder = $derived(session.info?.folder ?? "");
  // "pid 1234 · 4m 10s · ended just now · stopped by the user": only the
  // parts it has, the time never below 0 (the engine's and the window's
  // clocks may differ by a little).
  const where = $derived(
    [
      job.pid ? `pid ${job.pid}` : "",
      stepDuration(Math.max(0, (job.ended_at ?? Math.max(now, job.started_at)) - job.started_at)),
      job.ended_at ? "ended " + ago(Math.min(job.ended_at, now), now) : "",
      startedBy ? "started by " + startedBy : "",
      job.stopped_by ? "stopped by " + job.stopped_by : "",
    ]
      .filter(Boolean)
      .join(" · "),
  );

  export function copyOutput() {
    void copyText(tail.join("\n"), "the output", toasts);
  }

  async function openAddr() {
    if (!addr) return;
    try {
      await (await getBackend()).openExternal("http://" + addr);
    } catch (e) {
      toasts.show({ title: "Could not open it", body: String(e), level: "error" });
    }
  }
</script>

<div class={["detail", inspector && "insp"]}>
  <div class="intro">
    <span class="caps"><Icon name="job" size={14} />Job</span>
    <h2 class="title">
      {jobName(job)}
      {#if state === "running"}<span class="kdp-chip warn">running</span>{:else if state === "stopped"}<span class="kdp-chip">stopped</span>{:else if state === "failed"}<span class="kdp-chip bad">exit {job.exit_code ?? "?"}</span>{:else}<span class="kdp-chip ok">exit {job.exit_code ?? 0}</span>{/if}
    </h2>
    <p class="where kdp-num">{where}</p>
    {#if addr && state === "running"}
      <button type="button" class="addr kdp-mono" onclick={openAddr}><span class="live"></span>serving {addr}<Icon name="external" size={12} /></button>
    {/if}
  </div>

  <section>
    <h3 class="kdp-caps">Command</h3>
    <div class="cmd">
      {#if folder}<div class="in">in {folder}</div>{/if}
      <div class="kdp-mono line">{job.command || job.label}</div>
    </div>
  </section>

  <section>
    <div class="ohead">
      <h3 class="kdp-caps">Output</h3>
      {#if job.log}<span class="log kdp-mono" title={job.log}>{endOfPath(job.log, inspector ? 24 : 48)}</span>{/if}
      <span class="grow"></span>
      {#if job.log}
        <button type="button" class="kdp-btn ghost small" onclick={() => copyText(job.log, "the log's path", toasts)}><Icon name="copy" size={14} />Copy</button>
        <button type="button" class="kdp-btn ghost small" onclick={() => openFile(job.log, "editor", folder, undefined, toasts)}><Icon name="external" size={14} />Open</button>
      {/if}
    </div>
    <div class="out kdp-scroll" aria-live="off">
      {#if tail.length}
        {#if job.log && tail.length >= 5}<div class="earlier">… the earlier lines are in the file above</div>{/if}
        {#each tail as l, i (i)}<div class={["ol", /\b(fail(ed)?|error|✗|✕)\b|^\s*X\s/i.test(l) && "bad"]}>{l}</div>{/each}
      {:else}
        <div class="earlier">{state === "running" ? "no output yet" : "it printed nothing"}</div>
      {/if}
    </div>
  </section>

  <div class="acts">
    <button type="button" class="kdp-btn" disabled={!tail.length} onclick={copyOutput}><Icon name="copy" size={14} />Copy the output</button>
    {#if state === "running"}
      <StopButton question={`Stop ${jobName(job)}?`} bind:armed={stopArmed} onstop={() => stopTarget(session, job.id, toasts)} />
    {/if}
  </div>
</div>

<style>
  .detail {
    display: flex;
    flex-direction: column;
    gap: 16px;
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
    color: var(--p-warn);
  }
  .title {
    margin: 0;
    display: flex;
    align-items: center;
    gap: 10px;
    font: 600 20px/26px var(--p-display);
    color: var(--p-text);
  }
  .insp .title {
    font-size: 17px;
  }
  .where {
    margin: 0;
    font: 400 13px/18px var(--p-ui);
    color: var(--p-text-2);
  }
  .addr {
    align-self: flex-start;
    border: 0;
    padding: 0;
    background: transparent;
    color: var(--p-cyan-text);
    font-size: 12.5px;
    display: inline-flex;
    align-items: center;
    gap: 6px;
  }
  .addr:hover {
    text-decoration: underline;
  }
  .live {
    width: 7px;
    height: 7px;
    border-radius: 50%;
    background: var(--p-ok);
  }
  section {
    display: flex;
    flex-direction: column;
    gap: 8px;
  }
  .cmd {
    padding: 10px 12px;
    border-radius: 10px;
    background: var(--p-code-box);
    border: 1px solid var(--p-line-soft);
    display: flex;
    flex-direction: column;
    gap: 4px;
  }
  .in {
    font: 400 12.5px/18px var(--p-ui);
    color: var(--p-text-2);
    overflow-wrap: anywhere;
  }
  .line {
    font-size: 13px;
    font-weight: 600;
    color: var(--p-text);
    overflow-wrap: anywhere;
  }
  .ohead {
    display: flex;
    align-items: center;
    gap: 8px;
    min-width: 0;
  }
  .log {
    font-size: 12px;
    color: var(--p-text-3);
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
    min-width: 0;
  }
  .grow {
    flex: 1;
  }
  .out {
    max-height: 420px;
    padding: 12px;
    border-radius: 10px;
    background: var(--p-code-box);
    border: 1px solid var(--p-line-soft);
    font: 400 12.5px/20px var(--p-mono);
    color: var(--p-text-2);
  }
  .ol {
    white-space: pre-wrap;
    overflow-wrap: anywhere;
  }
  .ol.bad {
    color: var(--p-bad);
  }
  .earlier {
    color: var(--p-text-3);
    font-family: var(--p-ui);
    font-size: 12px;
  }
  .acts {
    display: flex;
    flex-wrap: wrap;
    gap: 8px;
  }
</style>
