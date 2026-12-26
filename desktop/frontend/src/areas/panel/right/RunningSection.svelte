<script lang="ts">
  // The Work tab's RUNNING (Main board): background jobs and agents at work,
  // a server's address as a link, Output and a two-step Stop; ended ones
  // stay 8 s under JUST ENDED.
  import Icon from "../Icon.svelte";
  import Mark from "../Mark.svelte";
  import { stopTarget } from "../lib/commands";
  import { duration, plural } from "../lib/format";
  import { getBackend, navigate, type Toasts } from "../lib/host.svelte";
  import { jobAddress, jobName, jobState, type AgentView, type JobView } from "../lib/work";
  import type { DesktopPart } from "../../../lib/contract";
  import type { Session } from "../../../lib/session/store.svelte";

  let {
    session,
    jobs,
    agents,
    ended,
    now,
    toasts,
    asking = "",
    bench,
  }: {
    session: Session;
    jobs: JobView[];
    agents: AgentView[];
    ended: (JobView | AgentView)[];
    now: number;
    toasts: Toasts;
    asking?: string;
    /** The bench running beside the conversation (/bench), while it runs. */
    bench?: NonNullable<DesktopPart["bench"]>;
  } = $props();

  let confirm = $state<string | undefined>();
  const count = $derived(
    [jobs.length ? plural(jobs.length, "job") : "", agents.length ? plural(agents.length, "agent") : "", bench ? "bench" : ""].filter(Boolean).join(" · "),
  );
  const anyRunning = $derived(jobs.length > 0 || agents.length > 0 || !!bench);

  async function stop(id: string) {
    confirm = undefined;
    await stopTarget(session, id, toasts);
  }

  async function open(addr: string) {
    try {
      await (await getBackend()).openExternal("http://" + addr);
    } catch (e) {
      toasts.show({ title: "Could not open it", body: String(e), level: "error" });
    }
  }

  function endedState(x: JobView | AgentView): string {
    return "steps" in x ? x.state : jobState(x);
  }
  function endedName(x: JobView | AgentView): string {
    return "steps" in x ? `${x.title} · ${x.role}` : jobName(x);
  }
  function endedWhy(x: JobView | AgentView): string {
    if ("steps" in x) return x.state === "stopped" ? "stopped" : x.state === "failed" ? "failed" : "reported";
    if (x.stopped_by) return "stopped";
    return x.exit_code !== undefined ? "exit " + x.exit_code : "ended";
  }
</script>

