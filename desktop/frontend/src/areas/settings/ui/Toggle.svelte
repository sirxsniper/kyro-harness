<script lang="ts">
  // The design's switch (spec 4, Toggle): 36×20, cyan when on.
  let {
    checked,
    label,
    disabled = false,
    busy = false,
    onchange,
  }: { checked: boolean; label: string; disabled?: boolean; busy?: boolean; onchange: (v: boolean) => void } = $props();
</script>

<button
  type="button"
  role="switch"
  class="tg"
  aria-checked={checked}
  aria-label={label}
  aria-disabled={disabled || busy ? "true" : undefined}
  aria-busy={busy ? "true" : undefined}
  onclick={() => {
    if (!disabled && !busy) onchange(!checked);
  }}><span class="knob"></span></button>

<style>
  .tg {
    width: 36px;
    height: 20px;
    flex: none;
    border-radius: 10px;
    border: 0;
    padding: 0;
    background: var(--k-track);
    position: relative;
  }
  .knob {
    position: absolute;
    top: 2px;
    left: 2px;
    width: 16px;
    height: 16px;
    border-radius: 50%;
    background: var(--k-knob-off);
    box-shadow: 0 1px 2px rgba(11, 21, 48, 0.2);
    transition: transform 140ms cubic-bezier(0.2, 0.8, 0.2, 1);
  }
  .tg[aria-checked="true"] {
    background: var(--k-cyan);
  }
  .tg[aria-checked="true"] .knob {
    transform: translateX(16px);
    background: var(--k-on-cyan);
    box-shadow: none;
  }
  .tg[aria-disabled="true"] {
    opacity: 0.45;
    cursor: default;
  }
  .tg[aria-busy="true"] {
    opacity: 0.7;
    cursor: progress;
  }
</style>
