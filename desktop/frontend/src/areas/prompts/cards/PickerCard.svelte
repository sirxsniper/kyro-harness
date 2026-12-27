<script lang="ts">
  // A picker the engine opened (a model, a setting's values, sessions to
  // resume, a server preset…) when no other part of the window draws it:
  // its rows in their groups, typing filters them, the picker's own keys as
  // buttons for the chosen row, and no Cancel when it must be answered.
  import type { Snippet } from "svelte";
  import type { Item, PromptOption } from "../../../lib/contract";
  import Icon from "../Icon.svelte";
  import { scrollBehind, type Answer, type Gate } from "../held.svelte";
  import { filterRows, titleLines } from "../logic";

  let {
    item,
    pending = false,
    error = "",
    gate,
    answer,
    held,
    command,
  }: {
    item: Item<"picker">;
    pending?: boolean;
    error?: string;
    gate: Gate;
    answer: (a: Answer) => void;
    held?: Snippet;
    /** Closes the picker and runs a command (the bench with the prompt typed in its card). */
    command?: (name: string, args: string) => void;
  } = $props();

  const most = 200;
  const f = $derived(item.fields);
  const title = $derived(titleLines(f.title));
  const all = $derived(f.options ?? []);
  const filtering = $derived(!!f.filter || all.length > 12);
  let query = $state("");
  const rows = $derived(filterRows(all, query));
  const shown = $derived(rows.slice(0, most));
  let sel = $state("");
  let list = $state<HTMLElement>();
  let root = $state<HTMLElement>();
  let filterInput = $state<HTMLInputElement>();
  let seen = "";

  $effect.pre(() => {
    if (seen === item.id) return;
    seen = item.id;
    sel = f.selected ?? all.find((o) => o.current)?.id ?? all[0]?.id ?? "";
    query = "";
  });

  // The chosen row stays one that shows.
  $effect.pre(() => {
    if (shown.length && !shown.some((r) => r.id === sel)) sel = shown[0].id;
  });

  export function focusFirst(): void {
    if (filtering) filterInput?.focus();
    else list?.querySelector<HTMLElement>('[aria-selected="true"]')?.focus();
  }

  function choose(o: PromptOption, action?: string) {
    if (pending || o.disabled) return;
    answer(action ? { option_id: o.id, action } : { option_id: o.id });
  }

  function click(o: PromptOption) {
    if (gate.settling()) return;
    gate.take();
    sel = o.id;
    choose(o);
  }

  function move(by: number) {
    const i = shown.findIndex((r) => r.id === sel);
    const n = shown.length;
    if (!n) return;
    let j = i < 0 ? 0 : i + by;
    j = f.wrap ? (j + n) % n : Math.max(0, Math.min(n - 1, j));
    sel = shown[j].id;
    queueMicrotask(() => list?.querySelector<HTMLElement>(`[data-id="${CSS.escape(sel)}"]`)?.scrollIntoView({ block: "nearest" }));
  }

  function dismiss() {
    if (!f.required && !pending) answer({ dismiss: true });
  }

  // The bench (design spec 8h, "Bench: pick a test, or type your own
  // prompt"): a field for your own prompt, and Cancel · Run the bench.
  // Run the bench runs the prompt typed, else the test chosen.
  const bench = $derived(/^Bench:/.test(title.title) && !!command);
  let own = $state("");
  function runBench() {
    if (pending) return;
    const p = own.trim();
    if (p) {
      command?.("bench", p);
      return;
    }
    const o = all.find((r) => r.id === sel);
    if (o) choose(o);
  }

  export function onkey(e: KeyboardEvent): void {
    if (scrollBehind(e)) return;
    if (gate.holding() && !(e.target instanceof HTMLInputElement)) {
      gate.hold(e);
      return;
    }
    gate.take();
    switch (e.key) {
      case "ArrowUp":
        e.preventDefault();
        move(-1);
        return;
      case "ArrowDown":
        e.preventDefault();
        move(1);
        return;
      case "PageUp":
        e.preventDefault();
        move(-8);
        return;
      case "PageDown":
        e.preventDefault();
        move(8);
        return;
      case "Enter": {
        e.preventDefault();
        if (bench && e.target instanceof HTMLInputElement && e.target.dataset.own !== undefined) {
          runBench();
          return;
        }
        const o = shown.find((r) => r.id === sel);
        if (o) choose(o);
        return;
      }
      case "Escape":
        e.preventDefault();
        e.stopPropagation();
        if (query) query = "";
        else dismiss();
        return;
    }
    if (filtering && !(e.target instanceof HTMLInputElement) && e.key.length === 1 && !e.ctrlKey && !e.metaKey && !e.altKey) {
      filterInput?.focus();
    }
  }

  const groups = $derived(groupRows(shown));

  function groupRows(rs: PromptOption[]): { name: string; rows: PromptOption[] }[] {
    const out: { name: string; rows: PromptOption[] }[] = [];
    for (const r of rs) {
      const g = r.group ?? "";
      const last = out[out.length - 1];
      if (last && last.name === g) last.rows.push(r);
      else out.push({ name: g, rows: [r] });
    }
    return out;
  }
  // Keys on the card: its rows and fields bubble them here.
  $effect(() => {
    const el = root;
    if (!el) return;
    el.addEventListener("keydown", onkey);
    return () => el.removeEventListener("keydown", onkey);
  });
