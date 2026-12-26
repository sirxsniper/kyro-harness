<script lang="ts">
  // The bench's result card in the conversation (design spec 7): a card
  // as wide as the column, the test's name and how it ended, its prompt,
  // then the rows (labels 96 px, the folder in Mono with Copy, Try it and
  // Report as links to the run's files) and, on the last run, Rate it 1-10
  // with a note (/bench rate).
  import "../panel.css";
  import Icon from "../Icon.svelte";
  import { runCommand } from "../lib/commands";
  import { benchFolder, namedFile, type BenchCard } from "../lib/bench";
  import { copyText, openFile, Toasts } from "../lib/host.svelte";
  import type { Session } from "../../../lib/session/store.svelte";

  let { card, session, last = false }: { card: BenchCard; session: Session; /** The session's last bench run: it can be rated. */ last?: boolean } = $props();

  const toasts = new Toasts();
  const marks = { finished: ["✓", "Finished"], stopped: ["■", "Stopped"], failed: ["✗", "Failed"] } as const;
  const shownFolder = $derived(card.rows.find((r) => r.label === "Folder")?.value ?? "");
  // The run's folder in full: the desktop part names the last run's.
  const folder = $derived(benchFolder(shownFolder, session.t.state.desktop?.bench?.folder));
  const full = $derived(folder !== shownFolder);

  let rating = $state<number | undefined>();
  let note = $state("");
  let rated = $state(false);
  async function rate() {
    if (!rating) return;
    const ack = await runCommand(session, "bench", `rate ${rating}${note.trim() ? " " + note.trim() : ""}`, toasts);
    if (ack) rated = true;
  }

  // A file of the run's folder, opened with its app (a page in the browser).
  function open(file: string) {
    const sep = folder.includes("\\") ? "\\" : "/";
    void openFile(folder + sep + file.replace(/[\\/]/g, sep), "default", undefined, undefined, toasts);
  }
</script>

<div class="kdp bc" data-kind="bench_result">
  <div class="top">
    <span class="kicker">Bench</span>
    <span class="name">{card.name}</span>
    {#if card.category}<span class="cat">· {card.category}</span>{/if}
    <span class={["state", card.state]}>{marks[card.state][0]} {marks[card.state][1]}</span>
  </div>
  {#if card.prompt}<p class="prompt">{card.prompt}</p>{/if}
  <dl class="rows">
    {#each card.rows as r (r.label)}
      <dt>{r.label}</dt>
      {#if r.label === "Folder"}
        <dd class="folder">
          <span class="kdp-mono path">{#each r.value.split(/(?<=[\\/])/) as part, i (i)}{part}<wbr />{/each}</span>
          <button type="button" class="kdp-btn ghost small" onclick={() => copyText(folder, "the bench's folder", toasts)}><Icon name="copy" size={14} />Copy</button>
        </dd>
      {:else if (r.label === "Try it" || r.label === "Report") && full && namedFile(r.value)}
        {const file = $derived(namedFile(r.value)!)}
        <dd><button type="button" class="link" title={`Opens ${file}`} onclick={() => open(file)}>{r.value}</button></dd>
      {:else}
        <dd class={[r.label === "Outcome" && card.state]}>{r.value}</dd>
      {/if}
    {/each}
  </dl>
  {#if last && card.state !== "stopped"}
    <div class="rate">
      {#if rated}
        <span class="done"><Icon name="check" size={14} />Rated {rating} of 10{note.trim() ? ": " + note.trim() : ""}</span>
      {:else}
        <span class="rl">Rate it</span>
        <div class="kdp-seg" role="radiogroup" aria-label="Your score, 1 to 10">
          {#each [1, 2, 3, 4, 5, 6, 7, 8, 9, 10] as n (n)}
            <button type="button" role="radio" aria-checked={rating === n} onclick={() => (rating = n)}>{n}</button>
          {/each}
        </div>
        <input class="note" placeholder="A note, if you like" aria-label="A note on your score" bind:value={note} onkeydown={(e) => e.key === "Enter" && rate()} />
        <button type="button" class="kdp-btn small" disabled={!rating} onclick={rate}>Rate</button>
      {/if}
    </div>
  {/if}
</div>

<style>
  .bc {
    width: 100%;
    display: flex;
    flex-direction: column;
    gap: 8px;
    padding: 12px 14px;
    border-radius: 10px;
    background: var(--p-s2);
    border: 1px solid var(--p-line-soft);
    min-width: 0;
  }
  .top {
    display: flex;
    align-items: baseline;
    gap: 8px;
    min-width: 0;
    font: 600 14px/20px var(--p-ui);
  }
  .kicker {
    flex: none;
    font: 700 11px/16px var(--p-ui);
    letter-spacing: 0.06em;
    text-transform: uppercase;
    color: var(--p-accent);
  }
  .name {
    min-width: 0;
    color: var(--p-text);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .cat {
    flex: none;
    font-weight: 400;
    color: var(--p-text-3);
  }
  .state {
    margin-left: auto;
    flex: none;
    font: 600 13px/20px var(--p-ui);
  }
  .state.finished {
    color: var(--p-ok);
  }
  .state.stopped {
    color: var(--p-warn);
  }
  .state.failed {
    color: var(--p-bad);
  }
  .prompt {
    margin: 0;
    font: 400 13px/20px var(--p-ui);
    color: var(--p-text-2);
    white-space: pre-wrap;
  }
  .rows {
    margin: 0;
    display: grid;
    grid-template-columns: 96px minmax(0, 1fr);
    gap: 4px 12px;
    font: 400 13px/20px var(--p-ui);
  }
  dt {
    color: var(--p-text-3);
  }
  dd {
    margin: 0;
    min-width: 0;
    color: var(--p-text);
    overflow-wrap: break-word;
  }
  dd.stopped {
    color: var(--p-warn);
  }
  dd.failed {
    color: var(--p-bad);
  }
  .folder {
    display: flex;
    align-items: flex-start;
    gap: 8px;
  }
  .path {
    min-width: 0;
    font-size: 12.5px;
    line-height: 20px;
    /* breaks after a separator (<wbr>), never inside a name */
    overflow-wrap: break-word;
    word-break: normal;
  }
  .folder :global(.kdp-btn) {
    margin: -4px 0;
  }
  .link {
    border: 0;
    padding: 0;
    background: transparent;
    color: var(--p-cyan-text);
    text-align: left;
    font: inherit;
    text-decoration: underline;
    text-underline-offset: 2px;
  }
  .rate {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 8px 10px;
    padding-top: 8px;
    border-top: 1px solid var(--p-line-soft);
  }
  .rl {
    font: 500 13px/20px var(--p-ui);
    color: var(--p-text-3);
    width: 96px;
  }
  .rate .kdp-seg > button {
    min-width: 26px;
    padding: 0 6px;
    font-variant-numeric: tabular-nums;
  }
  .note {
    flex: 1 1 160px;
    min-width: 0;
    height: 28px;
    padding: 0 10px;
    border-radius: 8px;
    border: 1px solid var(--p-line-strong);
    background: var(--p-bg);
    color: var(--p-text);
    font: 400 13px var(--p-ui);
  }
  .done {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    font: 500 13px/20px var(--p-ui);
    color: var(--p-ok);
  }
</style>
