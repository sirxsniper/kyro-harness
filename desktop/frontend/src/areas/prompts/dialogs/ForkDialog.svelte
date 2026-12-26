<script lang="ts">
  // "Fork a new session from where?" (Dialogs board; the engine's /fork
  // picker, rewind.go): the whole conversation, or from before one of your
  // messages, which comes back into the new session's box.
  import type { Item } from "../../../lib/contract";
  import Icon from "../Icon.svelte";
  import Modal from "./Modal.svelte";
  import type { Answer, Gate } from "../held.svelte";
  import { forkRow } from "../logic";

  let {
    item,
    pending = false,
    error = "",
    gate,
    answer,
  }: { item: Item<"picker">; pending?: boolean; error?: string; gate: Gate; answer: (a: Answer) => void } = $props();

  const options = $derived(item.fields.options ?? []);
  let sel = $state("");
  let list = $state<HTMLElement>();

  $effect.pre(() => {
    if (!sel || !options.some((o) => o.id === sel)) sel = item.fields.selected ?? options[0]?.id ?? "";
  });

  function fork() {
    if (!sel || pending || gate.settling()) return;
    answer({ option_id: sel });
  }

  function key(e: KeyboardEvent) {
    const i = options.findIndex((o) => o.id === sel);
    if (e.key === "ArrowDown" || e.key === "ArrowUp") {
      e.preventDefault();
      const j = Math.max(0, Math.min(options.length - 1, i + (e.key === "ArrowDown" ? 1 : -1)));
      sel = options[j].id;
      queueMicrotask(() => list?.querySelector<HTMLElement>('[aria-checked="true"]')?.focus());
    } else if (e.key === "Enter" && e.target instanceof HTMLElement && e.target.getAttribute("role") === "radio") {
      e.preventDefault();
      fork();
    }
  }
</script>

<Modal labelledby={item.id + "-t"} oncancel={() => !pending && answer({ dismiss: true })}>
  <h2 id={item.id + "-t"}><span class="icon"><Icon name="fork" size={18} /></span>Fork a new session from where?</h2>
  <div class="list" role="radiogroup" aria-label="Fork from" bind:this={list} onkeydown={key} tabindex="-1">
    {#each options as o (o.id)}
      {const row = $derived(forkRow(o.label, o.description))}
      <button
        type="button"
        role="radio"
        class="kdp-choice tall row"
        aria-checked={sel === o.id}
        tabindex={sel === o.id ? 0 : -1}
        disabled={pending || o.disabled}
        onclick={() => (sel = o.id)}
        ondblclick={fork}
      >
        <span class="kdp-radio" aria-hidden="true"></span>
        <span class="kdp-choice-text"><span class="kdp-choice-label one">{row.title}</span><span class="kdp-choice-desc">{row.sub}</span></span>
      </button>
    {/each}
  </div>
  <p>The original session is kept. Files are not touched.</p>
  {#if error}<div class="kdp-error" role="alert">{error}</div>{/if}
  <div class="kdp-buttons">
    <button type="button" class="kdp-btn" disabled={pending} onclick={() => answer({ dismiss: true })}>Cancel</button>
    <button type="button" class="kdp-btn primary" disabled={pending || !sel} onclick={fork}>Fork</button>
  </div>
</Modal>

<style>
  .icon {
    display: flex;
    color: var(--cyan);
  }
  .list {
    display: flex;
    flex-direction: column;
    gap: 6px;
    max-height: min(420px, 50vh);
    overflow-y: auto;
    outline: none;
  }
  .row {
    align-items: flex-start;
    padding: 9px 12px;
  }
  .one {
    display: block;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
</style>
