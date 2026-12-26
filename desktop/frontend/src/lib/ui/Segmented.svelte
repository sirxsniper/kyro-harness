<script lang="ts" generics="V extends string">
  // The segmented control (design spec 4): a radio group, or a tab list for
  // the right panel's tabs. Arrow keys move the choice.
  import Icon from "./Icon.svelte";
  import type { IconName } from "./icons";

  let {
    options,
    value,
    label,
    onchange,
    full = false,
    tabs = false,
    small = false,
  }: {
    options: { value: V; label: string; icon?: IconName; title?: string; bypass?: boolean }[];
    value: V;
    label: string;
    onchange: (v: V) => void;
    full?: boolean;
    tabs?: boolean;
    small?: boolean;
  } = $props();

  function key(e: KeyboardEvent, i: number) {
    const d = e.key === "ArrowRight" || e.key === "ArrowDown" ? 1 : e.key === "ArrowLeft" || e.key === "ArrowUp" ? -1 : 0;
    if (!d) return;
    e.preventDefault();
    const n = options[(i + d + options.length) % options.length];
    onchange(n.value);
    const parent = (e.currentTarget as HTMLElement).parentElement;
    queueMicrotask(() => (parent?.querySelector('[tabindex="0"]') as HTMLElement | null)?.focus());
  }
</script>

<div class={["kd-seg", { full, small }]} role={tabs ? "tablist" : "radiogroup"} aria-label={label}>
  {#each options as o, i (o.value)}
    <button
      type="button"
      role={tabs ? "tab" : "radio"}
      aria-checked={tabs ? undefined : o.value === value}
      aria-selected={tabs ? o.value === value : undefined}
      tabindex={o.value === value ? 0 : -1}
      title={o.title}
      class={{ on: o.value === value, bypass: o.bypass && o.value === value }}
      onclick={() => onchange(o.value)}
      onkeydown={(e) => key(e, i)}>
      {#if o.icon}<Icon name={o.icon} size={14} />{/if}{o.label}
    </button>
  {/each}
</div>

<style>
  .kd-seg {
    display: inline-flex;
    padding: 3px;
    gap: 2px;
    border-radius: 9px;
    background: var(--bg);
    border: 1px solid var(--line);
    min-width: 0;
  }
  .full {
    display: flex;
    width: 100%;
  }
  .full button {
    flex: 1;
    min-width: 0;
  }
  button {
    height: 26px;
    padding: 0 12px;
    border: 0;
    border-radius: 6px;
    background: transparent;
    color: var(--text-2);
    font: 500 12.5px/1 var(--font);
    display: inline-flex;
    align-items: center;
    justify-content: center;
    gap: 6px;
    white-space: nowrap;
  }
  .small button {
    padding: 0 8px;
    min-width: 32px;
  }
  button:hover {
    color: var(--text);
  }
  .on {
    background: var(--surface-3);
    color: var(--text);
    font-weight: 600;
    box-shadow: var(--shadow-seg);
  }
  :global(:root[data-resolved="light"]) .kd-seg {
    background: var(--surface-1);
  }
  :global(:root[data-resolved="light"]) .on {
    background: #fff;
  }
  .bypass {
    background: var(--bypass-grad);
    color: var(--on-fill);
  }
</style>
