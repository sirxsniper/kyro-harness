<script lang="ts">
  // A plan's checklist as the plan box shows it (docs/checklist.md §2.14,
  // checklist.Render(Box)): its counts, what you asked for and what the
  // work needs, each item with how it is proven and its command, the nice
  // ones in one line, what was left out and why, and Kyro's notes.
  // Approving the plan locks it; Change it says what to add, remove or move.
  import type { ChecklistBox } from "../../panel/lib/checklist";

  let { box }: { box: ChecklistBox } = $props();
</script>

<div class="clbox" data-kdp="checklist-box">
  {#if box.counts}<p class="counts">{box.counts}</p>{/if}
  {#each box.groups as g (g.name)}
    <div class="cap">{g.name} <span class="n">{g.items.length}</span></div>
    <ul class="items">
      {#each g.items as it (it.id)}
        <li>
          <code class="id">{it.id}</code>
          <div class="it">
            <span class="t">{it.text}</span>
            <span class="how">{it.proof}{#if it.cmd}{": "}<code class="cmd">{it.cmd}</code>{/if}{#if it.why}<span class="why">{" · " + it.why}</span>{/if}</span>
          </div>
        </li>
      {/each}
    </ul>
  {/each}
  {#if box.nice.length}<p class="line"><span class="cap inline">Nice</span>{box.nice.join(", ")}</p>{/if}
  {#if box.leftOut}<p class="line"><span class="cap inline">Left out</span>{box.leftOut}</p>{/if}
  {#each box.notes as n, i (i)}<p class="note">{n}</p>{/each}
</div>

<style>
  .clbox {
    display: flex;
    flex-direction: column;
    gap: 6px;
    min-width: 0;
  }
  .counts {
    margin: 0;
    font: 600 13px/20px var(--font);
    color: var(--text);
    font-variant-numeric: tabular-nums;
  }
  .cap {
    margin-top: 4px;
    font: 600 11px/16px var(--font);
    letter-spacing: 0.06em;
    text-transform: uppercase;
    color: var(--text-3);
  }
  .cap .n {
    font-weight: 400;
    letter-spacing: 0;
  }
  .cap.inline {
    margin: 0 8px 0 0;
  }
  .items {
    list-style: none;
    margin: 0;
    padding: 0;
    display: flex;
    flex-direction: column;
    gap: 4px;
  }
  .items li {
    display: grid;
    grid-template-columns: minmax(84px, max-content) minmax(0, 1fr);
    gap: 0 10px;
    align-items: baseline;
  }
  .id {
    font: 500 12px/20px var(--mono);
    color: var(--accent-text);
    white-space: nowrap;
  }
  .it {
    display: flex;
    flex-direction: column;
    min-width: 0;
  }
  .t {
    font: 400 13px/20px var(--font);
    color: var(--text);
    overflow-wrap: anywhere;
  }
  .how {
    font: 400 12px/18px var(--font);
    color: var(--text-3);
    overflow-wrap: anywhere;
  }
  .cmd {
    font: 400 12px/18px var(--mono);
    color: var(--text-2);
  }
  .why {
    color: var(--text-2);
  }
  .line,
  .note {
    margin: 0;
    font: 400 12.5px/20px var(--font);
    color: var(--text-2);
    overflow-wrap: anywhere;
  }
  .note {
    color: var(--text-3);
  }
  @container (max-width: 520px) {
    .items li {
      grid-template-columns: minmax(0, 1fr);
    }
  }
</style>
