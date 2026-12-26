<script lang="ts">
  // The work view's job (AgentsJobs board, its inspector too): its state,
  // pid and age, the command, the output's last lines with the log's path
  // (Copy, Open), Copy the output and a two-step Stop.
  import Icon from "../Icon.svelte";
  import StopButton from "./StopButton.svelte";
  import { desktop, stopTarget } from "../lib/commands";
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

  const st = $derived(jobState(job));
  // The log: its last 5,000 lines (desktop.job_log), read again when the
  // job's output moves (its tail) or it ends, at most twice a second; the
  // item's last lines until then, and for a job of an earlier session.
  let log = $state<{ id: string; lines: string[]; earlier: boolean } | undefined>();
  let reading = false;
  let again = false;
  let lastRead = 0;
  async function readLog(id: string) {
    if (reading) {
      again = true;
      return;
    }
    reading = true;
    try {
      const wait = 500 - (Date.now() - lastRead);
      if (wait > 0) await new Promise((r) => setTimeout(r, wait));
      lastRead = Date.now();
      const r = await desktop(session, { type: "desktop.job_log", name: id });
      if (r && id === job.id) log = { id, ...r };
    } finally {
      reading = false;
      if (again) {
        again = false;
        void readLog(job.id);
      }
    }
  }
  $effect(() => {
    void (job.tail ?? []).join("\n");
    void job.ended_at;
    if (job.log) void readLog(job.id);
  });
  const fromLog = $derived(log?.id === job.id ? log : undefined);
  const tail = $derived(fromLog?.lines ?? job.tail ?? []);
  const earlier = $derived(fromLog ? fromLog.earlier : !!job.log && tail.length >= 5);
  // The output follows its end while it is scrolled there.
  let outEl: HTMLElement | undefined = $state();
  let atEnd = true;
  $effect(() => {
    void tail;
    if (atEnd && outEl) queueMicrotask(() => outEl && (outEl.scrollTop = outEl.scrollHeight));
  });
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
      {#if st === "running"}<span class="kdp-chip warn">running</span>{:else if st === "stopped"}<span class="kdp-chip">stopped</span>{:else if st === "failed"}<span class="kdp-chip bad">exit {job.exit_code ?? "?"}</span>{:else}<span class="kdp-chip ok">exit {job.exit_code ?? 0}</span>{/if}
    </h2>
    <p class="where kdp-num">{where}</p>
    {#if addr && st === "running"}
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
    <div class="out kdp-scroll" aria-live="off" bind:this={outEl} onscroll={(e) => {
      const el = e.currentTarget;
      atEnd = el.scrollHeight - el.scrollTop - el.clientHeight < 24;
    }}>
      {#if tail.length}
        {#if earlier}<div class="earlier">… the earlier lines are in the file above</div>{/if}
        {#each tail as l, i (i)}<div class={["ol", /\b(fail(ed)?|error|✗|✕)\b|^\s*X\s/i.test(l) && "bad"]}>{l}</div>{/each}
      {:else}
        <div class="earlier">{st === "running" ? "no output yet" : "it printed nothing"}</div>
      {/if}
    </div>
  </section>

  <div class="acts">
    <button type="button" class="kdp-btn" disabled={!tail.length} onclick={copyOutput}><Icon name="copy" size={14} />Copy the output</button>
    {#if st === "running"}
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
