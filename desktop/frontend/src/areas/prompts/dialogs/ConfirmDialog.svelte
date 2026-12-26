<script lang="ts">
  // A question the window asks before it acts (design spec 8h): "Replace the
  // goal?", "Remove Kyro console?", "Delete …?" and the like. The primary
  // button is last; a destructive one is the solid danger button.
  import Modal from "./Modal.svelte";
  import type { ConfirmButton } from "../dialogs.svelte";

  let {
    id,
    title,
    body = "",
    buttons,
    onanswer,
    oncancel,
  }: { id: number; title: string; body?: string; buttons: ConfirmButton[]; onanswer: (v: string) => void; oncancel: () => void } = $props();

  const cls = (b: ConfirmButton) => (b.style === "primary" ? "primary" : b.style === "danger" ? "danger-solid" : b.style === "ghost" ? "ghost" : "");
</script>

<Modal labelledby={"kdp-confirm-" + id} describedby={body ? "kdp-confirm-b-" + id : undefined} {oncancel}>
  <h2 id={"kdp-confirm-" + id}>{title}</h2>
  {#if body}<p id={"kdp-confirm-b-" + id} class="body">{body}</p>{/if}
  <div class="kdp-buttons">
    {#each buttons as b (b.value)}
      <button type="button" class={["kdp-btn", cls(b)]} onclick={() => onanswer(b.value)}>{b.label}</button>
    {/each}
  </div>
</Modal>

<style>
  .body {
    white-space: pre-wrap;
  }
</style>
