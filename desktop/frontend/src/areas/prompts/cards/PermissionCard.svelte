<script lang="ts">
  // The permission card (design spec 8g; the terminal's permission box,
  // internal/tui/boxes.go): docked where the message box was. Ask mode's
  // card has three answers (yes, yes and don't ask again, no and what to do
  // instead); an every-time guard (Kyro's own files, a typed password, its
  // sign-ins, outside the sandbox, stopping a program it did not start, a run
  // as another user, a user account, keys on the desktop) has two, never
  // answers itself and says it asks in every mode.
  import type { Snippet } from "svelte";
  import type { Item, Mode, TextOrBlob } from "../../../lib/contract";
  import Icon from "../Icon.svelte";
  import DiffPreview, { pageRows, pageStart } from "./DiffPreview.svelte";
  import { scrollBehind, type Answer, type Gate } from "../held.svelte";
  import {
    checksOf,
    choiceLabel,
    codeSpans,
    commandOf,
    dangerWord,
    isGuard,
    markFirstChange,
    modeWord,
    normSpace,
    parseNumbered,
    permissionHead,
    plural,
    undoLine,
    whyRows,
    workflowGoal,
  } from "../logic";

  let {
    item,
    agent = "",
    mode,
    folder,
    waiting = 0,
    pending = false,
    error = "",
    gate,
    answer,
    cycleMode,
    held,
  }: {
    item: Item<"permission">;
    /** The subagent that asks ("agent 4"), for its role tag. */
    agent?: string;
    mode: Mode;
    folder: string;
    /** Cards waiting behind this one. */
    waiting?: number;
    pending?: boolean;
    error?: string;
    gate: Gate;
    answer: (a: Answer) => void;
    cycleMode: () => void;
    held?: Snippet;
  } = $props();

  const f = $derived(item.fields);
  const guard = $derived(isGuard(f));
  const head = $derived(permissionHead(f));
  const why = $derived(whyRows(f));
  const undo = $derived(guard ? "" : undoLine(f.category));
  const danger = $derived(dangerWord(f.category));
  const goal = $derived(workflowGoal(f));
  const checks = $derived(checksOf(f));
  const cmd = $derived(commandOf(f));
  const options = $derived(f.options ?? []);

  // A change longer than 256 KB comes as a file: its first part until all
  // of it is asked for (Show all lines).
  let fullDiff = $state("");
  const diffText = $derived(fullDiff || textOf(f.preview?.diff));
  const diffBlob = $derived(typeof f.preview?.diff === "object" ? f.preview.diff.blob : "");
  const rows = $derived(diffText ? parseNumbered(diffText) : []);
  const mark = $derived(markFirstChange(rows));
  // The command's row that makes it ask, when the check named a part of it.
  const cmdLines = $derived(cmd.command ? cmd.command.replace(/\r/g, "").split("\n") : []);
  const cmdMark = $derived(markLine(cmdLines, f.detail ?? ""));
  const summaryLines = $derived(!cmd.command && !checks.length && !f.preview && f.summary?.trim() ? f.summary.split("\n") : []);
  const long = $derived(rows.length > 12 || !!diffBlob);

  let sel = $state(0);
  let saying = $state(false);
  let say = $state("");
  let all = $state(false);
  // the first row of the page "Show all lines" shows
  let start = $state(0);
  let root = $state<HTMLElement>();
  let sayInput = $state<HTMLInputElement>();

  $effect(() => {
    if (!all || !diffBlob || fullDiff) return;
    fetch("/kd/blob/" + diffBlob)
      .then((r) => (r.ok ? r.text() : ""))
      .then((t) => (fullDiff = t))
      .catch(() => {});
  });

  function textOf(t: TextOrBlob | undefined): string {
    if (!t) return "";
    return typeof t === "string" ? t : (t.preview ?? "");
  }

  function markLine(lines: string[], detail: string): number {
    const d = normSpace(detail);
    if (!d || lines.length < 2) return -1;
    return lines.findIndex((l) => normSpace(l).includes(d));
  }

  /** Focuses the chosen answer: the host calls it once the card takes keys. */
  export function focusFirst(): void {
    if (saying) sayInput?.focus();
    else root?.querySelector<HTMLElement>('[role="radio"][aria-checked="true"]')?.focus();
  }

  function pick(i: number) {
    const o = options[i];
    if (!o || pending) return;
    sel = i;
    if (o.id === "no") {
      saying = true;
      queueMicrotask(() => sayInput?.focus());
      return;
    }
    answer({ option_id: o.id });
  }

  function click(i: number) {
    if (gate.settling()) return;
    gate.take();
    pick(i);
  }

  function showAll(on: boolean) {
    all = on;
    start = 0;
  }

  function sendNo() {
    if (pending) return;
    answer({ option_id: "no", text: say.trim() });
  }

  /** A key on the card (the host passes keys that reach the window too). */
  export function onkey(e: KeyboardEvent): void {
    if (e.key === "Tab" && e.shiftKey) {
      e.preventDefault();
      cycleMode();
      return;
    }
    // PgUp / PgDn page the preview while it shows all lines; else they
    // scroll the conversation behind the card
    if (all && rows.length > pageRows && (e.key === "PageUp" || e.key === "PageDown") && !e.shiftKey) {
      e.preventDefault();
      start = pageStart(start + (e.key === "PageUp" ? -pageRows : pageRows), rows.length);
      return;
    }
    if (scrollBehind(e)) return;
    if (gate.holding()) {
      gate.hold(e);
      return;
    }
    const inField = e.target instanceof HTMLInputElement;
    if (inField) {
      if (e.key === "Enter") {
        e.preventDefault();
        sendNo();
      } else if (e.key === "Escape") {
        e.preventDefault();
        e.stopPropagation();
        saying = false;
        queueMicrotask(focusFirst);
      }
      return;
    }
    if (e.ctrlKey && (e.key === "o" || e.key === "O")) {
      e.preventDefault();
      showAll(!all);
      return;
    }
    if (e.ctrlKey || e.altKey || e.metaKey) return;
    gate.take();
    switch (e.key) {
      case "ArrowUp":
      case "k":
        e.preventDefault();
        sel = Math.max(0, sel - 1);
        queueMicrotask(focusFirst);
        return;
      case "ArrowDown":
      case "j":
        e.preventDefault();
        sel = Math.min(options.length - 1, sel + 1);
        queueMicrotask(focusFirst);
        return;
      case "Enter":
      case " ":
        e.preventDefault();
        pick(sel);
        return;
      case "Escape":
        e.preventDefault();
        e.stopPropagation();
        if (saying) {
          saying = false;
          queueMicrotask(focusFirst);
        } else if (!pending) answer({ dismiss: true });
        return;
    }
    if (/^[1-9]$/.test(e.key)) {
      const i = Number(e.key) - 1;
      if (i < options.length) {
        e.preventDefault();
        pick(i);
      }
    }
  }
  // Keys on the card: its rows and fields bubble them here.
  $effect(() => {
    const el = root;
    if (!el) return;
    el.addEventListener("keydown", onkey);
    return () => el.removeEventListener("keydown", onkey);
  });
