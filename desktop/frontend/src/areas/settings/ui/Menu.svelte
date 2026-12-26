<script lang="ts" module>
  let next = 0;
  export interface MenuItem {
    label: string;
    desc?: string;
    side?: string;
    icon?: import("../icons").IconName;
    danger?: boolean;
    disabled?: boolean;
    checked?: boolean;
    /** A separator before this item. */
    sep?: boolean;
    /** A small caption before this item. */
    head?: string;
    onselect: () => void;
  }
</script>

<script lang="ts">
  // A menu behind a button (spec 4, Popover / menu), on the platform's
  // popover (light dismiss, Esc) and anchor positioning: no script places it.
  import type { Snippet } from "svelte";
  import Icon from "./Icon.svelte";

  let {
    label,
    items,
    trigger,
    triggerClass = "btn icon",
    triggerLabel,
    align = "end",
  }: {
    /** The button's accessible name ("More for github"). */
    label: string;
    items: MenuItem[];
    /** The button's look (default: the more icon). */
    trigger?: Snippet;
    triggerClass?: string;
    /** The button's accessible name when it shows a trigger (a select: "Compact when idle: After 10 min"). */
    triggerLabel?: string;
    align?: "start" | "end";
  } = $props();

  const id = `kds-menu-${++next}`;
  let pop: HTMLDivElement;
  let open = $state(false);

  function toggled(e: ToggleEvent) {
    open = e.newState === "open";
    if (open) queueMicrotask(() => (pop.querySelector(".mi:not([aria-disabled='true'])") as HTMLElement | null)?.focus());
  }

  function key(e: KeyboardEvent) {
    const all = [...pop.querySelectorAll<HTMLElement>(".mi:not([aria-disabled='true'])")];
    const i = all.indexOf(document.activeElement as HTMLElement);
    let n = -1;
    if (e.key === "ArrowDown") n = (i + 1) % all.length;
    else if (e.key === "ArrowUp") n = (i - 1 + all.length) % all.length;
    else if (e.key === "Home") n = 0;
    else if (e.key === "End") n = all.length - 1;
    if (n < 0) return;
    e.preventDefault();
    all[n]?.focus();
  }

  function choose(it: MenuItem) {
    if (it.disabled) return;
    pop.hidePopover();
    it.onselect();
  }
</script>

<button
  type="button"
  class={triggerClass}
  aria-label={triggerLabel ?? (trigger ? undefined : label)}
  aria-haspopup="menu"
  aria-expanded={open}
  popovertarget={id}
  style:anchor-name={"--" + id}>
  {#if trigger}{@render trigger()}{:else}<Icon name="more" size={18} />{/if}
</button>
<div
  {id}
  bind:this={pop}
  popover="auto"
  role="menu"
  tabindex="-1"
  aria-label={label}
  class={["kds-pop", "menu", align]}
  style:position-anchor={"--" + id}
  ontoggle={toggled}
  onkeydown={key}>
  {#if open}
    {#each items as it, i (i)}
      {#if it.sep}<div role="separator" class="sep"></div>{/if}
      {#if it.head}<div class="mi-head">{it.head}</div>{/if}
      <button
        type="button"
        role={it.checked === undefined ? "menuitem" : "menuitemradio"}
        aria-checked={it.checked}
        aria-disabled={it.disabled ? "true" : undefined}
        class={["mi", { danger: it.danger }]}
        onclick={() => choose(it)}>
        {#if it.icon}<Icon name={it.icon} />{/if}
        <span class="mi-text"><span>{it.label}</span>{#if it.desc}<span class="mi-desc">{it.desc}</span>{/if}</span>
        {#if it.side}<span class="mi-side">{it.side}</span>{/if}
        {#if it.checked}<Icon name="check" size={14} />{/if}
      </button>
    {/each}
  {/if}
</div>

<style>
  .menu {
    position-try-fallbacks: flip-block, flip-inline;
    top: anchor(bottom);
    margin-top: 4px;
    width: max-content;
  }
  .menu.end {
    right: anchor(right);
  }
  .menu.start {
    left: anchor(left);
  }
</style>
