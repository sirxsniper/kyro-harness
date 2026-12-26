<script lang="ts">
  // The thinking fold (design spec 4): by prefs.thinking. Collapsed shows
  // one line for thoughts of 10 s or more ("Thought for 12.4s") and opens
  // on a click or Ctrl T (live too); Full shows it open and dimmed; Hidden
  // shows nothing. A live thought ends with the caret.
  import { untrack } from "svelte";
  import { Icon } from "../../lib/ui";
  import { getApp } from "../shell/app.svelte";
  import { thoughtShows } from "./thinking";

  let {
    text,
    done,
    tookMs,
    last = false,
    userOpen = $bindable(),
    shown = false,
  }: {
    text: string;
    done: boolean;
    tookMs?: number;
    last?: boolean;
    /** Opened or closed by the user (undefined: as Show thinking says); the reply reads it to leave no room for a thought that shows nothing. */
    userOpen?: boolean;
    /** The fold shows whatever the thought's length (a reply with no words but this thought). */
    shown?: boolean;
  } = $props();
  const app = getApp();
  const mode = $derived(app.prefs.thinking ?? "collapsed");
  // Ctrl T opens (and closes) the newest thought, live and in full.
  let toggledAt = app.thinkingOpen;
  $effect(() => {
    const t = app.thinkingOpen;
    if (t !== toggledAt) {
      toggledAt = t;
      if (last) userOpen = !(userOpen ?? mode === "full");
    }
  });
  // a new Show thinking choice applies to every thought again
  let modeSeen = untrack(() => mode);
  $effect(() => {
    if (mode !== modeSeen) {
      modeSeen = mode;
      userOpen = undefined;
    }
  });
  const open = $derived(userOpen ?? mode === "full");
  const secs = $derived(tookMs ? (tookMs / 1000).toFixed(1) + "s" : "");
  const lines = $derived(text.split("\n").filter((l) => l.trim()));
  const big = $derived(text.length > 16384);
  // live: its newest lines (the rest counted above); finished: all of it,
  // the middle of a very long one left out
  const shownLines = $derived(!done && mode !== "full" ? lines.slice(-3) : big ? [...lines.slice(0, 40), "[… the middle of this thought is left out …]", ...lines.slice(-40)] : lines);
  const earlier = $derived(!done && mode !== "full" ? lines.length - shownLines.length : 0);
  const visible = $derived(thoughtShows(mode, text, done, tookMs, userOpen, shown));
</script>

{#if visible}
  {#if !open}
    <button type="button" class="fold" aria-expanded="false" onclick={() => (userOpen = true)}>
      <Icon name="thinking" size={14} />
      <span>{done ? (secs ? `Thought for ${secs}` : "Thought") : "Thinking"}</span>
      <Icon name="chevron-right" size={14} />
    </button>
  {:else}
    <div class={["open", "kd-unfold", { dim: mode === "full" }]}>
      <button type="button" class="hd" aria-expanded="true" onclick={() => (userOpen = false)}>
        {done ? (secs ? `Thought for ${secs}` : "Thought") : "Thinking"}{earlier > 0 ? ` · ${earlier} earlier line${earlier === 1 ? "" : "s"} above` : ""}
        <Icon name="chevron-down" size={12} />
      </button>
      {#each shownLines as l, i (i)}
        <p>{l}{#if !done && i === shownLines.length - 1}<span class="caret kd-caret" aria-hidden="true"></span>{/if}</p>
      {/each}
    </div>
  {/if}
{/if}

<style>
  .fold {
    align-self: flex-start;
    display: inline-flex;
    align-items: center;
    gap: 8px;
    height: 28px;
    padding: 0 10px 0 8px;
    margin-left: -8px;
    border: 0;
    border-radius: 8px;
    background: transparent;
    color: var(--text-3);
    font: 500 13px var(--font);
  }
  .fold:hover {
    background: var(--surface-1);
    color: var(--text-2);
  }
  .open {
    display: flex;
    flex-direction: column;
    gap: 6px;
    padding: 4px 0 4px 14px;
    border-left: 1px dashed var(--line);
    font: italic 400 13.5px/21px var(--font);
    color: var(--text-2);
    max-width: 72ch;
  }
  .dim {
    opacity: 0.8;
  }
  .hd {
    align-self: flex-start;
    display: inline-flex;
    align-items: center;
    gap: 6px;
    border: 0;
    background: transparent;
    padding: 0;
    font: 500 12px var(--font);
    font-style: normal;
    color: var(--text-3);
  }
  p {
    margin: 0;
    white-space: pre-wrap;
    overflow-wrap: anywhere;
  }
  .caret {
    display: inline-block;
    width: 2px;
    height: 16px;
    margin-left: 2px;
    vertical-align: -3px;
    background: var(--cyan);
  }
</style>