</script>

<div
  role="alertdialog"
  aria-modal="false"
  bind:this={root}
  class="kdp-card warn kd-pop"
  data-kdp="permission"
  aria-labelledby={item.id + "-title"}
  aria-describedby={item.id + "-why"}
  aria-busy={pending}
  tabindex="-1"
>
  <div class="head">
    <span class="head-icon"><Icon name={guard ? "lock" : "shield"} size={18} /></span>
    <div class="head-text">
      <div class="title-row">
        <h2 id={item.id + "-title"}>
          {head.text}{#if head.path}{" "}<span class="path">{head.path}</span>{/if}{#if head.added !== undefined}<span class="dim">{" · "}</span><span class="add">+{head.added}</span>{" "}<span class="del">−{head.removed}</span>{:else if head.lines !== undefined}<span class="dim">{" · " + plural(head.lines, "line", "lines")}</span>{/if}
        </h2>
        {#if guard}<span class="kdp-chip warn caps">ASKED EVERY TIME</span>{/if}
      </div>
      {#if f.sub}<span class="kdp-role">for the {f.sub}{agent ? " · " + agent : ""}</span>{/if}
      {#if guard}<span class="no-again">No “don't ask again” for this kind.</span>{/if}
    </div>
    <div class="head-side">
      {#if waiting > 0}<span class="kdp-chip info">{waiting} more waiting</span>{/if}
      {#if long && (!all || rows.length <= pageRows)}
        <!-- paged, the preview's foot says "Show fewer" (spec 8g) -->
        <button type="button" class="kdp-btn ghost small" aria-pressed={all} onclick={() => showAll(!all)}>{all ? "Show fewer" : "Show all lines"}<kbd>Ctrl O</kbd></button>
      {/if}
    </div>
  </div>

  {#if goal}
    <div class="goal"><span class="dim">Goal</span> · {goal}</div>
  {/if}

  {#if rows.length}
    <DiffPreview {rows} {mark} {all} bind:start onfewer={() => showAll(false)} newFile={!!f.preview?.new_file} label={`The change to ${head.path ?? "the file"}, ${rows.length} rows`} />
  {:else if f.preview?.error}
    <div class="box"><span class="dim">Kyro cannot show this change: {f.preview.error}</span></div>
  {:else if f.preview}
    <div class="box"><span class="dim">no line changes</span></div>
  {:else if cmd.command}
    <div class="box">
      <span class="where">in <code>{cmd.directory || folder}</code></span>
      <div class="cmd">
        {#each cmdLines as line, i (i)}
          <div class="cmd-line"><span class="gutter" aria-label={i === cmdMark ? "the part that makes it ask" : undefined}>{i === cmdMark ? "▸" : ""}</span><code>{line}</code>{#if i === cmdLines.length - 1 && danger}<span class="kdp-chip danger">{danger}</span>{/if}</div>
        {/each}
      </div>
    </div>
  {:else if checks.length}
    <ol class="box checks">
      {#each checks as c, i (i)}
        <li><span class="dim n">{i + 1}</span><code>{c}</code></li>
      {/each}
    </ol>
  {:else if summaryLines.length}
    <div class="box">
      <div class="cmd">
        {#each summaryLines as line, i (i)}<div class="cmd-line"><span class="gutter"></span><code>{line}</code>{#if i === summaryLines.length - 1 && danger}<span class="kdp-chip danger">{danger}</span>{/if}</div>{/each}
      </div>
    </div>
  {/if}

  <div class="rows" id={item.id + "-why"}>
    <span class="dim">Why it asks</span>
    <span>{why.reason}{#if why.detail}<span class="dim">{" · "}</span><code>{why.detail}</code>{/if}</span>
    {#if why.question}
      <span></span><span class="question">{why.question}</span>
    {/if}
    {#if undo}
      <span class="dim">Undo</span><span class="soft">{undo}</span>
    {/if}
  </div>

  <div class="kdp-choices" role="radiogroup" aria-label="Your answer">
    {#each options as o, i (o.id)}
      {#if o.id === "no" && saying}
        <div class="kdp-choice-open">
          <button type="button" class="kdp-choice" role="radio" aria-checked="true" tabindex="-1" onclick={() => sayInput?.focus()}>
            <kbd>{i + 1}</kbd><span class="label">{o.label}</span><span class="kdp-check"><Icon name="check" size={16} /></span>
          </button>
          <div class="kdp-say kd-unfold">
            <label>
              <span class="mark" aria-hidden="true">›</span>
              <span class="sr-only">Tell Kyro what to do instead</span>
              <input bind:this={sayInput} bind:value={say} maxlength="4000" placeholder="Tell Kyro what to do instead" autocomplete="off" spellcheck="true" disabled={pending} />
            </label>
            <span class="hint">Enter sends · Esc back</span>
          </div>
        </div>
      {:else}
        <button
          type="button"
          class="kdp-choice"
          role="radio"
          aria-checked={sel === i}
          tabindex={sel === i ? 0 : -1}
          disabled={pending}
          onclick={() => click(i)}
        >
          <kbd>{i + 1}</kbd>
          <span class="label">{#each codeSpans(choiceLabel(o.label)) as s, j (j)}{#if s.code}<code class="kdp-code">{s.text}</code>{:else}{s.text}{/if}{/each}</span>
          {#if sel === i}<span class="kdp-check"><Icon name="check" size={16} /></span>{/if}
        </button>
      {/if}
    {/each}
  </div>

  {#if error}<div class="kdp-error" role="alert">{error}</div>{/if}

  <div class="kdp-foot">
    <span>↑↓ choose · 1–{options.length} pick · Enter confirm · Esc decline{long ? (all ? " · Ctrl O fewer lines" : " · Ctrl O all lines") : ""}</span>
    {#if guard}
      <span class="mode-text">Mode: <span class={["mode-word", mode]}>{modeWord(mode)}</span> · this kind still asks</span>
    {:else}
      <button type="button" class="kdp-btn ghost small mode" aria-label={`Mode: ${modeWord(mode)}. Shift Tab moves it`} onclick={cycleMode}>
        Mode:<span class={["mode-pill", mode]}>{mode.toUpperCase()}</span><Icon name="chevron-down" size={14} /><kbd>Shift Tab</kbd>
      </button>
    {/if}
  </div>

  {#if held}{@render held()}{/if}
</div>

<style>
  .head {
    display: flex;
    align-items: flex-start;
    gap: 10px;
  }
  .head-icon {
    display: flex;
    padding-top: 2px;
    color: var(--warn);
  }
  .head-text {
    flex: 1;
    min-width: 0;
    display: flex;
    flex-direction: column;
    align-items: flex-start;
    gap: 4px;
  }
  .title-row {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 6px 10px;
  }
  .head-side {
    flex: none;
    display: flex;
    align-items: center;
    gap: 8px;
    margin-top: -3px;
  }
  .no-again {
    font: 400 12.5px/18px var(--font);
    color: var(--text-3);
  }
  .add {
    color: var(--ok);
  }
  .del {
    color: var(--bad);
  }
  .dim {
    color: var(--text-3);
  }
  .soft {
    color: var(--text-2);
  }
  .goal {
    font: 400 13px/20px var(--font);
  }
  code {
    font-family: var(--mono);
    font-size: 12.5px;
  }
  .box {
    background: var(--bg);
    border: 1px solid var(--line);
    border-radius: var(--r-btn);
    padding: 10px 12px;
    display: flex;
    flex-direction: column;
    gap: 6px;
    flex: none;
    margin: 0;
  }
  .where {
    font: 400 12px/16px var(--font);
    color: var(--text-3);
  }
  .where code {
    font-size: 12px;
  }
  .cmd {
    max-height: 240px;
    overflow: auto;
  }
  .cmd-line {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 6px 10px;
    position: relative;
    padding-left: 14px;
  }
  .cmd-line .gutter {
    position: absolute;
    left: 0;
    color: var(--warn);
  }
  .cmd-line code {
    font-size: 13px;
    line-height: 20px;
    color: var(--text);
    white-space: pre-wrap;
    overflow-wrap: anywhere;
  }
  .checks {
    list-style: none;
  }
  .checks li {
    display: flex;
    gap: 10px;
    align-items: baseline;
  }
  .checks .n {
    font: 400 12px var(--mono);
    min-width: 14px;
  }
  .checks code {
    font-size: 13px;
    color: var(--text);
    overflow-wrap: anywhere;
  }
  .rows {
    display: grid;
    grid-template-columns: 96px minmax(0, 1fr);
    gap: 4px 12px;
    font: 400 13px/20px var(--font);
    overflow-wrap: anywhere;
  }
  .question {
    color: var(--text);
  }
  .label {
    flex: 1;
  }
  .mode-text {
    margin-left: auto;
    display: inline-flex;
    align-items: center;
    gap: 6px;
    font: 500 12.5px/18px var(--font);
    color: var(--text-2);
    white-space: nowrap;
  }
  .mode-word {
    font-weight: 700;
    color: var(--text);
  }
  .mode-word.auto {
    color: var(--ok-text);
  }
  .mode-word.bypass {
    background: linear-gradient(90deg, var(--orange), var(--pink), var(--purple));
    -webkit-background-clip: text;
    background-clip: text;
    color: transparent;
  }
  .mode {
    margin-left: auto;
    padding: 0 6px 0 8px;
  }
  .mode-pill {
    height: 18px;
    padding: 0 6px;
    border-radius: 5px;
    background: var(--ask-bg);
    color: var(--text);
    font: 700 10.5px/18px var(--font);
    letter-spacing: 0.06em;
  }
  .mode-pill.auto {
    background: var(--ok-bg);
    color: var(--ok-text);
  }
  .mode-pill.bypass {
    background: var(--bypass-grad);
    color: var(--on-fill);
  }
</style>
