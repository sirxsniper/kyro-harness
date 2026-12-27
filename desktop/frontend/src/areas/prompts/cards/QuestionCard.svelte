<script lang="ts">
  // "Kyro asks" (design spec 8g; the terminal's question box): a question
  // only the user can answer, docked where the message box was. Up to four
  // options with their meanings, one Recommended (chosen first), and the
  // engine's own last row ("Something else", "Change it", "Keep them"…)
  // that opens a field. The same card asks to approve a plan (with the
  // reviewer's note), to agree a goal's criteria, to change a workflow's
  // checks and to stop a workflow; its header says which.
  import type { Snippet } from "svelte";
  import type { Item } from "../../../lib/contract";
  import Icon from "../Icon.svelte";
  import { scrollBehind, type Answer, type Gate } from "../held.svelte";
  import { firstChoice, questionParts } from "../logic";

  let {
    item,
    waiting = 0,
    pending = false,
    error = "",
    gate,
    answer,
    held,
  }: {
    item: Item<"question">;
    waiting?: number;
    pending?: boolean;
    error?: string;
    gate: Gate;
    answer: (a: Answer) => void;
    held?: Snippet;
  } = $props();

  const f = $derived(item.fields);
  const parts = $derived(questionParts(f));
  const options = $derived(f.options ?? []);
  const own = $derived(f.allow_text !== false);
  const ownLabel = $derived(f.text_label?.trim() || "Something else");
  const ownHint = $derived(f.placeholder?.trim() || "type your own answer");
  const count = $derived(options.length + (own ? 1 : 0));
  const textOnly = $derived(options.length === 0);
  // The question's text around a plan's file, so the file shows as code.
  const qBits = $derived(parts.path ? parts.question.split(parts.path) : [parts.question]);

  let sel = $state(0);
  let saying = $state(false);
  let say = $state("");
  let root = $state<HTMLElement>();
  let sayInput = $state<HTMLInputElement>();
  let seen = "";

  $effect.pre(() => {
    // A new question: its recommended row, or its field when it has no options.
    if (seen === item.id) return;
    seen = item.id;
    sel = firstChoice(f);
    saying = options.length === 0;
    say = "";
  });

  export function focusFirst(): void {
    if (saying) sayInput?.focus();
    else root?.querySelector<HTMLElement>('[role="radio"][aria-checked="true"]')?.focus();
  }

  function pick(i: number) {
    if (pending) return;
    sel = i;
    if (i < options.length) {
      answer({ option_id: options[i].id });
      return;
    }
    saying = true;
    queueMicrotask(() => sayInput?.focus());
  }

  function click(i: number) {
    if (gate.settling()) return;
    gate.take();
    pick(i);
  }

  function sendText() {
    const t = say.trim();
    if (!t || pending) return;
    answer({ text: t.slice(0, f.text_max || 4000) });
  }

  export function onkey(e: KeyboardEvent): void {
    if (e.key === "Tab" && e.shiftKey) {
      // The mode stays as it is while a question waits: asked in every mode.
      e.preventDefault();
      return;
    }
    if (scrollBehind(e)) return;
    if (gate.holding()) {
      gate.hold(e);
      return;
    }
    if (e.target instanceof HTMLInputElement) {
      if (e.key === "Enter") {
        e.preventDefault();
        sendText();
      } else if (e.key === "Escape") {
        e.preventDefault();
        e.stopPropagation();
        if (textOnly) {
          if (!pending) answer({ dismiss: true });
        } else {
          saying = false;
          queueMicrotask(focusFirst);
        }
      }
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
        sel = Math.min(count - 1, sel + 1);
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
        if (!pending) answer({ dismiss: true });
        return;
    }
    if (/^[1-9]$/.test(e.key)) {
      const i = Number(e.key) - 1;
      if (i < count) {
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
  class="kdp-card asks kd-pop"
  data-kdp="question"
  aria-labelledby={item.id + "-q"}
  aria-busy={pending}
  tabindex="-1"
>
  <div class="cap-row">
    <span class="kdp-caption">{parts.caption}</span>
    {#if waiting > 0}<span class="kdp-chip info">{waiting} more waiting</span>{/if}
  </div>
  <h2 id={item.id + "-q"}>
    {#each qBits as bit, i (i)}{bit}{#if i < qBits.length - 1}<code class="path">{parts.path}</code>{/if}{/each}
  </h2>

  {#if parts.note}
    {#if parts.header.toLowerCase() === "plan"}
      <div class="note"><span class="note-icon"><Icon name="agent" size={16} /></span><span>{parts.note}</span></div>
    {:else}
      <p class="more">{parts.note}</p>
    {/if}
  {/if}

  {#if textOnly}
    <div class="kdp-say only">
      <label>
        <span class="mark" aria-hidden="true">›</span>
        <span class="sr-only">Type your answer</span>
        <input bind:this={sayInput} bind:value={say} maxlength={f.text_max || 4000} placeholder="Type your answer" autocomplete="off" disabled={pending} />
      </label>
      <span class="hint">Enter sends · {parts.esc}</span>
    </div>
  {:else}
    <div class="kdp-choices" role="radiogroup" aria-labelledby={item.id + "-q"}>
      {#each options as o, i (o.id)}
        <button
          type="button"
          class="kdp-choice tall"
          role="radio"
          aria-checked={sel === i}
          tabindex={sel === i ? 0 : -1}
          disabled={pending || o.disabled}
          onclick={() => click(i)}
        >
          <kbd>{i + 1}</kbd>
          <span class="kdp-choice-text">
            <span class="kdp-choice-label">{o.label}{#if o.recommended}<span class="kdp-chip ok">Recommended</span>{/if}</span>
            {#if o.description}<span class="kdp-choice-desc">{o.description}</span>{/if}
          </span>
          {#if sel === i}<span class="kdp-check"><Icon name="check" size={16} /></span>{/if}
        </button>
      {/each}
      {#if own}
        {#if saying}
          <div class="kdp-choice-open">
            <button type="button" class="kdp-choice tall" role="radio" aria-checked="true" tabindex="-1" onclick={() => sayInput?.focus()}>
              <kbd>{options.length + 1}</kbd>
              <span class="kdp-choice-text"><span class="kdp-choice-label">{ownLabel}</span></span>
              <span class="kdp-check"><Icon name="check" size={16} /></span>
            </button>
            <div class="kdp-say kd-unfold">
              <label>
                <span class="mark" aria-hidden="true">›</span>
                <span class="sr-only">{ownLabel}: {ownHint}</span>
                <input bind:this={sayInput} bind:value={say} maxlength={f.text_max || 4000} placeholder={ownHint} autocomplete="off" disabled={pending} />
              </label>
              <span class="hint">Enter sends · Esc back</span>
            </div>
          </div>
        {:else}
          <button
            type="button"
            class="kdp-choice tall"
            role="radio"
            aria-checked={sel === options.length}
            tabindex={sel === options.length ? 0 : -1}
            disabled={pending}
            onclick={() => click(options.length)}
          >
            <kbd>{options.length + 1}</kbd>
            <span class="kdp-choice-text"><span class="kdp-choice-label">{ownLabel}</span><span class="kdp-choice-desc">{ownHint}</span></span>
            {#if sel === options.length}<span class="kdp-check"><Icon name="check" size={16} /></span>{/if}
          </button>
        {/if}
      {/if}
    </div>
  {/if}

  {#if error}<div class="kdp-error" role="alert">{error}</div>{/if}

  {#if !textOnly}
    <div class="kdp-foot"><span>↑↓ choose · 1–{count} pick · Enter confirm · {parts.esc}</span></div>
  {/if}

  {#if held}{@render held()}{/if}
</div>

<style>
  .cap-row {
    display: flex;
    align-items: center;
    gap: 8px;
  }
  .cap-row .kdp-chip {
    margin-left: auto;
  }
  .path {
    font: 500 14px var(--mono);
  }
  .note {
    display: flex;
    gap: 10px;
    align-items: flex-start;
    padding: 10px 12px;
    border-radius: var(--r-card);
    background: var(--surface-1);
    border: 1px solid var(--line-soft);
    font: 400 13px/20px var(--font);
    color: var(--text-2);
  }
  .note-icon {
    display: flex;
    padding-top: 2px;
    color: var(--purple);
  }
  .more {
    margin: 0;
    font: 400 13px/20px var(--font);
    color: var(--text-2);
    white-space: pre-wrap;
  }
  .kdp-say.only {
    padding: 0;
  }
</style>
