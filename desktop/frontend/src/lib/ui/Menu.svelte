<script lang="ts">
  // A menu in a popover (design spec 4): ↑ ↓ Home End move, Enter runs,
  // Esc closes (the popover's own), the first row takes the focus.
  import Icon from "./Icon.svelte";
  import Kbd from "./Kbd.svelte";
  import Popover from "./Popover.svelte";
  import type { MenuItem } from "./menu";

  let {
    open = $bindable(false),
    anchor,
    items,
    label,
    placement = "bottom-start",
    width,
  }: {
    open?: boolean;
    anchor?: HTMLElement | null;
    items: MenuItem[];
    label: string;
    placement?: "top-start" | "top-end" | "bottom-start" | "bottom-end" | "right-start";
    width?: string;
  } = $props();

  let box = $state<HTMLDivElement>();

  $effect(() => {
    if (open && box) (box.querySelector("[role^=menuitem]:not([aria-disabled=true])") as HTMLElement | null)?.focus();
  });

  function key(e: KeyboardEvent) {
    const rows = [...(box?.querySelectorAll<HTMLElement>("[role^=menuitem]:not([aria-disabled=true])") ?? [])];
    const i = rows.indexOf(document.activeElement as HTMLElement);
    let n = -1;
    if (e.key === "ArrowDown") n = (i + 1) % rows.length;
    else if (e.key === "ArrowUp") n = (i - 1 + rows.length) % rows.length;
    else if (e.key === "Home") n = 0;
    else if (e.key === "End") n = rows.length - 1;
    if (n >= 0) {
      e.preventDefault();
      rows[n]?.focus();
    }
  }
</script>

<Popover bind:open {anchor} {placement} role="menu" {label} {width}>
  <div class="menu" bind:this={box} onkeydown={key} role="none">
    {#each items as it, i (i)}
      {#if "separator" in it}
        <div role="separator" class="sep"></div>
      {:else if "caption" in it}
        <div class="caption cap">{it.caption}</div>
      {:else}
        <button
          type="button"
          role={it.checked === undefined ? "menuitem" : "menuitemcheckbox"}
          aria-checked={it.checked}
          aria-disabled={it.disabled ? "true" : undefined}
          class={{ danger: it.danger }}
          onclick={() => {
            if (it.disabled) return;
            open = false;
            it.run();
          }}>
          {#if it.icon}<Icon name={it.icon} size={16} />{:else if it.checked !== undefined}<span class="ck">{#if it.checked}<Icon name="check" size={14} />{/if}</span>{/if}
          <span class="lbl">{it.label}</span>
          {#if it.hint}<span class="hint">{it.hint}</span>{/if}
          {#if it.kbd}<Kbd keys={it.kbd} />{/if}
        </button>
      {/if}
    {/each}
  </div>
</Popover>

<style>
  .menu {
    display: flex;
    flex-direction: column;
    gap: 1px;
  }
  .cap {
    padding: 8px 10px 4px;
  }
  .sep {
    height: 1px;
    background: var(--line-soft);
    margin: 6px 4px;
  }
  button {
    display: flex;
    align-items: center;
    gap: 10px;
    height: 32px;
    padding: 0 10px;
    border: 0;
    border-radius: 7px;
    background: transparent;
    color: var(--text);
    font: 400 13px/1 var(--font);
    text-align: left;
    width: 100%;
    white-space: nowrap;
  }
  button:hover,
  button:focus-visible {
    background: var(--surface-3);
    outline: none;
  }
  .danger {
    color: var(--bad);
  }
  [aria-disabled="true"] {
    opacity: 0.45;
  }
  .lbl {
    flex: 1;
  }
  .hint {
    color: var(--text-3);
    font-size: 12px;
  }
  .ck {
    width: 16px;
    display: inline-flex;
    color: var(--cyan);
  }
  button :global(svg) {
    color: var(--text-2);
    flex: none;
  }
</style>
