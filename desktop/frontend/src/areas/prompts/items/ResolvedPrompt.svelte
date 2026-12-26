<script lang="ts">
  // A prompt that was answered, as it stays in the conversation: one quiet
  // line ("✓ You agreed: Yes, these are right", "✗ Declined: use port
  // 3001"). The open one is the prompt host's; this draws the rest.
  import type { Item } from "../../../lib/contract";
  import { resolvedWords } from "../logic";

  let { item }: { item: Item } = $props();
  const w = $derived(resolvedWords(item));
</script>

{#if w}
  <div class={["line", w.mark]} data-kdp="resolved">
    <span class="mark" aria-hidden="true">{w.mark === "yes" ? "✓" : w.mark === "no" ? "✗" : "·"}</span>
    <span>{w.text}</span>
  </div>
{/if}

<style>
  .line {
    display: flex;
    gap: 6px;
    align-items: baseline;
    font: 400 12.5px/18px var(--font);
    color: var(--text-3);
    overflow-wrap: anywhere;
  }
  .yes .mark {
    color: var(--ok);
  }
  .no .mark {
    color: var(--bad);
  }
</style>
