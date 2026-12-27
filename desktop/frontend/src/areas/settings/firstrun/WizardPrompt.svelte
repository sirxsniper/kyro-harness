<script lang="ts">
  // One of the engine's first-run prompts drawn as a wizard page (spec 8k):
  // the ways to connect as cards, a provider list, an address or key field,
  // the device-code sign-in, the model list, the two modes as big cards.
  // Each answer is the engine's own (answer with the option's id or text).
  import { untrack } from "svelte";
  import type { Backend, Item, PromptOption } from "../../../lib/contract";
  import type { Place } from "../../../lib/ui/kept";
  import Icon from "../ui/Icon.svelte";
  import Tile from "../ui/Tile.svelte";
  import SignInBox from "../prompts/SignInBox.svelte";
  import { splitTitle } from "../prompts/text";
  import { findOption } from "../engine.svelte";
  import { choiceIcon } from "./steps";

  type Answer = { option_id?: string; action?: string; text?: string; dismiss?: boolean };
  // place: the app's folder, for where a sign-in is kept.
  let { item, backend, onanswer, place }: { item: Item; backend: Backend; onanswer: (a: Answer) => void; place?: Place } = $props();

  type F = {
    title?: string;
    label?: string;
    text?: string;
    hint?: string;
    note?: string;
    mask?: boolean;
    value?: string;
    text_max?: number;
    options?: PromptOption[];
    selected?: string;
    filter?: boolean;
    required?: boolean;
    allow_text?: boolean;
    text_label?: string;
    placeholder?: string;
  };
  const f = $derived(item.fields as F);
  const head = $derived(splitTitle(f.title ?? f.label ?? f.text ?? ""));
  const options = $derived(f.options ?? []);
  const kind = $derived.by(() => {
    if (item.kind !== "picker") return item.kind;
    const t = f.title ?? "";
    if (/^Sign in to your Kyro console/.test(t)) return "signin";
    if (/^How much should Kyro ask/.test(t)) return "mode";
    if (options.some((o) => /^A cloud provider$/.test(o.label)) && options.some((o) => /^Kyro$/.test(o.label))) return "connect";
    return "list";
  });

  let chosen = $state("");
  let text = $state("");
  let filter = $state("");
  let shown = "";
  $effect.pre(() => {
    if (item.id === shown) return;
    shown = item.id;
    untrack(() => {
      chosen = f.selected ?? options.find((o) => o.current)?.id ?? (kind === "connect" ? "" : (options[0]?.id ?? ""));
      text = (item.kind === "field" && !f.mask && f.value) || "";
      filter = "";
    });
  });

  const list = $derived.by(() => {
    const q = filter.trim().toLowerCase();
    return q ? options.filter((o) => (o.label + " " + (o.description ?? "") + " " + (o.group ?? "")).toLowerCase().includes(q)) : options;
  });

  // "Signed in as Daniel (owner), 1 model. Name this server": what just
  // happened as a status line, the question as the page's title.
  const done = $derived.by(() => {
    const m = /^((?:Signed in as|Connected)\b.*?)\.\s+(Name this server.*)$/i.exec(head.title.trim());
    return m ? { line: m[1].replace(/,\s*(\d+ models?)$/, " · $1"), ask: m[2] } : undefined;
  });
  const title = $derived(
    kind === "connect"
      ? "Connect a server"
      : kind === "mode"
        ? "How much should Kyro ask you?"
        : (done?.ask ?? head.title.replace(/^Welcome to .*?\. /, "")),
  );
  // The two modes in the design's sentences (spec 8k), the engine's own words for any other.
  const modeLines: Record<string, string> = {
    Ask: "Reads freely; asks before every edit and any command that can change something.",
    Auto: "Free hand in the project; asks before deleting, pushing, stopping or system changes.",
  };

  function go(id = chosen) {
    if (id) onanswer({ option_id: id });
  }

  function radioKey(e: KeyboardEvent, ids: string[]) {
    const i = ids.indexOf(chosen);
    const n = e.key === "ArrowDown" || e.key === "ArrowRight" ? Math.min(ids.length - 1, i + 1) : e.key === "ArrowUp" || e.key === "ArrowLeft" ? Math.max(0, i - 1) : -1;
    if (n < 0) return;
    e.preventDefault();
    chosen = ids[n];
    queueMicrotask(() => (e.currentTarget as HTMLElement | null)?.querySelector<HTMLElement>(`[data-id="${ids[n]}"]`)?.focus());
  }

  const again = $derived(findOption(options, "Open the page again"));
  const stop = $derived(findOption(options, "Stop"));
