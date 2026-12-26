<script lang="ts">
  // The compaction bar (design spec 6f): replaces the activity strip while
  // the conversation is compacted: the share done, a bar with its moving
  // light, and the steps (read, think, write the summary). 100% only when
  // done; Esc stops it and nothing changes.
  import Icon from "../../../lib/ui/Icon.svelte";
  import Kbd from "../../../lib/ui/Kbd.svelte";
  import ProgressBar from "../../../lib/ui/ProgressBar.svelte";
  import Spinner from "../../../lib/ui/Spinner.svelte";
  import type { LivePart } from "../../../lib/contract";
  import { elapsed, tokens } from "../format";

  let { c, startedAt, onstop, compact = false }: { c: NonNullable<LivePart["compaction"]>; startedAt?: number; onstop: () => void; compact?: boolean } = $props();

  // its clock ticks while it shows and the window is seen
  let now = $state(Date.now());
  $effect(() => {
    let timer: ReturnType<typeof setInterval> | undefined;
    const run = () => {
      clearInterval(timer);
      timer = undefined;
      if (document.visibilityState !== "visible") return;
      now = Date.now();
      timer = setInterval(() => (now = Date.now()), 1000);
    };
    run();
    document.addEventListener("visibilitychange", run);
    return () => {
      clearInterval(timer);
      document.removeEventListener("visibilitychange", run);
    };
  });

  // Reading is the first tenth, thinking up to 40%, writing the rest by
  // the words written against those expected; never 100% before it ends.
  const share = $derived.by(() => {
    if (c.phase === "reading") return 0.1;
    if (c.phase === "thinking") return 0.4;
    const w = c.expected > 0 ? Math.min(1, c.written / c.expected) : 0;
    return Math.min(0.98, 0.42 + 0.56 * w);
  });
  const steps = $derived([
    { word: c.tokens ? `Read ${tokens(c.tokens)} tokens` : "Read the conversation", state: c.phase === "reading" ? "now" : "done" },
    { word: "Thinking", state: c.phase === "thinking" ? "now" : c.phase === "writing" ? "done" : "todo" },
    {
      word: c.phase === "writing" ? `Writing the summary${c.written ? " · " + tokens(c.written) + " tokens" : ""}` : "Write the summary",
      state: c.phase === "writing" ? "now" : "todo",
    },
  ]);
</script>

<div class="bar kd-unfold" role="status" aria-label="Compacting the conversation">
  <div class="head">
    <span class="mark" aria-hidden="true">◆</span>
    <span class="title">Compacting the conversation</span>
    <span class="pct tnum">{Math.round(share * 100)}%</span>
  </div>
  <ProgressBar value={share} label="Compacting" height={6} brand sweep />
  {#if !compact}
    <div class="steps">
      {#each steps as s (s.word)}
        <span class={["step", s.state]}>
          {#if s.state === "done"}<Icon name="check" size={12} />{:else if s.state === "now"}<Spinner size={12} />{:else}<span class="dot" aria-hidden="true">○</span>{/if}
          {s.word}
        </span>
      {/each}
      <span class="end">
        {#if startedAt}<span class="tnum">{elapsed(now - startedAt)}</span>{/if}
        <button type="button" class="stop" onclick={onstop}>Stop<Kbd keys="Escape" /></button>
      </span>
    </div>
  {/if}
</div>

<style>
  .bar {
    width: 100%;
    max-width: 760px;
    margin: 0 auto;
    display: flex;
    flex-direction: column;
    gap: 6px;
    padding: 4px 0;
  }
  .head {
    display: flex;
    align-items: center;
    gap: 8px;
    font: 600 13px/18px var(--font);
    color: var(--text);
  }
  .mark {
    background: linear-gradient(90deg, var(--brand-a), var(--brand-b));
    -webkit-background-clip: text;
    background-clip: text;
    color: transparent;
  }
  .pct {
    margin-left: auto;
    font-weight: 700;
    color: var(--cyan-text);
  }
  .steps {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 4px 14px;
    font: 400 12px/18px var(--font);
    color: var(--text-2);
  }
  .step {
    display: inline-flex;
    align-items: center;
    gap: 5px;
  }
  .step.done :global(svg) {
    color: var(--ok);
  }
  .step.todo {
    color: var(--text-3);
  }
  .end {
    margin-left: auto;
    display: inline-flex;
    align-items: center;
    gap: 8px;
    color: var(--text-3);
  }
  .stop {
    height: 26px;
    padding: 0 8px;
    border-radius: var(--r-btn);
    border: 1px solid var(--bad-line);
    background: transparent;
    color: var(--bad);
    font: 500 12px/1 var(--font);
    display: inline-flex;
    align-items: center;
    gap: 6px;
  }
</style>
