<script lang="ts">
  // A modal dialog (design spec 4 Modal, 8h) on the native <dialog>: the top
  // layer, the scrim, focus kept inside and given back, Esc as cancel.
  import type { Snippet } from "svelte";

  let {
    labelledby,
    describedby,
    cancelable = true,
    wide = false,
    oncancel,
    children,
  }: {
    labelledby: string;
    describedby?: string;
    /** Esc and a click on the scrim cancel it (not for a choice that must be made). */
    cancelable?: boolean;
    wide?: boolean;
    oncancel?: () => void;
    children: Snippet;
  } = $props();

  let dlg = $state<HTMLDialogElement>();

  $effect(() => {
    const d = dlg;
    if (!d) return;
    const back = document.activeElement as HTMLElement | null;
    if (!d.open) d.showModal();
    return () => {
      if (d.open) d.close();
      back?.focus?.();
    };
  });

  function cancel(e: Event) {
    e.preventDefault();
    if (cancelable) oncancel?.();
  }

  function scrim(e: MouseEvent) {
    if (e.target !== dlg || !cancelable) return;
    const r = dlg.getBoundingClientRect();
    if (e.clientX < r.left || e.clientX > r.right || e.clientY < r.top || e.clientY > r.bottom) oncancel?.();
  }
</script>

<dialog
  bind:this={dlg}
  class={["kdp-modal", "kd-dialog", { wide }]}
  data-kdp="dialog"
  aria-labelledby={labelledby}
  aria-describedby={describedby}
  oncancel={cancel}
  onclick={scrim}
>
  {@render children()}
</dialog>

<style>
  dialog.wide {
    max-width: 640px;
  }
  dialog::backdrop {
    animation: kd-fade-in 120ms ease-out both;
  }
</style>
