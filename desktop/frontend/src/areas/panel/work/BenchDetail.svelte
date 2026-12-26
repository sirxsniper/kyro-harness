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

  export function copyFolder() {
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
      <button type="button" class="kdp-btn" onclick={copyFolder}><Icon name="copy" size={14} />Copy the folder<kbd>C</kbd></button>
      <button type="button" class="kdp-btn ghost" onclick={() => openFile(bench.folder, "reveal", undefined, undefined, toasts)}><Icon name="folder" size={14} />Show the folder</button>
      {#if running}
        <StopButton question={`Stop the bench (${bench.name})?`} bind:armed={stopArmed} onstop={() => runCommand(session, "jobs", "stop bench", toasts)} />
      {/if}
    </div>
  </div>

  <section>
    <h3 class="kdp-caps">Its prompt</h3>
    <p class="task">{bench.prompt}</p>
  </section>

  <section>
    <h3 class="kdp-caps">Its folder</h3>
    <p class="folder kdp-mono">{bench.folder}</p>
  </section>

  {#if !running}
    <section>
      <h3 class="kdp-caps">How it ended</h3>
      <p class="task">{bench.outcome || "ended"}</p>
      <p class="dim">The result card in the conversation has the score's parts, what it made and its report.</p>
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
    overflow-wrap: anywhere;
  }
  .dim {
    margin: 0;
    font: 400 13px/18px var(--p-ui);
    color: var(--p-text-3);
  }
</style>
