<script lang="ts">
  // The work view's bench (AgentsJobs board): the test it runs beside the
  // conversation, what it does now, its prompt and folder (Copy, Open), how
  // it ended, and a two-step Stop while it runs (/jobs stop bench).
  import Icon from "../Icon.svelte";
  import StopButton from "./StopButton.svelte";
  import { runCommand } from "../lib/commands";
  import { duration, plural } from "../lib/format";
  import { copyText, openFile, type Toasts } from "../lib/host.svelte";
  import type { DesktopPart } from "../../../lib/contract";
  import type { Session } from "../../../lib/session/store.svelte";

  let {
    session,
    bench,
    now,
    toasts,
    stopArmed = $bindable(false),
  }: { session: Session; bench: NonNullable<DesktopPart["bench"]>; now: number; toasts: Toasts; stopArmed?: boolean } = $props();

  const running = $derived(!bench.ended_at);
  const steps = $derived(bench.steps ?? []);
  const came = $derived(bench.came_to);
  const capital = (s: string) => s.charAt(0).toUpperCase() + s.slice(1);

  export function copyFolder() {
    if (!bench.folder) {
      toasts.show({ title: "Nothing to copy yet: its folder is not made yet." });
      return;
    }
    void copyText(bench.folder, "the bench's folder", toasts);
  }
</script>

