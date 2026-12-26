<script lang="ts">
  // The activity strip (design spec 6f): what Kyro is doing now, the turn's
  // time, and Show thinking, Answer now and Stop. It exists only while a
  // turn runs, so its one-second clock ticks only then, and rests while the
  // window is hidden.
  import Icon from "../../../lib/ui/Icon.svelte";
  import Kbd from "../../../lib/ui/Kbd.svelte";
  import ProgressBar from "../../../lib/ui/ProgressBar.svelte";
  import Spinner from "../../../lib/ui/Spinner.svelte";
  import { elapsed } from "../format";
  import { host } from "../host.svelte";

  let {
    text,
    speed,
    startedAt,
    answerNow,
    answering,
    stopping,
    showThinking,
    onthinking,
    onanswer,
    onstop,
  }: {
    text: string;
    /** "42.1 tok/s" while it writes or thinks. */
    speed?: string;
    startedAt?: number;
    /** A Kyro console reply thinks: Answer now is offered. */
    answerNow: boolean;
    answering: boolean;
    stopping: boolean;
    /** The window folds thinking: offer Show thinking. */
    showThinking: boolean;
    onthinking: () => void;
    onanswer: () => void;
    onstop: () => void;
  } = $props();

  let now = $state(Date.now());

  $effect(() => {
    let timer: ReturnType<typeof setInterval> | undefined;
    const run = () => {
      clearInterval(timer);
      timer = undefined;
      if (document.visibilityState === "visible") {
        now = Date.now();
        timer = setInterval(() => (now = Date.now()), 1000);
      }
    };
    run();
    document.addEventListener("visibilitychange", run);
    return () => {
      clearInterval(timer);
      document.removeEventListener("visibilitychange", run);
    };
  });

  // "Loading Nova on the console · 40%": a model load shows its bar.
  const load = $derived(/^Loading .*?(\d{1,3})%/.exec(text));
  const waitingLoad = $derived(/^Loading /.test(text));
  const took = $derived(startedAt ? elapsed(now - startedAt) : "");
</script>

<div class="strip kd-unfold" role="status">
  <div class="row">
    <Spinner size={14} />
    <span class="word"
      >{stopping ? "Stopping…" : text}<span class="shine kd-shimmer" aria-hidden="true"></span></span>
    {#if speed && !stopping}<span class="meta tnum">{speed}</span>{/if}
    {#if waitingLoad}
      <span class="meta">Esc stops waiting</span>
    {:else if took}
      <span class="meta tnum">turn {took}</span>
    {/if}
    <span class="acts">
      {#if showThinking && !waitingLoad}
        <button type="button" class="ghost" onclick={onthinking}><Icon name="thinking" size={14} />Show thinking<Kbd keys={host.prefs?.keys?.thinking || "Ctrl+T"} /></button>
      {/if}
      {#if answerNow || answering}
        <button type="button" class="secondary" aria-disabled={answering ? "true" : undefined} onclick={() => !answering && onanswer()}
          ><Icon name="bolt" size={14} />{answering ? "Answering now" : "Answer now"}{#if !answering}<Kbd keys="Ctrl+S" />{/if}</button>
      {/if}
      <button type="button" class="danger" onclick={onstop} aria-disabled={stopping ? "true" : undefined}><Icon name="stop" size={12} />Stop<Kbd keys="Escape" /></button>
    </span>
  </div>
  {#if load}
    <ProgressBar value={Number(load[1]) / 100} label={text} color="var(--cyan)" />
  {/if}
</div>

<style>
  .strip {
    width: 100%;
    max-width: 760px;
    margin: 0 auto;
    display: flex;
    flex-direction: column;
    gap: 4px;
  }
  .row {
    height: 32px;
    display: flex;
    align-items: center;
    gap: 10px;
    font: 500 13px/18px var(--font);
    color: var(--text);
    min-width: 0;
  }
  .word {
    position: relative;
    overflow: hidden;
    display: inline-block;
    white-space: nowrap;
    text-overflow: ellipsis;
    min-width: 0;
  }
  .shine {
    position: absolute;
    top: 0;
    bottom: 0;
    left: 0;
    width: 40%;
    transform: translateX(-120%);
    background: linear-gradient(90deg, transparent, rgba(227, 232, 242, 0.35), transparent);
    pointer-events: none;
  }
  .meta {
    color: var(--text-3);
    font-weight: 400;
    white-space: nowrap;
  }
  .acts {
    margin-left: auto;
    display: flex;
    gap: 6px;
    flex: none;
  }
  .acts button {
    height: 28px;
    padding: 0 10px;
    border-radius: var(--r-btn);
    font: 500 12.5px/1 var(--font);
    display: inline-flex;
    align-items: center;
    gap: 6px;
    white-space: nowrap;
  }
  .ghost {
    border: 0;
    background: transparent;
    color: var(--text-2);
  }
  .ghost:hover {
    background: var(--surface-3);
    color: var(--text);
  }
  .secondary {
    border: 1px solid var(--line);
    background: var(--surface-3);
    color: var(--text);
  }
  .secondary[aria-disabled="true"] {
    opacity: 0.6;
  }
  .danger {
    border: 1px solid var(--bad-line);
    background: transparent;
    color: var(--bad);
  }
  .danger:hover {
    background: var(--full-bg);
  }
  @media (max-width: 720px) {
    .acts :global(kbd) {
      display: none;
    }
  }
</style>
