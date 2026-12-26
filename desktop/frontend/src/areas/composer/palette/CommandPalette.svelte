<script lang="ts">
  // The command palette's place (design spec 8b): a modal <dialog> over a
  // scrim. It shows while the window's ui.palette says so (Ctrl K,
  // Ctrl Shift P with "/" typed, the title bar's search); its content
  // loads the first time it opens and is dropped when it closes.
  import { host } from "../host.svelte";
  import { matches as keyIs } from "../keys";

  let dialog = $state<HTMLDialogElement>();
  const mode = $derived(host.palette);

  $effect(() => {
    const d = dialog;
    if (!d) return;
    if (mode && !d.open) d.showModal();
    else if (!mode && d.open) d.close();
  });

  function onkey(e: KeyboardEvent) {
    if (e.defaultPrevented || e.isComposing) return;
    const user = host.prefs?.keys;
    const commands = keyIs(e, "commands", user);
    if (commands || keyIs(e, "palette", user)) {
      e.preventDefault();
      host.palette = mode ? "" : commands ? "commands" : "palette";
    }
  }
</script>

<svelte:window onkeydown={onkey} />

<!-- svelte-ignore a11y_no_noninteractive_element_interactions, a11y_click_events_have_key_events -->
<dialog
  bind:this={dialog}
  class="palette"
  aria-label="Command palette"
  onclose={() => (host.palette = "")}
  onclick={(e) => {
    // a click on the scrim (the dialog's own box, outside the panel) closes it
    if (e.target === dialog) dialog?.close();
  }}>
  {#if mode}
    {#await import("./Palette.svelte") then m}
      <m.default text={mode === "commands" ? "/" : ""} onclose={() => dialog?.close()} />
    {/await}
  {/if}
</dialog>

<style>
  .palette {
    width: min(1040px, calc(100% - 32px));
    max-width: none;
    max-height: calc(100vh - 96px);
    margin: 64px auto auto;
    padding: 0;
    border: 1px solid var(--line);
    border-radius: var(--r-dialog);
    background: var(--surface-2);
    box-shadow: var(--shadow-dialog);
    color: var(--text);
    overflow: hidden;
    opacity: 1;
    transform: none;
    transition:
      opacity 160ms cubic-bezier(0.2, 0.8, 0.2, 1),
      transform 160ms cubic-bezier(0.2, 0.8, 0.2, 1),
      overlay 160ms allow-discrete,
      display 160ms allow-discrete;
  }
  .palette:not([open]) {
    opacity: 0;
    transform: translateY(-8px) scale(0.98);
  }
  @starting-style {
    .palette[open] {
      opacity: 0;
      transform: translateY(-8px) scale(0.98);
    }
  }
  .palette[open] {
    display: flex;
    flex-direction: column;
  }
  /* the scrim fades in and out with the panel, never left alone on screen */
  .palette::backdrop {
    background: var(--scrim);
    opacity: 1;
    transition:
      opacity 160ms cubic-bezier(0.2, 0.8, 0.2, 1),
      overlay 160ms allow-discrete,
      display 160ms allow-discrete;
  }
  .palette:not([open])::backdrop {
    opacity: 0;
  }
  @starting-style {
    .palette[open]::backdrop {
      opacity: 0;
    }
  }
  :global(:root[data-motion="reduced"]) .palette,
  :global(:root[data-motion="reduced"]) .palette:not([open]) {
    transform: none;
  }
</style>
