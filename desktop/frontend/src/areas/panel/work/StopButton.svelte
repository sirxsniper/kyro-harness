<script lang="ts">
  // The work view's two-step stop (design spec 8a): the first press turns
  // the button into "Stop agent 3 (reviewer)?" with Stop it / Keep it
  // running; S presses it from the keyboard (armed is bindable).
  import Icon from "../Icon.svelte";

  let {
    label = "Stop",
    question,
    armed = $bindable(false),
    keyHint = "S",
    small = false,
    onstop,
  }: { label?: string; question: string; armed?: boolean; keyHint?: string; small?: boolean; onstop: () => void } = $props();

  let keep: HTMLButtonElement | undefined = $state();
  let button: HTMLButtonElement | undefined = $state();
  // The keys stay with the view: once the question closes (Keep it running,
  // Esc), the focus goes back to the button it came from, so S asks again.
  let refocus = false;
  $effect(() => {
    if (armed) {
      keep?.focus();
      refocus = true;
    } else if (refocus && button) {
      refocus = false;
      button.focus({ preventScroll: true });
    }
  });
</script>

{#if armed}
  <div class="confirm kdp-pop" role="group" aria-label={question}>
    <span class="q">{question}</span>
    <button
      type="button"
      class="kdp-btn danger-solid small"
      onclick={() => {
        armed = false;
        onstop();
      }}>Stop it</button
    >
    <button bind:this={keep} type="button" class="kdp-btn ghost small keep" onclick={() => (armed = false)}>Keep it running</button>
  </div>
{:else}
  <button bind:this={button} type="button" class={["kdp-btn", "danger", small && "small"]} onclick={() => (armed = true)}>
    <Icon name="stop" size={14} />{label}{#if keyHint}<kbd>{keyHint}</kbd>{/if}
  </button>
{/if}

<style>
  /* as tall as the button it replaces (32: 2 + the 28 px buttons + 2), so
     opening it moves nothing */
  .confirm {
    display: inline-flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 2px 10px;
    min-height: 32px;
    padding: 2px 2px 2px 12px;
    border-radius: 8px;
    background: var(--p-warn-bg);
    max-width: 100%;
  }
  .q {
    font: 600 13px/18px var(--p-ui);
    color: var(--p-warn);
  }
  .keep {
    color: var(--p-text);
    font-weight: 600;
  }
  kbd {
    margin-left: 2px;
    background: transparent;
    border-color: var(--p-bad-line);
    color: var(--p-bad);
  }
</style>