<div class="detail">
  <div class="intro">
    <span class="caps"><Icon name="bench" size={14} />Bench</span>
    <h2 class="title">
      {bench.name}
      {#if running}<span class="kdp-chip warn">running</span>{:else if bench.stopped}<span class="kdp-chip">stopped</span>{:else if bench.score !== undefined}<span class="kdp-chip ok">score {bench.score}</span>{:else}<span class="kdp-chip ok">ended</span>{/if}
    </h2>
    <p class="where kdp-num">
      {bench.category ? bench.category + " · " : ""}{duration((bench.ended_at ?? now) - bench.started_at)}{bench.tool_calls ? " · " + plural(bench.tool_calls, "tool call") : ""} · in a folder of its own, in Auto
    </p>
    {#if running && bench.doing}
      <p class="now"><Icon name="spinner" size={14} spin /><em>{bench.doing}</em></p>
    {/if}
    <div class="acts">
      <button type="button" class="kdp-btn" disabled={!bench.folder} title={bench.folder ? undefined : "Its folder is not made yet"} onclick={copyFolder}><Icon name="copy" size={14} />Copy the folder<kbd>C</kbd></button>
      <button type="button" class="kdp-btn ghost" disabled={!bench.folder} title={bench.folder ? undefined : "Its folder is not made yet"} onclick={() => openFile(bench.folder, "reveal", undefined, undefined, toasts)}><Icon name="folder" size={14} />Show the folder</button>
      {#if running}
        <StopButton question={`Stop the bench (${bench.name})?`} bind:armed={stopArmed} onstop={() => runCommand(session, "jobs", "stop bench", toasts)} />
      {/if}
    </div>
  </div>

  <section>
    <h3 class="kdp-caps">The prompt</h3>
    <p class="task">{bench.prompt}</p>
  </section>

  <section>
    <h3 class="kdp-caps">Its folder</h3>
    {#if bench.folder}<p class="folder kdp-mono">{#each bench.folder.split(/(?<=[\\/])/) as part, i (i)}{part}<wbr />{/each}</p>{:else}<p class="dim">not made yet</p>{/if}
  </section>

  <section>
    <h3 class="kdp-caps">What it has done</h3>
    {#if steps.length}
      {#if (bench.tool_calls ?? 0) > steps.length}<p class="dim">{plural((bench.tool_calls ?? 0) - steps.length, "earlier step")} before these</p>{/if}
      <ol class="steps">
        {#each steps as s, i (i)}
          <li class={[s.error && "bad"]}>
            <span class="tool">{s.tool}</span>
            <span class="sum kdp-mono">{s.summary}</span>
            {#if s.auto}<span class="by">by Kyro</span>{/if}
          </li>
        {/each}
      </ol>
    {:else if !running}
      <p class="dim">No steps.</p>
    {:else if bench.doing}
      <!-- what it does now is said once, under the title -->
      <p class="dim">No steps yet.</p>
    {:else}
      <p class="now"><Icon name="spinner" size={14} spin /><em>starting</em></p>
    {/if}
  </section>

  {#if !running}
    <section>
      <h3 class="kdp-caps">What it came to</h3>
      <dl class="came">
        {#if bench.stopped || (bench.outcome && !/^finished/i.test(bench.outcome))}<dt>Outcome</dt><dd class={[bench.stopped ? "warn" : "bad"]}>{capital(bench.outcome || "ended")}</dd>{/if}
        {#if came?.score}<dt>Score</dt><dd>{came.score}</dd>{/if}
        {#if came}
          <dt>Files</dt><dd>{came.files}</dd>
          <dt>Checks</dt><dd>{came.checks}</dd>
          <dt>Last run</dt><dd>{came.last_run}</dd>
        {/if}
      </dl>
    </section>
  {/if}
</div>

<style>
  .detail {
    display: flex;
    flex-direction: column;
    gap: 18px;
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
    color: var(--p-light);
  }
  .title {
    margin: 0;
    display: flex;
    align-items: center;
    gap: 10px;
    font: 600 20px/26px var(--p-display);
    color: var(--p-text);
  }
  .where {
    margin: 0;
    font: 400 13px/18px var(--p-ui);
    color: var(--p-text-2);
  }
  .now {
    margin: 0;
    display: flex;
    align-items: center;
    gap: 8px;
    font: 400 13px/18px var(--p-ui);
    color: var(--p-cyan);
  }
  .now em {
    color: var(--p-text-2);
  }
  .acts {
    display: flex;
    flex-wrap: wrap;
    gap: 8px;
    margin-top: 6px;
  }
  section {
    display: flex;
    flex-direction: column;
    gap: 8px;
  }
  .task {
    margin: 0;
    font: 400 14px/22px var(--p-ui);
    color: var(--p-text);
    white-space: pre-wrap;
    max-width: 72ch;
  }
  .folder {
    margin: 0;
    font-size: 12.5px;
    color: var(--p-text-2);
    /* breaks after a separator (<wbr>), never inside a name */
    overflow-wrap: break-word;
  }
  .dim {
    margin: 0;
    font: 400 13px/18px var(--p-ui);
    color: var(--p-text-3);
  }
  .steps {
    list-style: none;
    margin: 0;
    padding: 0;
    display: flex;
    flex-direction: column;
    gap: 2px;
    max-width: 860px;
  }
  .steps li {
    display: flex;
    align-items: baseline;
    gap: 8px;
    min-height: 26px;
    min-width: 0;
    font: 400 13px/18px var(--p-ui);
    color: var(--p-text-2);
  }
  .tool {
    flex: none;
    min-width: 56px;
    font-weight: 600;
    color: var(--p-text);
  }
  .sum {
    min-width: 0;
    font-size: 12.5px;
    color: var(--p-text);
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .steps li.bad .sum {
    color: var(--p-bad);
  }
  .by {
    flex: none;
    font-size: 12px;
    color: var(--p-text-3);
  }
  .came {
    margin: 0;
    display: grid;
    grid-template-columns: 96px minmax(0, 1fr);
    gap: 6px 12px;
    font: 400 13px/20px var(--p-ui);
    max-width: 860px;
  }
  .came dt {
    color: var(--p-text-3);
  }
  .came dd {
    margin: 0;
    color: var(--p-text);
    min-width: 0;
    overflow-wrap: break-word;
  }
  .came dd.warn {
    color: var(--p-warn);
  }
  .came dd.bad {
    color: var(--p-bad);
  }
</style>
