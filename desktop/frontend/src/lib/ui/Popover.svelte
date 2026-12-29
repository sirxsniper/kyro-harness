<script lang="ts">
  // A popover on the platform (design spec 4): the Popover API (light
  // dismiss, Esc, the top layer) placed by CSS anchor positioning next to
  // its anchor; it enters from @starting-style (motion.css). Its content
  // exists while it is open, and for its 100 ms close (kd-pop-out), so the
  // box never fades out empty.
  import type { Snippet } from "svelte";

  type Placement = "top-start" | "top-end" | "bottom-start" | "bottom-end" | "right-start" | "left-start" | "top" | "bottom";
  let {
    open = $bindable(false),
    anchor,
    placement = "bottom-start",
    role = "dialog",
    label,
    offset = 8,
    width,
    class: cls = "",
    style = "",
    onclose,
    children,
  }: {
    open?: boolean;
    anchor?: HTMLElement | null;
    placement?: Placement;
    role?: "dialog" | "menu" | "listbox" | "tooltip";
    label?: string;
    offset?: number;
    width?: string;
    class?: string;
    style?: string;
    onclose?: () => void;
    children: Snippet;
  } = $props();

  let el = $state<HTMLDivElement>();
  let closing = $state(false);
  let wasOpen = false;
  $effect(() => {
    if (open) {
      wasOpen = true;
      closing = false;
      return;
    }
    if (!wasOpen) return;
    wasOpen = false;
    closing = true;
    const t = setTimeout(() => (closing = false), 120);
    return () => clearTimeout(t);
  });
  const name = "--kd-a" + Math.random().toString(36).slice(2, 8);
  const area: Record<Placement, string> = {
    "top-start": "top span-right",
    "top-end": "top span-left",
    "bottom-start": "bottom span-right",
    "bottom-end": "bottom span-left",
    "right-start": "right span-bottom",
    "left-start": "left span-bottom",
    top: "top",
    bottom: "bottom",
  };
  const margin = $derived(placement.startsWith("right") || placement.startsWith("left") ? `0 ${offset}px` : `${offset}px 0`);
  const extra = $derived(width ? `width: ${width};` : "");

  $effect(() => {
    if (anchor) anchor.style.setProperty("anchor-name", name);
  });

  $effect(() => {
    if (!el) return;
    const shown = el.matches(":popover-open");
    if (open && !shown) {
      try {
        el.showPopover();
      } catch {
        // not in the document yet
      }
    } else if (!open && shown) {
      el.hidePopover();
    }
  });

  function toggled(e: Event) {
    if ((e as ToggleEvent).newState === "closed" && open) {
      open = false;
      onclose?.();
      anchor?.focus({ preventScroll: true });
    }
  }
</script>

<div
  bind:this={el}
  popover="auto"
  class={["kd-popover", "kd-pop-box", "kd-thin-scroll", cls]}
  {role}
  aria-label={label}
  inert={!open && closing}
  aria-hidden={!open && closing ? "true" : undefined}
  ontoggle={toggled}
  style="position-anchor: {name}; position-area: {area[placement]}; margin: {margin}; {extra} {style}">
  {#if open || closing}{@render children()}{/if}
</div>

<style>
  .kd-pop-box {
    inset: auto;
    position: fixed;
    position-try-fallbacks: flip-block, flip-inline;
    min-width: 200px;
    max-width: calc(100vw - 16px);
    max-height: calc(100vh - 16px);
    overflow: auto;
    padding: 6px;
    background: var(--surface-2);
    color: var(--text);
    border: 1px solid var(--line);
    border-radius: var(--r-pop);
    box-shadow: var(--shadow-pop);
  }
</style>
