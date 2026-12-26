<script lang="ts">
  // The tray (design spec 6d): what goes with the message, above its text:
  // file chips (a project file's lines can be changed: #20-45), picture
  // thumbnails, paste chips. Each has its own remove button.
  import Icon from "../../../lib/ui/Icon.svelte";
  import type { TrayItem } from "../draft.svelte";
  import { bytes, count } from "../format";

  let { items, onremove, onrange }: { items: TrayItem[]; onremove: (id: number) => void; onrange: (id: number, range: string) => void } = $props();

  let editing = $state<number | undefined>();
  let from = $state("");
  let to = $state("");

  function edit(it: Extract<TrayItem, { kind: "mention" }>) {
    editing = it.id;
    const [a, b] = (it.range ?? "").split("-");
    from = a ?? "";
    to = b ?? "";
  }

  function save(id: number) {
    const a = from.trim();
    const b = to.trim();
    onrange(id, a && /^\d+$/.test(a) ? (b && /^\d+$/.test(b) && b !== a ? `${a}-${b}` : a) : "");
    editing = undefined;
  }

  function nameOf(it: TrayItem): string {
    return it.kind === "mention" ? it.name : it.kind === "paste" ? it.label : it.file.name;
  }
</script>

<div class="tray" role="list" aria-label="Attached">
  {#each items as it (it.id)}
    {#if it.kind === "picture"}
      <span class="pic kd-pop" role="listitem">
        <img src={it.file.preview || it.url} alt={it.file.name} title={it.file.name} />
        <button type="button" class="x round" aria-label="Remove {it.file.name}" onclick={() => onremove(it.id)}><Icon name="close" size={10} /></button>
      </span>
    {:else if it.kind === "paste"}
      <span class="chip paste kd-pop" role="listitem">
        <Icon name="text" size={12} />
        <span>{it.label} · {count(it.lines)} {it.lines === 1 ? "line" : "lines"} · {bytes(it.size)}</span>
        <button type="button" class="x" aria-label="Remove {it.label}" onclick={() => onremove(it.id)}><Icon name="close" size={12} /></button>
      </span>
    {:else}
      <span class="chip file kd-pop" role="listitem" title={it.kind === "mention" ? it.path : it.file.path}>
        <Icon name="file" size={14} />
        <span>{nameOf(it)}</span>
        {#if it.kind === "mention"}
          {#if editing === it.id}
            <span class="range" role="group" aria-label="Lines of {it.name}">
              <label class="sr-only" for="kdc-from-{it.id}">From line</label>
              <!-- svelte-ignore a11y_autofocus -->
              <input id="kdc-from-{it.id}" inputmode="numeric" placeholder="from" bind:value={from} autofocus onkeydown={(e) => e.key === "Enter" && save(it.id)} />
              <span aria-hidden="true">-</span>
              <label class="sr-only" for="kdc-to-{it.id}">To line</label>
              <input
                id="kdc-to-{it.id}"
                inputmode="numeric"
                placeholder="to"
                bind:value={to}
                onkeydown={(e) => {
                  if (e.key === "Enter") save(it.id);
                  if (e.key === "Escape") {
                    e.stopPropagation();
                    editing = undefined;
                  }
                }}
                onblur={() => save(it.id)} />
            </span>
          {:else}
            <button type="button" class="lines" title="Change the lines" onclick={() => edit(it)}>{it.range ? "#" + it.range : "#lines"}</button>
          {/if}
          {#if it.detail}<span class="meta">{it.detail}</span>{/if}
        {:else}
          <span class="meta">{bytes(it.file.size)}</span>
        {/if}
        <button type="button" class="x" aria-label="Remove {nameOf(it)}" onclick={() => onremove(it.id)}><Icon name="close" size={12} /></button>
      </span>
    {/if}
  {/each}
</div>

<style>
  .tray {
    display: flex;
    flex-wrap: wrap;
    align-items: flex-end;
    gap: 8px;
    padding: 12px 12px 0;
  }
  .chip {
    height: 28px;
    padding: 0 2px 0 8px;
    border-radius: 7px;
    display: inline-flex;
    align-items: center;
    gap: 6px;
    white-space: nowrap;
    max-width: 100%;
    min-width: 0;
  }
  .chip > span:not(.meta, .range) {
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .file {
    background: var(--surface-1);
    border: 1px solid var(--line);
    font: 400 12.5px/1 var(--mono);
    color: var(--text);
  }
  .file > :global(svg) {
    color: var(--text-2);
  }
  .paste {
    background: var(--code-bg);
    border: 1px solid var(--code-line);
    font: 400 12px/1 var(--mono);
    color: var(--cyan-text);
  }
  .meta {
    color: var(--text-3);
    font: 400 12px/1 var(--font);
  }
  .lines {
    border: 0;
    padding: 0;
    background: transparent;
    color: var(--cyan-text);
    font: 400 12.5px/1 var(--mono);
  }
  .range {
    display: inline-flex;
    align-items: center;
    gap: 2px;
    color: var(--text-3);
  }
  .range input {
    width: 44px;
    height: 22px;
    padding: 0 4px;
    border-radius: 5px;
    border: 1px solid var(--line-strong);
    background: var(--bg);
    color: var(--text);
    font: 400 12px/1 var(--mono);
  }
  .x {
    width: 24px;
    height: 24px;
    border-radius: 6px;
    border: 0;
    padding: 0;
    background: transparent;
    color: var(--text-3);
    display: inline-flex;
    align-items: center;
    justify-content: center;
    flex: none;
  }
  .x:hover {
    background: var(--surface-3);
    color: var(--text);
  }
  .pic {
    position: relative;
    width: 56px;
    height: 56px;
    flex: none;
    display: block;
  }
  .pic img {
    width: 100%;
    height: 100%;
    border-radius: var(--r-btn);
    border: 1px solid var(--line);
    object-fit: cover;
    background: var(--surface-1);
    display: block;
  }
  .x.round {
    position: absolute;
    top: -6px;
    right: -6px;
    width: 18px;
    height: 18px;
    border-radius: 50%;
    border: 1px solid var(--line);
    background: var(--surface-3);
    color: var(--text);
  }
</style>
