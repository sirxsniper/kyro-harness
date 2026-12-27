<script lang="ts">
  // The queue strip (design spec 6g): messages sent while Kyro works, with
  // when Kyro reads them, and Take back (Alt ↑) to put the unread ones back
  // in the box.
  import type { QueuedMessage } from "../../../lib/contract";

  let { queue, canTakeBack, ontakeback }: { queue: QueuedMessage[]; canTakeBack: boolean; ontakeback: () => void } = $props();

  const words: Record<QueuedMessage["when"], string> = {
    next_step: "At its next step",
    after_step: "When this step finishes",
    after_turn: "After this turn",
  };
</script>

<div class="queue" aria-label="Messages Kyro has not read yet">
  {#each queue as q (q.id)}
    <div class="row kd-pop">
      <span class={["when", q.when]}>{words[q.when] ?? q.when}</span>
      <span class="text" title={q.text}>{q.text}</span>
      {#if canTakeBack}
        <button type="button" title="Take back (Alt ↑)" onclick={ontakeback}>Take back</button>
      {/if}
    </div>
  {/each}
</div>

<style>
  .queue {
    width: 100%;
    max-width: 760px;
    margin: 0 auto;
    display: flex;
    flex-direction: column;
    gap: 4px;
  }
  .row {
    display: flex;
    align-items: center;
    gap: 10px;
    min-height: 32px;
    padding: 0 6px 0 12px;
    border-radius: 9px;
    background: var(--surface-1);
    border: 1px solid var(--line-soft);
  }
  .when {
    font: 600 10.5px/1 var(--font);
    letter-spacing: 0.06em;
    text-transform: uppercase;
    color: var(--cyan-text);
    white-space: nowrap;
  }
  .when.after_turn {
    color: var(--text-2);
  }
  .text {
    flex: 1;
    min-width: 0;
    font: 400 13px/18px var(--font);
    color: var(--text);
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  button {
    height: 28px;
    padding: 0 10px;
    border-radius: var(--r-btn);
    border: 0;
    background: transparent;
    color: var(--text-2);
    font: 500 12.5px/1 var(--font);
    white-space: nowrap;
  }
  button:hover {
    background: var(--surface-3);
    color: var(--text);
  }
</style>
