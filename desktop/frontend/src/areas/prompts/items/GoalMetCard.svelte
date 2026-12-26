<script lang="ts">
  // "Goal met" (design spec 7, Goal met card; the `goal` item, card "met"):
  // the goal and each criterion that passed after the last change, as the
  // session's goal part has them.
  import type { Item } from "../../../lib/contract";
  import type { Session } from "../../../lib/session/store.svelte";
  import { plural } from "../logic";

  let { item, session }: { item: Item<"goal">; session?: Session } = $props();
  const f = $derived(item.fields);
  const goal = $derived(session?.t.state.desktop?.goal);
  const criteria = $derived(goal && goal.text === f.text ? goal.criteria : []);
</script>

<article class="met" data-kdp="goal" aria-label="Goal met">
  <div class="head">✓ Goal met{f.turns ? " · " + plural(f.turns, "turn", "turns") : ""}</div>
  <p class="goal">{f.text}</p>
  {#if criteria.length}
    <ul>
      {#each criteria as c, i (i)}
        <li><span class="mark" aria-hidden="true">✓</span><code>{c.text}</code>{#if c.proves}<span>{" — " + c.proves}</span>{/if}</li>
      {/each}
    </ul>
  {/if}
</article>

<style>
  .met {
    background: var(--surface-2);
    border: 1px solid var(--goal-line);
    border-radius: var(--r-card);
    padding: 12px 16px;
    display: flex;
    flex-direction: column;
    gap: 8px;
    color: var(--text);
  }
  .head {
    font: 600 14px/20px var(--font);
    color: var(--ok-text);
  }
  .goal {
    margin: 0;
    font: 400 14px/22px var(--font);
  }
  ul {
    list-style: none;
    margin: 0;
    padding: 0;
    display: flex;
    flex-direction: column;
    gap: 4px;
    font: 400 13px/20px var(--font);
  }
  li {
    display: flex;
    flex-wrap: wrap;
    gap: 0 8px;
    align-items: baseline;
  }
  .mark {
    color: var(--ok);
  }
  code {
    font: 400 12.5px var(--mono);
    color: var(--cyan-text);
  }
</style>
