<script lang="ts">
  // One settings row (spec 8j): the label and its line on the left, the
  // control on the right, a note under them. A change's "Saved" shows for
  // a moment on the label's line, and what went wrong as a note under the
  // line, so the control never moves or wraps while they come and go.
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
    <span class="row-head">
      {#if labelFor}
        <label class="row-label" for={labelFor}>{@render lead?.()}{label}</label>
      {:else}
        <span class="row-label">{@render lead?.()}{label}</span>
      {/if}
      {#if said?.level === "ok"}
        <span class="saved ok" role="status"><Icon name="check" size={12} />{said.text}</span>
      {/if}
    </span>
    {#if desc}<span class="row-desc">{desc}</span>{/if}
    {@render extra?.()}
    {#if note}
      <span class={["row-note", noteLevel]}><Icon name={noteLevel === "bad" ? "warn" : "info"} size={12} />{note}</span>
    {/if}
    {#if said && said.level !== "ok"}
      <span class={["row-note", "said", said.level === "error" ? "bad" : said.level === "info" ? "quiet" : "warn"]} role="status"
        ><Icon name={said.level === "info" ? "info" : "warn"} size={12} />{said.text}</span>
    {/if}
  </div>
  {#if children}
    <div class="row-ctl">
      {@render children()}
    </div>
  {/if}
</div>
