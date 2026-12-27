<script lang="ts">
  // The task list a turn wrote (design spec 7): ✓ done (struck), ■ the one
  // at work, □ to do; the row says "2 of 4" and the current one.
  import { Icon } from "../../lib/ui";
  import type { Item } from "../../lib/contract";

  let { item }: { item: Item<"todo"> } = $props();
  const rows = $derived(item.fields.items ?? []);
  const done = $derived(rows.filter((r) => r.status === "completed").length);
  const current = $derived(rows.find((r) => r.status === "in_progress"));
  let open = $state(false);
</script>

<div class="todo" data-kind="todo">
  <button type="button" class="head" aria-expanded={open} onclick={() => (open = !open)}>
    <span class="flag"></span>
    <Icon name="tasks" size={16} style="color: var(--accent); flex: none" />
    <span class="label">Tasks</span>
    <span class="what">{done} of {rows.length}{current ? ` · ${current.text}` : ""}</span>
    <Icon name={open ? "chevron-down" : "chevron-right"} size={14} style="color: var(--text-3); flex: none; margin-left: auto" />
  </button>
  {#if open}
    <ul class="kd-unfold">
      {#each rows as r, i (i)}
        <li class={r.status}>
          <span class="m">{r.status === "completed" ? "✓" : r.status === "in_progress" ? "■" : r.status === "cancelled" ? "–" : "□"}</span>{r.text}
        </li>
      {/each}
    </ul>
  {/if}
</div>

<style>
  .todo {
    display: flex;
    flex-direction: column;
    gap: 4px;
  }
  .head {
    display: flex;
    align-items: center;
    gap: 8px;
    min-height: 28px;
    padding: 0 8px;
    margin: 0 -8px;
    width: calc(100% + 16px);
    border: 0;
    border-radius: 8px;
    background: transparent;
    text-align: left;
    font: 400 13px/18px var(--font);
    color: var(--text-2);
  }
  .head:hover {
    background: var(--surface-1);
  }
  .flag {
    width: 14px;
    flex: none;
  }
  .label {
    font-weight: 600;
    color: var(--text);
    min-width: 56px;
  }
  .what {
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  ul {
    list-style: none;
    margin: 0;
    padding: 0 0 0 22px;
    display: flex;
    flex-direction: column;
    gap: 2px;
    font: 400 13px/20px var(--font);
  }
  li {
    display: flex;
    gap: 8px;
    color: var(--text-2);
  }
  .m {
    width: 12px;
    flex: none;
  }
  .completed {
    color: var(--text-3);
    text-decoration: line-through;
  }
  .completed .m {
    color: var(--ok);
    text-decoration: none;
  }
  .in_progress {
    color: var(--accent);
    font-weight: 600;
  }
</style>
