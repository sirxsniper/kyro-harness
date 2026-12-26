<script lang="ts">
  // One settings row (spec 8j): the label and its line on the left, the
  // control on the right, a note under them, and the change's own word
  // ("Saved", or what went wrong) beside the control for a moment.
  import type { Snippet } from "svelte";
  import Icon from "./Icon.svelte";
  import type { Said } from "../engine.svelte";

  let {
    label,
    desc,
    labelFor,
    note,
    noteLevel = "warn",
    said,
    lead,
    extra,
    children,
    id,
  }: {
    label: string;
    desc?: string;
    /** The control's id, when the label names an input. */
    labelFor?: string;
    note?: string;
    noteLevel?: "warn" | "bad" | "quiet";
    said?: Said;
    lead?: Snippet;
    extra?: Snippet;
    children?: Snippet;
    id?: string;
  } = $props();
</script>

<div class="row" {id}>
  <div class="row-text">
    {#if labelFor}
      <label class="row-label" for={labelFor}>{@render lead?.()}{label}</label>
    {:else}
      <span class="row-label">{@render lead?.()}{label}</span>
    {/if}
    {#if desc}<span class="row-desc">{desc}</span>{/if}
    {@render extra?.()}
    {#if note}
      <span class={["row-note", noteLevel]}><Icon name={noteLevel === "bad" ? "warn" : "info"} size={12} />{note}</span>
    {/if}
  </div>
  {#if children || said}
    <div class="row-ctl">
      {#if said}
        <span class={["saved", said.level]} role="status">
          {#if said.level === "ok"}<Icon name="check" size={12} />{:else if said.level === "error"}<Icon name="warn" size={12} />{/if}{said.text}
        </span>
      {/if}
      {@render children?.()}
    </div>
  {/if}
</div>
