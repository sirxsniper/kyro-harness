<script lang="ts">
  // A question the window asks before it acts (design spec 8h): "Replace the
  // goal?", "Remove Kyro console?", "Delete …?" and the like. The primary
  // button is last; a destructive one is the solid danger button; a quiet
  // one that is neither (keep working in the background) stands apart on
  // the left. The safe
  // answer (what Esc gives) has the focus first, so Enter never quits or
  // deletes by itself.
  import Modal from "./Modal.svelte";
  import type { ConfirmButton } from "../dialogs.svelte";

  let {
    id,
    title,
    body = "",
    buttons,
    onanswer,
    oncancel,
    focus = "",
  }: { id: number; title: string; body?: string; buttons: ConfirmButton[]; onanswer: (v: string) => void; oncancel: () => void; focus?: string } = $props();

  // after the dialog's own first focus (showModal gives it to the first button)
  const first = (el: HTMLButtonElement) => queueMicrotask(() => el.focus());

  const cls = (b: ConfirmButton) => (b.style === "primary" ? "primary" : b.style === "danger" ? "danger-solid" : b.style === "ghost" ? "ghost" : "");
</script>

<Modal labelledby={"kdp-confirm-" + id} describedby={body ? "kdp-confirm-b-" + id : undefined} {oncancel}>
  <h2 id={"kdp-confirm-" + id}>{title}</h2>
  {#if body}<p id={"kdp-confirm-b-" + id} class="body">{body}</p>{/if}
  <div class="kdp-buttons">
    {#each buttons as b (b.value)}
      <button type="button" class={["kdp-btn", cls(b), { left: b.style === "ghost" && buttons.length > 1 }]} onclick={() => onanswer(b.value)} {@attach b.value === focus && first}>{b.label}</button>
    {/each}
  </div>
</Modal>

<style>
  .body {
    white-space: pre-wrap;
  }
</style>
