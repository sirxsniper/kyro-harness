<script lang="ts">
  // A one-line field the engine asks for (a server's address, a name, a key):
  // docked where the message box was. A key is masked, never shown, never
  // kept by the window, and its text never goes in the answer's record.
  import type { Snippet } from "svelte";
  import type { Item } from "../../../lib/contract";
  import { scrollBehind, type Answer, type Gate } from "../held.svelte";
  import { fieldParts } from "../logic";

  let {
    item,
    pending = false,
    error = "",
    gate,
    answer,
    held,
  }: {
    item: Item<"field">;
    pending?: boolean;
    error?: string;
    gate: Gate;
    answer: (a: Answer) => void;
    held?: Snippet;
  } = $props();

  const f = $derived(item.fields);
  const parts = $derived(fieldParts(f));
  let text = $state("");
  let input = $state<HTMLInputElement>();
  let root = $state<HTMLElement>();
  let seen = "";

  $effect.pre(() => {
    if (seen === item.id) return;
    seen = item.id;
    text = f.mask ? "" : (f.value ?? "");
  });

  export function focusFirst(): void {
    input?.focus();
    if (!f.mask) input?.select();
  }

  function send() {
    if (pending || gate.settling()) return;
    answer({ text: text.trim() });
    if (f.mask) text = "";
  }

  export function onkey(e: KeyboardEvent): void {
    if (scrollBehind(e)) return;
    if (gate.holding() && !(e.target instanceof HTMLInputElement)) {
      gate.hold(e);
      return;
    }
    gate.take();
    if (e.key === "Enter") {
      e.preventDefault();
      send();
    } else if (e.key === "Escape") {
      e.preventDefault();
      e.stopPropagation();
      if (!pending) answer({ dismiss: true });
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

<div role="dialog" aria-modal="false" bind:this={root} class="kdp-card asks kd-pop" data-kdp="field" aria-labelledby={item.id + "-l"} aria-busy={pending} tabindex="-1">
  <span class="kdp-caption">KYRO ASKS</span>
  <h2 id={item.id + "-l"}>{parts.label || "Your answer"}</h2>
  <div class="kdp-say only">
    <label>
      <span class="mark" aria-hidden="true">›</span>
      <span class="sr-only">{parts.label || "Your answer"}</span>
      <input
        bind:this={input}
        bind:value={text}
        type={parts.masked ? "password" : "text"}
        maxlength={f.text_max || 4096}
        autocomplete={parts.masked ? "new-password" : "off"}
        spellcheck="false"
        class={{ mono: parts.masked }}
        disabled={pending}
        aria-describedby={parts.hint ? item.id + "-h" : undefined}
      />
    </label>
    {#if parts.hint}<span class="hint" id={item.id + "-h"}>{parts.hint}</span>{/if}
  </div>
  {#if error}<div class="kdp-error" role="alert">{error}</div>{/if}
  <div class="kdp-foot">
    <span>Enter sends · Esc cancels{parts.masked ? " · kept out of the conversation" : ""}</span>
    <span class="buttons">
      <button type="button" class="kdp-btn small" disabled={pending} onclick={() => answer({ dismiss: true })}>Cancel</button>
      <button type="button" class="kdp-btn primary small" disabled={pending} onclick={send}>{parts.masked ? "Save" : "Send"}</button>
    </span>
  </div>
  {#if held}{@render held()}{/if}
</div>

<style>
  .kdp-say.only {
    padding: 0;
  }
  .buttons {
    margin-left: auto;
    display: inline-flex;
    gap: 8px;
  }
  input.mono {
    font-family: var(--mono);
    letter-spacing: 0.08em;
  }
</style>
