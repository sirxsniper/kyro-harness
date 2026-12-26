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
  $effect(() => {
    if (armed) keep?.focus();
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
  <button type="button" class={["kdp-btn", "danger", small && "small"]} onclick={() => (armed = true)}>
    <Icon name="stop" size={14} />{label}{#if keyHint}<kbd>{keyHint}</kbd>{/if}
  </button>
{/if}

<style>
  .confirm {
    display: inline-flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 6px 10px;
    padding: 6px 6px 6px 12px;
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