</script>

<div role="dialog" aria-modal="false" bind:this={root} class="kdp-card kd-pop" data-kdp="picker" aria-labelledby={item.id + "-t"} aria-busy={pending} tabindex="-1">
  <div class="head">
    <h2 id={item.id + "-t"}>{title.title}</h2>
    {#if !f.required}<button type="button" class="kdp-btn icon" aria-label="Close" onclick={dismiss}><Icon name="close" size={14} /></button>{/if}
  </div>
  {#each title.more as line, i (i)}<p class="more">{line}</p>{/each}
  {#if f.note}<p class="more">{f.note}</p>{/if}

  {#if filtering}
    <label class="filter">
      <Icon name="search" size={14} />
      <span class="sr-only">Filter the rows</span>
      <input bind:this={filterInput} bind:value={query} placeholder="Type to filter" autocomplete="off" spellcheck="false" aria-controls={item.id + "-list"} />
    </label>
  {/if}

  <div class="list" id={item.id + "-list"} role="listbox" aria-label={title.title} bind:this={list}>
    {#each groups as g, gi (gi)}
      {#if g.name}<div class="group" role="presentation">{g.name}</div>{/if}
      {#each g.rows as o (o.id)}
        <button
          type="button"
          role="option"
          id={item.id + "-" + o.id}
          data-id={o.id}
          class={["row", o.description && "two"]}
          aria-selected={sel === o.id}
          aria-disabled={o.disabled || undefined}
          tabindex={sel === o.id ? 0 : -1}
          disabled={pending}
          onclick={() => click(o)}
          onfocus={() => (sel = o.id)}
          title={o.description && o.description.length > 120 ? o.description : undefined}
        >
          <span class="label">{o.label}</span>
          {#if o.current}<span class="current">Current</span>{/if}
          {#if sel === o.id}<span class="check"><Icon name="check" size={14} /></span>{/if}
          {#if o.description}<span class="desc">{o.description}</span>{/if}
        </button>
      {/each}
    {:else}
      <div class="empty">Nothing matches “{query}”.</div>
    {/each}
    {#if rows.length > most}<div class="empty">{rows.length - most} more: type to narrow the list.</div>{/if}
  </div>

  {#if bench}
    <label class="filter own">
      <Icon name="text" size={14} />
      <span class="sr-only">Your own prompt</span>
      <input bind:value={own} data-own placeholder="Type your own prompt" autocomplete="off" spellcheck="false" disabled={pending} />
    </label>
  {/if}

  {#if error}<div class="kdp-error" role="alert">{error}</div>{/if}

  <div class="kdp-foot">
    <span>↑↓ choose · Enter picks{f.required ? "" : " · Esc closes"}{filtering ? " · type to filter" : ""}</span>
    {#if f.actions?.length}
      <span class="actions">
        {#each f.actions as a (a.id)}
          <button type="button" class="kdp-btn small" disabled={pending || !sel} onclick={() => { const o = all.find((r) => r.id === sel); if (o) choose(o, a.id); }}>{a.label}</button>
        {/each}
      </span>
    {:else if bench}
      <span class="actions">
        <button type="button" class="kdp-btn small" disabled={pending} onclick={dismiss}>Cancel</button>
        <button type="button" class="kdp-btn primary small" disabled={pending || (!own.trim() && !sel)} onclick={runBench}>Run the bench</button>
      </span>
    {/if}
  </div>
  {#if held}{@render held()}{/if}
</div>

<style>
  .head {
    display: flex;
    align-items: flex-start;
    gap: 8px;
  }
  .head h2 {
    flex: 1;
  }
  .more {
    margin: 0;
    color: var(--text-2);
    white-space: pre-wrap;
  }
  .filter {
    display: flex;
    align-items: center;
    gap: 8px;
    height: 32px;
    padding: 0 10px;
    border-radius: var(--r-btn);
    border: 1px solid var(--line-strong);
    background: var(--bg);
    color: var(--text-3);
  }
  .filter input {
    flex: 1;
    min-width: 0;
    border: 0;
    background: transparent;
    color: var(--text);
    font: 400 13px var(--font);
    outline: none;
  }
  .list {
    display: flex;
    flex-direction: column;
    gap: 1px;
    max-height: min(320px, 40vh);
    overflow-y: auto;
    overscroll-behavior: contain;
    margin: 0 -6px;
    padding: 0 6px;
  }
  .group {
    font: 600 11px/16px var(--font);
    letter-spacing: 0.06em;
    text-transform: uppercase;
    color: var(--text-3);
    padding: 8px 10px 4px;
  }
  /* A row keeps its own height in the list's column (it never shrinks to
     fit the list), and a row off screen is laid out as one with a line of
     description until it has been drawn once. */
  .row {
    flex: none;
    display: flex;
    flex-wrap: wrap;
    align-items: baseline;
    gap: 2px 10px;
    min-height: 36px;
    padding: 8px 10px;
    border: 0;
    border-radius: 7px;
    background: transparent;
    color: var(--text);
    text-align: left;
    font: 400 13px/18px var(--font);
    width: 100%;
    /* the list scrolls: a row keeps its own height (shrunk to its 36 px
       minimum, a long description was cut off) */
    flex: none;
    content-visibility: auto;
    contain-intrinsic-size: auto 54px;
  }
  .row.two {
    contain-intrinsic-size: auto 54px;
  }
  .row:hover,
  .row[aria-selected="true"] {
    background: var(--surface-3);
  }
  /* The ring inside the row: the list's scroll box cut its top and bottom. */
  .row:focus-visible {
    outline-offset: -2px;
  }
  .row[aria-disabled="true"] {
    opacity: 0.55;
  }
  .label {
    font-weight: 500;
  }
  .current {
    font: 500 12px var(--font);
    color: var(--text-3);
  }
  /* A long description (a bench test's prompt) shows its first two lines;
     the whole text is the row's tooltip. */
  .desc {
    flex-basis: 100%;
    font: 400 12.5px/18px var(--font);
    color: var(--text-2);
    display: -webkit-box;
    -webkit-box-orient: vertical;
    -webkit-line-clamp: 2;
    line-clamp: 2;
    overflow: hidden;
  }
  .check {
    margin-left: auto;
    color: var(--cyan);
    align-self: center;
  }
  .empty {
    padding: 8px 10px;
    color: var(--text-3);
  }
  .actions {
    margin-left: auto;
    display: inline-flex;
    flex-wrap: wrap;
    gap: 8px;
  }
</style>
