<script lang="ts" generics="T extends string">
  // A select (spec 4, Select) whose choices the window knows: the button
  // shows the one chosen, a menu offers the rest.
  import Icon from "./Icon.svelte";
  import Menu from "./Menu.svelte";

  let {
    label,
    options,
    value,
    disabled = false,
    busy = false,
    onchange,
  }: {
    /** The accessible name ("Compact when idle"). */
    label: string;
    options: { value: T; label: string }[];
    value: T | undefined;
    disabled?: boolean;
    busy?: boolean;
    onchange: (v: T) => void;
  } = $props();

  const shown = $derived(options.find((o) => o.value === value)?.label ?? "…");
</script>

<span class={["choice", { off: disabled }]} aria-busy={busy ? "true" : undefined}>
  <Menu
    {label}
    triggerLabel="{label}: {shown}"
    align="start"
    triggerClass="sel"
    items={options.map((o) => ({ label: o.label, checked: o.value === value, disabled: disabled || busy, onselect: () => o.value !== value && onchange(o.value) }))}>
    {#snippet trigger()}
      <span class="t">{shown}</span>
      <Icon name={busy ? "spinner" : "chevron-down"} spin={busy} />
    {/snippet}
  </Menu>
</span>

<style>
  .choice :global(.sel) {
    height: 32px;
    min-width: 120px;
    padding: 0 10px 0 12px;
    border-radius: 8px;
    border: 1px solid var(--k-line-strong);
    background: var(--k-bg);
    color: var(--k-text);
    font: 400 13px/1 var(--k-font);
    display: inline-flex;
    align-items: center;
    justify-content: space-between;
    gap: 10px;
  }
  .choice :global(.sel:hover) {
    border-color: var(--k-text3);
  }
  .choice :global(.sel svg) {
    color: var(--k-text3);
  }
  .choice.off :global(.sel) {
    opacity: 0.55;
    pointer-events: none;
  }
  .t {
    white-space: nowrap;
  }
</style>
