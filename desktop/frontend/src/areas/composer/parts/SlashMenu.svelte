<script lang="ts">
  // The slash menu (design spec 6e): the palette's rows above the box while
  // a command is typed: groups when nothing follows "/", else the matches
  // (exact names first, then names, then other tools' names), the chosen
  // command's usage under them. The box keeps the focus; ↑↓ choose, Enter
  // runs, Tab completes, Esc closes (the composer handles the keys).
  import Icon from "../../../lib/ui/Icon.svelte";
  import Kbd from "../../../lib/ui/Kbd.svelte";
  import type { Match } from "../commands";

  let {
    id,
    matches,
    selected,
    working,
    grouped,
    choices,
    onpick,
    onhover,
  }: {
    id: string;
    matches: Match[];
    selected: number;
    working: boolean;
    /** Nothing typed after "/": the rows under their groups. */
    grouped: boolean;
    /** The typed command's own choices (/diff session), when it takes some. */
    choices?: { label: string; value: string }[];
    onpick: (i: number) => void;
    onhover: (i: number) => void;
  } = $props();

  let list = $state<HTMLElement>();

  // matches come in their groups' order; a group's head before its first row
  const rows = $derived(matches.map((m, i) => ({ m, i, head: grouped && (i === 0 || matches[i - 1].cmd.group !== m.cmd.group) ? m.cmd.group : undefined })));
  const chosen = $derived(matches[selected]);
  // the names' column fits the longest name listed ("/skill:create-agent"
  // whole), one ch a letter in the mono face: 128px at least, at most half
  // the row, where the description takes the ellipsis instead
  const nameCh = $derived(matches.reduce((n, m) => Math.max(n, m.cmd.name.length + 1), 0));

  $effect(() => {
    // keep the chosen row in view
    void selected;
    list?.querySelector('[aria-selected="true"]')?.scrollIntoView({ block: "nearest" });
  });
</script>

<div class="menu kd-pop" aria-label="Commands">
  <div class="rows" role="listbox" {id} aria-label="Commands" bind:this={list} style:--kdc-name-w="{nameCh}ch">
    {#each rows as r (r.m.cmd.name)}
      {#if r.head}<div class="head" role="presentation">{r.head}</div>{/if}
      {const off = $derived(working && r.m.cmd.waits)}
      <!-- svelte-ignore a11y_click_events_have_key_events (the box's keys drive the list) -->
      <div
        role="option"
        id="{id}-{r.i}"
        tabindex="-1"
        aria-selected={r.i === selected}
        aria-disabled={off ? "true" : undefined}
        class={["row", { on: r.i === selected, off }]}
        onmousedown={(e) => e.preventDefault()}
        onclick={() => onpick(r.i)}
        onmousemove={() => r.i !== selected && onhover(r.i)}>
        <Icon name={r.m.cmd.icon} size={16} />
        <span class={["name", { skill: r.m.cmd.group === "Skills" }]}
          >/{#if r.m.hit}{r.m.cmd.name.slice(0, r.m.hit[0])}<span class="hit">{r.m.cmd.name.slice(r.m.hit[0], r.m.hit[1])}</span>{r.m.cmd.name.slice(r.m.hit[1])}{:else}{r.m.cmd.name}{/if}</span>
        <span class="desc">
          {#if off}Kyro is working; stop it first (Esc){:else if r.m.alias}{r.m.alias[0].toUpperCase() + r.m.alias.slice(1)}: runs /{r.m.cmd.name}, {r.m.cmd.description.toLowerCase()}{:else}{r.m.cmd.description}{/if}
        </span>
        {#if r.m.alias}<span class="tag">alias</span>{/if}
        {#if r.m.cmd.tag}<span class="tag box">{r.m.cmd.tag}</span>{/if}
        {#if r.m.cmd.key}<Kbd keys={r.m.cmd.key.replace(/ /g, "+").replace("Esc+Esc", "Escape Escape")} />{/if}
      </div>
    {/each}
    {#if !matches.length}
      <div class="none">No command named that. Esc closes the list.</div>
    {/if}
  </div>
  {#if choices?.length}
    <div class="choices" aria-label="Choices">
      {#each choices as c (c.value)}
        <span class="choice">{c.label}</span>
      {/each}
    </div>
  {/if}
  {#if chosen}
    <div class="sep" role="separator"></div>
    <div class="usage">{chosen.cmd.usage ?? "/" + chosen.cmd.name}</div>
  {/if}
</div>

<style>
  .menu {
    background: var(--surface-2);
    border: 1px solid var(--line);
    border-radius: var(--r-pop);
    box-shadow: var(--shadow-pop);
    padding: 6px;
    display: flex;
    flex-direction: column;
    gap: 1px;
  }
  .rows {
    max-height: calc(12 * 31px);
    overflow-y: auto;
    display: flex;
    flex-direction: column;
    gap: 1px;
  }
  .head {
    padding: 8px 10px 4px;
    font: 600 11px/16px var(--font);
    letter-spacing: 0.06em;
    text-transform: uppercase;
    color: var(--text-3);
  }
  .row {
    display: flex;
    align-items: center;
    gap: 10px;
    height: 30px;
    flex: none;
    padding: 0 10px;
    border-radius: 7px;
    color: var(--text);
    font: 400 13px/1 var(--font);
    cursor: pointer;
  }
  .row > :global(svg) {
    color: var(--text-2);
  }
  .row.on {
    background: var(--selection);
  }
  .row.on > :global(svg) {
    color: var(--cyan);
  }
  .row.off {
    opacity: 0.55;
  }
  .name {
    width: clamp(128px, var(--kdc-name-w, 0px), 50%);
    flex: none;
    font: 600 13px/1 var(--mono);
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  /* a skill's name shows whole ("/skill:create-command"); the description gives way */
  .name.skill {
    width: auto;
    min-width: 128px;
    max-width: 60%;
  }
  .hit {
    color: var(--cyan-text);
  }
  .desc {
    flex: 1;
    min-width: 0;
    color: var(--text-2);
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .tag {
    font: 400 11px/16px var(--font);
    color: var(--text-3);
    white-space: nowrap;
  }
  .tag.box {
    height: 18px;
    padding: 0 6px;
    border-radius: var(--r-chip);
    border: 1px solid var(--line);
  }
  .none {
    padding: 6px 10px;
    color: var(--text-2);
  }
  .choices {
    display: flex;
    flex-wrap: wrap;
    gap: 6px;
    padding: 4px 10px 2px 36px;
  }
  .choice {
    height: 24px;
    padding: 0 8px;
    border-radius: 7px;
    border: 1px solid var(--line-soft);
    color: var(--text-2);
    font: 400 12px/22px var(--mono);
  }
  .sep {
    height: 1px;
    background: var(--line-soft);
    margin: 5px 4px;
  }
  .usage {
    padding: 2px 10px 4px;
    font: 400 12px/18px var(--mono);
    color: var(--text-2);
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
</style>
