<script lang="ts" generics="T extends string">
  // The design's segmented control (spec 4): a radio group, arrow keys move
  // the choice, only the chosen one is in the tab order.
  let {
    options,
    value,
    label,
    disabled = false,
    busy = false,
    bypass,
    onchange,
  }: {
    options: { value: T; label: string; title?: string }[];
    value: T | undefined;
    label: string;
    disabled?: boolean;
    busy?: boolean;
    /** The value drawn with the Bypass gradient when chosen. */
    bypass?: T;
    onchange: (v: T) => void;
  } = $props();

  let group: HTMLDivElement;

  function pick(v: T) {
    if (disabled || busy || v === value) return;
    onchange(v);
  }

  function key(e: KeyboardEvent) {
    const i = options.findIndex((o) => o.value === value);
    let n = -1;
    if (e.key === "ArrowRight" || e.key === "ArrowDown") n = (i + 1) % options.length;
    else if (e.key === "ArrowLeft" || e.key === "ArrowUp") n = (i - 1 + options.length) % options.length;
    else if (e.key === "Home") n = 0;
    else if (e.key === "End") n = options.length - 1;
    if (n < 0) return;
    e.preventDefault();
    pick(options[n].value);
    queueMicrotask(() => (group.querySelectorAll("button")[n] as HTMLButtonElement | undefined)?.focus());
  }
</script>

<div
  class="seg"
  role="radiogroup"
  tabindex="-1"
  aria-label={label}
  aria-disabled={disabled ? "true" : undefined}
  aria-busy={busy ? "true" : undefined}
  bind:this={group}
  onkeydown={key}>
  {#each options as o, i (o.value)}
    <button
      type="button"
      role="radio"
      aria-checked={o.value === value}
      class={{ bypass: o.value === bypass }}
      title={o.title}
      tabindex={o.value === value || (value === undefined && i === 0) ? 0 : -1}
      onclick={() => pick(o.value)}>{o.label}</button>
  {/each}
</div>

<style>
  .seg {
    display: inline-flex;
    flex-wrap: wrap;
    padding: 3px;
    gap: 2px;
    border-radius: 9px;
    background: var(--k-bg);
    border: 1px solid var(--k-line);
    max-width: 100%;
  }
  button {
    min-height: 26px;
    padding: 0 12px;
    border: 0;
    border-radius: 6px;
    background: transparent;
    color: var(--k-text2);
    font: 500 12.5px/1 var(--k-font);
    white-space: nowrap;
  }
  button:hover {
    color: var(--k-text);
  }
  button[aria-checked="true"] {
    background: var(--k-seg-on);
    color: var(--k-text);
    font-weight: 600;
    box-shadow: var(--k-seg-shadow);
  }
  button.bypass[aria-checked="true"] {
    background: linear-gradient(90deg, #f08a5d, #e07bb0);
    color: #1a0a0b;
  }
  .seg[aria-disabled="true"] button {
    opacity: 0.45;
    cursor: default;
  }
  .seg[aria-busy="true"] button {
    cursor: progress;
  }
</style>
