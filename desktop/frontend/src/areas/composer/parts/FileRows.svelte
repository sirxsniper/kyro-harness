<script lang="ts">
  // Project files as the @ list and the Attach search show them: the file's
  // name first with its matched letters in cyan, then its folder, then its
  // size or "image". A listbox whose rows the caller's field drives
  // (aria-activedescendant), so the focus stays in the field.
  import Icon from "../../../lib/ui/Icon.svelte";
  import { splitPath, type FileRow } from "../text";

  let { id, rows, selected, label, onpick, onhover }: { id: string; rows: FileRow[]; selected: number; label: string; onpick: (i: number) => void; onhover: (i: number) => void } = $props();

  const picture = (p: string) => /\.(png|jpe?g|gif|webp|bmp|svg)$/i.test(p);
</script>

<div class="rows kd-thin-scroll" role="listbox" {id} aria-label={label}>
  {#each rows as r, i (r.path)}
    {const parts = $derived(splitPath(r.path, r.hits))}
    <!-- svelte-ignore a11y_click_events_have_key_events (the field's keys drive the list) -->
    <div
      role="option"
      id="{id}-{i}"
      tabindex="-1"
      aria-selected={i === selected}
      class={["row", { on: i === selected }]}
      onmousedown={(e) => e.preventDefault()}
      onclick={() => onpick(i)}
      onmousemove={() => i !== selected && onhover(i)}>
      {#if picture(r.path)}<Icon name="image" size={14} class="img" />{:else}<Icon name="file" size={14} />{/if}
      <span class="name">{#each parts.name as s, j (j)}<span class={{ hit: s.hit }}>{s.t}</span>{/each}</span>
      <span class="dir">{parts.dir}</span>
      <span class="size">{r.detail ?? (picture(r.path) ? "image" : "")}</span>
    </div>
  {/each}
</div>

<style>
  .rows {
    display: flex;
    flex-direction: column;
    gap: 1px;
    max-height: calc(8 * 31px);
    overflow-y: auto;
  }
  .row {
    display: flex;
    align-items: center;
    gap: 8px;
    height: 30px;
    flex: none;
    padding: 0 10px;
    border-radius: 7px;
    color: var(--text);
    font: 400 12.5px/1 var(--mono);
    cursor: pointer;
  }
  .row > :global(svg) {
    color: var(--text-2);
  }
  .row > :global(svg.img) {
    color: var(--purple);
  }
  .on {
    background: var(--selection);
  }
  .name {
    white-space: nowrap;
  }
  .hit {
    color: var(--cyan-text);
  }
  .dir {
    flex: 1;
    min-width: 0;
    color: var(--text-3);
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .size {
    font: 400 12px/1 var(--font);
    color: var(--text-3);
    white-space: nowrap;
  }
</style>
