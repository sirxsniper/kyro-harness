<script lang="ts" module>
  let next = 0;
</script>

<script lang="ts">
  // A modal dialog (spec 4, Modal dialog) on the platform's <dialog>: it
  // traps the focus and Esc closes it (when it may be closed).
  import { onMount, type Snippet } from "svelte";

  let {
    title,
    children,
    buttons,
    wide = false,
    required = false,
    onclose,
  }: {
    title: string;
    children: Snippet;
    buttons?: Snippet;
    wide?: boolean;
    /** It must be answered: Esc and the scrim do not close it. */
    required?: boolean;
    onclose: () => void;
  } = $props();

  const id = `kds-dlg-${++next}`;
  let dlg: HTMLDialogElement;

  onMount(() => {
    dlg.showModal();
    return () => dlg.open && dlg.close();
  });

  function cancel(e: Event) {
    e.preventDefault();
    if (!required) onclose();
  }

  function scrim(e: MouseEvent) {
    if (e.target === e.currentTarget && !required) onclose();
  }
</script>

<dialog bind:this={dlg} class="kds-dialog" aria-labelledby={id} oncancel={cancel}>
  <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions (Esc closes it; the scrim is a mouse convenience) -->
  <div class="dlg-wrap" onclick={scrim}>
    <div class={["dlg", { wide }]}>
      <h2 {id}>{title}</h2>
      {@render children()}
      {#if buttons}<div class="dlg-buttons">{@render buttons()}</div>{/if}
    </div>
  </div>
</dialog>