</script>

<div class="wp">
  {#if done}<p class="done"><Icon name="check" size={16} />{done.line}</p>{/if}
  <h2 class="h">{title}</h2>
  {#if kind === "signin"}
    <SignInBox title={f.title ?? ""} {backend} {place} />
    <div class="nav">
      {#if stop}<button type="button" class="btn" onclick={() => go(stop.id)}>Stop</button>{/if}
      {#if again}<button type="button" class="btn" onclick={() => go(again.id)}><Icon name="external" size={14} />Open the page again</button>{/if}
    </div>
  {:else if kind === "connect" || kind === "mode"}
    {#if kind === "connect" && head.body}<p class="lead">{head.body}</p>{/if}
    <div
      class={["cards", { two: kind === "mode" }]}
      role="radiogroup"
      tabindex="-1"
      aria-label={kind === "mode" ? "How much to ask" : "Where your models run"}
      onkeydown={(e) => radioKey(e, options.map((o) => o.id))}>
      {#each options as o (o.id)}
        <button
          type="button"
          role="radio"
          data-id={o.id}
          aria-checked={chosen === o.id}
          tabindex={chosen === o.id || (!chosen && o === options[0]) ? 0 : -1}
          class={["choice", { big: kind === "mode" }]}
          onclick={() => (chosen = o.id)}
          ondblclick={() => go(o.id)}>
          {#if kind === "connect"}
            <span class="ci" aria-hidden="true">
              {#if choiceIcon(o.label) === "tile"}<Tile size={22} />{:else}<Icon name={choiceIcon(o.label) as "server" | "cloud" | "globe"} size={20} />{/if}
            </span>
          {/if}
          <span class="ct">
            <span class="cl">{o.label === "Kyro" ? "Kyro" : o.label}{#if /on this computer$/.test(o.label)}<span class="chip ok">Found running</span>{/if}</span>
            {#if kind === "mode" && modeLines[o.label]}<span class="cd">{modeLines[o.label]}</span>{:else if o.description}<span class="cd">{o.description}</span>{/if}
          </span>
          <span class="radio" aria-hidden="true"></span>
        </button>
      {/each}
    </div>
    {#if kind === "mode"}
      <p class="note"><Icon name="info" size={14} />Bypass is for one session at a time: Shift Tab or Options. Shift Tab changes the mode any time.</p>
    {:else if f.note}<p class="note"><Icon name="info" size={14} />{f.note}</p>{/if}
    <div class="nav">
      {#if !f.required}<button type="button" class="btn" onclick={() => onanswer({ dismiss: true })}>Back</button>{/if}
      <button type="button" class="btn primary" disabled={!chosen} onclick={() => go()}>Continue</button>
    </div>
  {:else if kind === "list"}
    {#if head.body}<p class="lead">{head.body}</p>{/if}
    <!-- the filter scrolls with the rows (sticky on top), so both keep one width beside the scrollbar -->
    <div class="listbox">
      {#if f.filter || options.length > 8}
        <label class="flt">
          <Icon name="search" />
          <span class="sr">Filter</span>
          <input type="search" placeholder="Type to filter" bind:value={filter} />
        </label>
      {/if}
      <div class="rows" role="radiogroup" tabindex="-1" aria-label={title} onkeydown={(e) => radioKey(e, list.map((o) => o.id))}>
        {#each list as o, i (o.id)}
          {#if o.group && o.group !== list[i - 1]?.group}<div class="grp">{o.group}</div>{/if}
          <button
            type="button"
            role="radio"
            data-id={o.id}
            aria-checked={chosen === o.id}
            aria-disabled={o.disabled ? "true" : undefined}
            tabindex={chosen === o.id ? 0 : -1}
            class="rowc"
            onclick={() => !o.disabled && (chosen = o.id)}
            ondblclick={() => !o.disabled && go(o.id)}>
            <span class="ct"><span class="cl">{o.label}</span>{#if o.description}<span class="cd">{o.description}</span>{/if}</span>
            {#if o.current}<span class="cur">Current</span>{/if}
            {#if o.recommended}<span class="chip ok">Recommended</span>{/if}
            <span class="radio" aria-hidden="true"></span>
          </button>
        {:else}
          <p class="note">Nothing matches.</p>
        {/each}
      </div>
    </div>
    {#if f.note}<p class="note"><Icon name="info" size={14} />{f.note}</p>{/if}
    <div class="nav">
      {#if !f.required}<button type="button" class="btn" onclick={() => onanswer({ dismiss: true })}>Back</button>{/if}
      <button type="button" class="btn primary" disabled={!chosen} onclick={() => go()}>Continue</button>
    </div>
  {:else if item.kind === "field"}
    <form
      class="fld"
      onsubmit={(e) => {
        e.preventDefault();
        onanswer({ text });
      }}>
      {#if head.body}<p class="lead">{head.body}</p>{/if}
      <label class="field-label">
        <span class="sr">{title}</span>
        <!-- svelte-ignore a11y_autofocus (the page's only field) -->
        <input
          class={["input", "big", { mono: f.mask || /address|key/i.test(title) }]}
          type={f.mask ? "password" : "text"}
          autocomplete="off"
          spellcheck="false"
          maxlength={f.text_max || undefined}
          bind:value={text}
          autofocus />
      </label>
      {#if f.hint}<p class="note"><Icon name="info" size={14} />{f.hint}</p>{/if}
      {#if f.mask}<p class="note"><Icon name="lock" size={14} />A key read from an environment variable is never saved, and never sent over plain http to a server off your local network.</p>{/if}
      <div class="nav">
        <button type="button" class="btn" onclick={() => onanswer({ dismiss: true })}>Back</button>
        <button type="submit" class="btn primary">Continue</button>
      </div>
    </form>
  {:else if item.kind === "question"}
    <p class="lead">{f.text}</p>
    <div class="rows">
      {#each options as o (o.id)}
        <button type="button" class="rowc" onclick={() => go(o.id)}>
          <span class="ct"><span class="cl">{o.label}</span>{#if o.description}<span class="cd">{o.description}</span>{/if}</span>
          {#if o.recommended}<span class="chip ok">Recommended</span>{/if}
        </button>
      {/each}
    </div>
    {#if f.allow_text}
      <form
        class="fld"
        onsubmit={(e) => {
          e.preventDefault();
          if (text.trim()) onanswer({ text });
        }}>
        <label class="field-label">{f.text_label || "Something else"}<input class="input" placeholder={f.placeholder} bind:value={text} /></label>
        <div class="nav"><button type="submit" class="btn primary" disabled={!text.trim()}>Send</button></div>
      </form>
    {/if}
  {:else}
    <div class="nav">
      {#each options as o (o.id)}
        <button type="button" class="btn" onclick={() => go(o.id)}>{o.label}</button>
      {/each}
    </div>
  {/if}
</div>

<style>
  .wp {
    display: flex;
    flex-direction: column;
    gap: 16px;
  }
  .h {
    margin: 0;
    font: 600 20px/26px var(--k-display);
    color: var(--k-text);
  }
  .lead {
    margin: -6px 0 0;
    font: 400 14px/22px var(--k-font);
    color: var(--k-text2);
    white-space: pre-wrap;
  }
  .cards {
    display: flex;
    flex-direction: column;
    gap: 8px;
  }
  .cards.two {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(240px, 1fr));
    gap: 12px;
  }
  .choice,
  .rowc {
    display: flex;
    align-items: center;
    gap: 14px;
    min-height: 64px;
    padding: 10px 16px;
    border-radius: 10px;
    border: 1px solid var(--k-line-soft);
    background: var(--k-s2);
    color: var(--k-text);
    text-align: left;
    width: 100%;
  }
  .choice.big {
    min-height: 112px;
    align-items: flex-start;
    padding: 16px;
  }
  .choice:hover,
  .rowc:hover {
    border-color: var(--k-line);
  }
  .choice[aria-checked="true"],
  .rowc[aria-checked="true"] {
    border-color: var(--k-cyan);
    box-shadow: 0 0 0 1px var(--k-cyan);
  }
  .rowc[aria-disabled="true"] {
    opacity: 0.5;
  }
  .ci {
    width: 40px;
    height: 40px;
    flex: none;
    border-radius: 10px;
    background: var(--k-s3);
    color: var(--k-text2);
    display: flex;
    align-items: center;
    justify-content: center;
  }
  .ct {
    flex: 1;
    min-width: 0;
    display: flex;
    flex-direction: column;
    gap: 2px;
  }
  .cl {
    display: inline-flex;
    align-items: center;
    gap: 8px;
    font: 600 14px/20px var(--k-font);
  }
  .big .cl {
    font-size: 16px;
  }
  .cd {
    font: 400 12.5px/18px var(--k-font);
    color: var(--k-text2);
  }
  .radio {
    width: 16px;
    height: 16px;
    flex: none;
    border-radius: 50%;
    border: 1.5px solid var(--k-line-strong);
    display: flex;
    align-items: center;
    justify-content: center;
  }
  [aria-checked="true"] > .radio {
    border-color: var(--k-cyan);
  }
  [aria-checked="true"] > .radio::after {
    content: "";
    width: 8px;
    height: 8px;
    border-radius: 50%;
    background: var(--k-cyan);
  }
  .done {
    margin: 0 0 -8px;
    display: flex;
    align-items: center;
    gap: 8px;
    font: 500 13.5px/20px var(--k-font);
    color: var(--k-ok-text);
  }
  .done :global(svg) {
    flex: none;
  }
  .listbox {
    max-height: 56vh;
    overflow: auto;
    padding: 2px;
    display: flex;
    flex-direction: column;
    gap: 8px;
  }
  /* More rows below (the overlay scrollbar shows only on hover): the list's
     foot fades into the page until it is scrolled to its end. Driven by the
     scroll itself, so nothing runs while it rests; a list that fits has no
     scroll timeline and no fade. */
  .listbox::after {
    content: "";
    position: sticky;
    bottom: -2px;
    flex: none;
    height: 28px;
    margin-top: -36px;
    pointer-events: none;
    background: linear-gradient(transparent, var(--k-bg));
    opacity: 0;
    animation: kd-more-below linear both;
    animation-timeline: scroll(nearest block);
    animation-range: 85% 100%;
  }
  @keyframes kd-more-below {
    from {
      opacity: 1;
    }
    to {
      opacity: 0;
    }
  }
  .listbox .flt {
    position: sticky;
    top: 0;
    z-index: 1;
    flex: none;
    box-shadow: 0 -4px 0 4px var(--k-bg);
  }
  .rows {
    display: flex;
    flex-direction: column;
    gap: 6px;
  }
  .rows .rowc {
    min-height: 48px;
  }
  .grp {
    font: 600 11px/16px var(--k-font);
    letter-spacing: 0.06em;
    text-transform: uppercase;
    color: var(--k-text3);
    padding: 8px 2px 2px;
  }
  .cur {
    font-size: 12px;
    color: var(--k-text3);
  }
  .flt {
    display: flex;
    align-items: center;
    gap: 8px;
    height: 36px;
    padding: 0 10px;
    border-radius: 8px;
    border: 1px solid var(--k-line-strong);
    background: var(--k-bg);
    color: var(--k-text3);
  }
  .flt:focus-within {
    border-color: var(--k-cyan);
  }
  .flt input {
    flex: 1;
    border: 0;
    background: transparent;
    color: var(--k-text);
    outline: none;
  }
  .note {
    margin: 0;
    display: flex;
    gap: 8px;
    align-items: flex-start;
    font: 400 12.5px/18px var(--k-font);
    color: var(--k-text3);
  }
  .note :global(svg) {
    margin-top: 2px;
    flex: none;
  }
  .fld {
    display: flex;
    flex-direction: column;
    gap: 12px;
  }
  .big {
    height: 40px;
    font-size: 14px;
  }
  .nav {
    display: flex;
    justify-content: flex-end;
    gap: 8px;
    margin-top: 8px;
  }
</style>
