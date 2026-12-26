<script lang="ts">
  // "Replace the goal?" (design spec 8h; the engine's picker when /goal
  // comes with a goal still set, goal.go newGoal): Keep the current goal ·
  // Replace it. Esc keeps it, as the picker's own Esc does.
  import type { Item } from "../../../lib/contract";
  import Modal from "./Modal.svelte";
  import type { Answer, Gate } from "../held.svelte";
  import { replaceGoalParts } from "../logic";

  let {
    item,
    pending = false,
    error = "",
    gate,
    answer,
  }: { item: Item<"picker">; pending?: boolean; error?: string; gate: Gate; answer: (a: Answer) => void } = $props();

  const parts = $derived(replaceGoalParts(item.fields));
  // the safe answer has the focus, so an Enter typed on keeps the goal
  const first = (el: HTMLButtonElement) => queueMicrotask(() => el.focus());

  function pick(id: string | undefined) {
    if (pending || gate.settling()) return;
    answer(id ? { option_id: id } : { dismiss: true });
  }
</script>

<Modal labelledby={item.id + "-t"} describedby={item.id + "-d"} oncancel={() => !pending && answer(parts.keep ? { option_id: parts.keep } : { dismiss: true })}>
  <h2 id={item.id + "-t"}>Replace the goal?</h2>
  <p id={item.id + "-d"}>A goal is set already: “{parts.goal}”. Replace it with this one? The current goal and its workflow stop.</p>
  {#if error}<div class="kdp-error" role="alert">{error}</div>{/if}
  <div class="kdp-buttons">
    <button type="button" class="kdp-btn" disabled={pending} onclick={() => pick(parts.keep)} {@attach first}>Keep the current goal</button>
    <button type="button" class="kdp-btn primary" disabled={pending || !parts.replace} onclick={() => pick(parts.replace)}>Replace it</button>
  </div>
</Modal>
