<script lang="ts">
  // A switch (design spec 4): role switch, 36×20.
  let {
    checked = $bindable(false),
    label,
    disabled = false,
    onchange,
  }: { checked?: boolean; label: string; disabled?: boolean; onchange?: (v: boolean) => void } = $props();
</script>

<button
  type="button"
  role="switch"
  class="kd-toggle"
  aria-checked={checked}
  aria-label={label}
  aria-disabled={disabled ? "true" : undefined}
  onclick={() => {
    if (disabled) return;
    checked = !checked;
    onchange?.(checked);
  }}><span class="knob"></span></button>

<style>
  .kd-toggle {
    width: 36px;
    height: 20px;
    flex: none;
    border-radius: 10px;
    border: 0;
    padding: 0;
    background: var(--track);
    position: relative;
  }
  .knob {
    position: absolute;
    top: 2px;
    left: 2px;
    width: 16px;
    height: 16px;
    border-radius: 50%;
    background: var(--text-3);
    transition: transform 140ms cubic-bezier(0.2, 0.8, 0.2, 1);
  }
  [aria-checked="true"] {
    background: var(--cyan);
  }
  [aria-checked="true"] .knob {
    transform: translateX(16px);
    background: var(--on-cyan);
  }
  :global(:root[data-resolved="light"]) .knob {
    background: #fff;
    box-shadow: 0 1px 2px rgba(11, 21, 48, 0.2);
  }
  [aria-disabled="true"] {
    opacity: 0.45;
  }
</style>
