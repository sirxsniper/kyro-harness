<script lang="ts">
  // The Options button (design spec 6a): the one button for every
  // per-session option. It says the mode pill, the main model and the
  // reasoning level, and small marks for a goal, Plan first and another
  // machine; "Connecting…" or "No model chosen" when that is the state.
  import Icon from "../../../lib/ui/Icon.svelte";
  import type { Mode } from "../../../lib/contract";

  let {
    target,
    open,
    mode,
    model,
    effort,
    goal,
    planFirst,
    host,
    state,
    pulse,
  }: {
    /** The popover's id (popovertarget). */
    target: string;
    open: boolean;
    mode: Mode;
    model?: string;
    effort?: string;
    goal: boolean;
    planFirst: boolean;
    host?: string;
    state?: string;
    /** Changes when a call ran unasked: the BYPASS pill pulses once. */
    pulse: number;
  } = $props();

  const pill = $derived(mode === "bypass" ? "BYPASS" : mode === "auto" ? "AUTO" : "ASK");
  const label = $derived(
    `Options for this session: ${pill.toLowerCase()} mode, ${state === "connecting" || state === "starting" ? state : model ? model + ", reasoning " + (effort ?? "default") : "no model chosen"}`,
  );
</script>

<button type="button" class={["opt", { open }]} popovertarget={target} aria-haspopup="dialog" aria-expanded={open} aria-label={label} title="Options (Ctrl .)">
  <Icon name="options" size={16} />
  <span class={["pill", mode]}>{pill}{#key pulse}{#if pulse > 0}<span class="flash kd-pulse" aria-hidden="true"></span>{/if}{/key}</span>
  {#if state === "connecting" || state === "starting"}
    <span class="dim">{state === "starting" ? "Starting…" : "Connecting…"}</span>
  {:else if !model || state === "no_model"}
    <span class="warn">No model chosen</span>
  {:else}
    <span class="model">{model}</span><span class="dot" aria-hidden="true">·</span><span class="effort">{effort ?? "default"}</span>
  {/if}
  {#if goal}<Icon name="target" size={12} class="goal" />{/if}
  {#if planFirst}<span class="plan">· plan first</span>{/if}
  {#if host}<Icon name="host" size={12} class="host" />{/if}
  <Icon name="chevron-up" size={14} class="chev" />
</button>

<style>
  .opt {
    height: 32px;
    display: inline-flex;
    align-items: center;
    gap: 8px;
    padding: 0 8px 0 6px;
    border-radius: 9px;
    border: 1px solid var(--line);
    background: var(--surface-1);
    color: var(--text);
    font: 500 13px/1 var(--font);
    white-space: nowrap;
    min-width: 0;
    max-width: 100%;
  }
  .opt:hover,
  .open {
    background: var(--surface-3);
  }
  .opt > :global(svg) {
    color: var(--text-2);
  }
  .opt > :global(svg.chev) {
    color: var(--text-3);
  }
  .opt > :global(svg.goal) {
    color: var(--light);
  }
  .opt > :global(svg.host) {
    color: var(--warn);
  }
  .pill {
    position: relative;
    overflow: hidden;
    height: 20px;
    padding: 0 7px;
    border-radius: var(--r-status);
    font: 700 10.5px/20px var(--font);
    letter-spacing: 0.06em;
    background: var(--ask-bg);
    color: var(--text);
  }
  .pill.auto {
    background: var(--ok-bg);
    color: var(--ok-text);
  }
  .pill.bypass {
    background: var(--bypass-grad);
    color: var(--on-fill);
  }
  .flash {
    position: absolute;
    inset: 0;
    background: #fff;
    opacity: 0;
  }
  .model {
    overflow: hidden;
    text-overflow: ellipsis;
    min-width: 0;
  }
  .dot {
    color: var(--text-3);
  }
  .effort,
  .plan {
    color: var(--text-2);
  }
  .plan {
    font-weight: 400;
  }
  .dim {
    color: var(--text-3);
  }
  .warn {
    color: var(--warn-text);
  }
</style>