{#snippet stopper(id: string, name: string)}
  {#if confirm === id}
    <span class="confirm kdp-pop" role="group" aria-label={`Stop ${name}?`}>
      <button type="button" class="kdp-btn danger-solid small" onclick={() => stop(id)}>Stop it</button>
      <button type="button" class="kdp-btn ghost small" onclick={() => (confirm = undefined)}>Keep it</button>
    </span>
  {:else}
    <button type="button" class="kdp-btn danger small" aria-label={`Stop ${name}`} onclick={() => (confirm = id)}>Stop</button>
  {/if}
{/snippet}

<section class="running kdp-unfold" aria-labelledby={anyRunning ? "kdp-run-h" : undefined} aria-label={anyRunning ? undefined : "Just ended"}>
  {#if anyRunning}
    <div class="kdp-head">
      <h2 class="kdp-caps" id="kdp-run-h">Running</h2>
      <span class="kdp-meta">{count}</span>
    </div>
  {/if}
  {#each jobs as j (j.id)}
    {const addr = $derived(jobAddress(j))}
    <div class="card">
      <div class="row1">
        <span class="live" role="img" aria-label="running"></span>
        <span class="name">{jobName(j)}</span>
        <span class="what kdp-mono" title={j.command}>{j.command || j.label}</span>
        <span class="kdp-meta">{duration(now - j.started_at)}</span>
      </div>
      <div class="row2">
        {#if addr}
          <button type="button" class="addr kdp-mono" title="Opens in your browser" onclick={() => open(addr)}>{addr}<Icon name="external" size={12} /></button>
        {/if}
        <span class="grow"></span>
        <button type="button" class="kdp-btn ghost small" onclick={() => navigate("work", { item: j.id })}>Output</button>
        {@render stopper(j.id, jobName(j))}
      </div>
    </div>
  {/each}
  {#each agents as a (a.id)}
    <div class="card">
      <div class="row1">
        <Mark state="running" size={12} />
        <span class="name">{a.title}</span>
        <span class="kdp-chip role">{a.role}</span>
        <span class="grow"></span>
        <span class="kdp-meta">{duration(now - a.started_at)}</span>
      </div>
      {#if asking && asking.split(" ")[0] === a.role}
        <div class="activity warn">waiting for your permission</div>
      {:else if a.activity || a.task}
        <div class="activity">{a.activity || a.task}</div>
      {/if}
      <div class="row2">
        <span class="grow"></span>
        <button type="button" class="kdp-btn ghost small" onclick={() => navigate("work", { item: a.id })}>Open</button>
        {#if a.background}{@render stopper(a.id, a.title)}{/if}
      </div>
    </div>
  {/each}
  {#if bench}
    <div class="card">
      <div class="row1">
        <Icon name="bench" size={14} class="benchc" />
        <span class="name bname" title={bench.name}>{bench.name}</span>
        <span class="grow"></span>
        <span class="kdp-meta">{duration(Math.max(0, now - bench.started_at))}</span>
      </div>
      <div class="activity">{[bench.category, bench.doing].filter(Boolean).join(" · ") || "starting"}</div>
      <div class="row2">
        <span class="grow"></span>
        <button type="button" class="kdp-btn ghost small" onclick={() => navigate("work", { item: "bench" })}>Open</button>
      </div>
    </div>
  {/if}
  {#if ended.length}
    <h3 class="kdp-caps ended-h">Just ended</h3>
    {#each ended as x (x.id)}
      <button type="button" class="ended" onclick={() => navigate("work", { item: x.id })}>
        <Mark state={endedState(x)} size={12} />
        <span class="name">{endedName(x)}</span>
        <span class={["why", endedState(x) === "failed" && "bad"]}>{endedWhy(x)}</span>
      </button>
    {/each}
  {/if}
</section>

<style>
  .running {
    display: flex;
    flex-direction: column;
    gap: 8px;
  }
  .card {
    display: flex;
    flex-direction: column;
    gap: 6px;
    padding: 10px 10px 8px 12px;
    border-radius: 10px;
    background: var(--p-s2);
    border: 1px solid var(--p-line-soft);
  }
  .row1 {
    display: flex;
    align-items: center;
    gap: 8px;
    font: 400 13px/18px var(--p-ui);
    min-width: 0;
  }
  .live {
    width: 7px;
    height: 7px;
    border-radius: 50%;
    background: var(--p-ok);
    flex: none;
  }
  .name {
    font-weight: 600;
    color: var(--p-text);
    white-space: nowrap;
  }
  .what {
    flex: 1;
    min-width: 0;
    font-size: 12.5px;
    color: var(--p-text-2);
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .grow {
    flex: 1;
  }
  .row2 {
    display: flex;
    align-items: center;
    gap: 6px;
    padding-left: 15px;
    min-height: 28px;
  }
  .addr {
    border: 0;
    padding: 0;
    background: transparent;
    color: var(--p-cyan-text);
    font-size: 12.5px;
    display: inline-flex;
    align-items: center;
    gap: 4px;
  }
  .addr:hover {
    text-decoration: underline;
  }
  .activity {
    padding-left: 20px;
    font: 400 12.5px/18px var(--p-ui);
    color: var(--p-text-2);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .activity.warn {
    color: var(--p-warn);
  }
  .card :global(.benchc) {
    color: var(--p-light);
    flex: none;
  }
  /* a typed prompt names the bench: long, cut at the card's edge */
  .bname {
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .confirm {
    display: inline-flex;
    gap: 4px;
  }
  .ended-h {
    margin-top: 6px;
  }
  .ended {
    display: flex;
    align-items: center;
    gap: 8px;
    min-height: 30px;
    padding: 0 8px;
    margin: 0 -8px;
    border: 0;
    border-radius: 7px;
    background: transparent;
    text-align: left;
    font: 400 13px/18px var(--p-ui);
    color: var(--p-text-2);
  }
  .ended:hover {
    background: var(--p-s3);
  }
  .ended .name {
    font-weight: 500;
  }
  .why {
    margin-left: auto;
    font-size: 12px;
    color: var(--p-text-3);
  }
  .why.bad {
    color: var(--p-bad);
  }
</style>
