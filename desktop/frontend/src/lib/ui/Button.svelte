<script lang="ts">
  // The spec's buttons (design spec 4): primary, secondary, ghost, danger
  // (outline), danger-solid and icon; sizes sm 28, md 32, lg 40. An icon
  // button needs a label (its aria-label).
  import type { Snippet } from "svelte";
  import type { HTMLButtonAttributes } from "svelte/elements";
  import Icon from "./Icon.svelte";
  import Kbd from "./Kbd.svelte";
  import type { IconName } from "./icons";

  type Variant = "primary" | "secondary" | "ghost" | "danger" | "danger-solid" | "icon";
  let {
    variant = "secondary",
    size = "md",
    icon,
    iconSize,
    label,
    kbd,
    count,
    pressed,
    disabled = false,
    children,
    class: cls = "",
    ...rest
  }: HTMLButtonAttributes & {
    variant?: Variant;
    size?: "sm" | "md" | "lg";
    icon?: IconName;
    iconSize?: number;
    /** The accessible name (an icon button's only words). */
    label?: string;
    kbd?: string;
    count?: number | string;
    pressed?: boolean;
    children?: Snippet;
  } = $props();

  const iz = $derived(iconSize ?? (variant === "icon" ? 18 : size === "sm" ? 14 : 16));
</script>

<button
  type="button"
  class={["kd-btn", variant, size, cls]}
  aria-label={label}
  aria-pressed={pressed}
  aria-disabled={disabled ? "true" : undefined}
  {...rest}
  onclick={(e) => {
    if (disabled) {
      e.preventDefault();
      return;
    }
    rest.onclick?.(e as never);
  }}>
  {#if icon}<Icon name={icon} size={iz} />{/if}
  {@render children?.()}
  {#if count !== undefined && count !== ""}<span class="count tnum">{count}</span>{/if}
  {#if kbd}<Kbd keys={kbd} />{/if}
</button>

<style>
  .kd-btn {
    height: 32px;
    padding: 0 12px;
    border-radius: var(--r-btn);
    border: 0;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    gap: 6px;
    white-space: nowrap;
    font: 500 13px/1 var(--font);
    flex: none;
    background: transparent;
    color: var(--text-2);
  }
  .sm {
    height: 28px;
    padding: 0 10px;
    font-size: 12.5px;
  }
  .lg {
    height: 40px;
    padding: 0 18px;
    font-size: 14px;
  }
  .primary {
    background: var(--cyan);
    color: var(--on-cyan);
    font-weight: 600;
    padding-inline: 14px;
  }
  .primary:hover {
    background: var(--cyan-hover);
  }
  /* white at rest in the light theme, surface-3 (its hover there) in the dark (4, Buttons) */
  .secondary {
    border: 1px solid var(--line);
    background: var(--button-2);
    color: var(--text);
  }
  .secondary:hover,
  .secondary[aria-pressed="true"] {
    background: var(--surface-3-hover);
  }
  .ghost {
    padding-inline: 10px;
  }
  .ghost:hover,
  .icon:hover,
  .ghost[aria-pressed="true"],
  .icon[aria-pressed="true"] {
    background: var(--surface-3);
    color: var(--text);
  }
  .danger {
    border: 1px solid var(--bad-line);
    color: var(--bad);
  }
  .danger:hover {
    background: var(--full-bg);
  }
  .danger-solid {
    background: var(--bad);
    color: var(--on-fill);
    font-weight: 600;
  }
  .icon {
    width: 32px;
    padding: 0;
  }
  .icon.sm {
    width: 28px;
  }
  .icon.lg {
    width: 40px;
  }
  .kd-btn[aria-disabled="true"] {
    opacity: 0.45;
  }
  .kd-btn[aria-disabled="true"]:hover {
    background: revert-layer;
  }
  .count {
    font-weight: 600;
    font-size: 12px;
    color: var(--text);
    min-width: 16px;
    height: 18px;
    line-height: 18px;
    padding: 0 5px;
    border-radius: 9px;
    background: var(--surface-1);
  }
  .primary .count {
    background: color-mix(in srgb, var(--on-cyan) 15%, transparent);
    color: var(--on-cyan);
  }
  .kd-btn :global(kbd) {
    margin-left: 2px;
  }
  .primary :global(kbd) {
    background: transparent;
    border-color: color-mix(in srgb, var(--on-cyan) 30%, transparent);
    color: var(--on-cyan);
  }
</style>
