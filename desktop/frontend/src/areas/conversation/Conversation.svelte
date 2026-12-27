<script lang="ts">
  // The conversation (design spec 7): turns of blocks in a 760 px column,
  // the newest at the bottom, followed while you are there; "↓ N lines
  // below" when you scrolled up. Only the newest turns are in the page
  // (older ones come back on a click), and each turn off screen skips its
  // layout and paint (content-visibility), so a long session stays light.
  import { Icon, noModelNotice, weekLimited } from "../../lib/ui";
  import type { Session } from "../../lib/session/store.svelte";
  import { getApp } from "../shell/app.svelte";
  import { drawnElsewhere } from "../prompts";
  import { layout } from "./blocks";
  import Line from "./Line.svelte";
  import ReplyBlock from "./ReplyBlock.svelte";
  import UserMessage from "./UserMessage.svelte";
  import type { Item } from "../../lib/contract";

  let { session }: { session: Session } = $props();
  const app = getApp();

  const STEP = 16;
  let limit = $state(STEP);
  // While no model is chosen, or the week's allowance is used up, the row
  // over the message box says it (as the console's page draws its own row):
  // the engine's notice of it would say it a second time.
  const noModel = $derived(session.status?.state === "no_model");
  const limited = $derived(weekLimited(session.status));
  const saidAbove = (id: string) => {
    if (!noModel && !limited) return false;
    const it = session.t.items.find((x) => x.id === id);
    if (it?.kind !== "notice") return false;
    const f = it.fields as { tag?: string; level?: string; code?: string };
    return (noModel && noModelNotice(f)) || (limited && f.tag === "weekly_limit" && f.level === "limit");
  };
  const turns = $derived(layout(session.t.items, (id) => drawnElsewhere(id) || saidAbove(id)));
  const shown = $derived(turns.slice(Math.max(0, turns.length - limit)));
  const hiddenTurns = $derived(Math.max(0, turns.length - limit) + (session.t.omitted ?? 0));
  // the newest thought, the one Ctrl T opens: a reasoning item, or a reply
  // that streams its reasoning as a leading <think> block
  const thought = $derived.by(() => {
    const items = session.t.items;
    for (let i = items.length - 1; i >= 0; i--) {
      const it = items[i];
      if (it.parent) continue;
      if (it.kind === "reasoning") return it.id;
      if (it.kind === "assistant_message" && /^\s*<(think|thinking|thought)>/i.test(String((it.fields as { text?: string }).text ?? ""))) return it.id;
      if (it.kind === "user_message") break;
    }
    return "";
  });

  let scroller = $state<HTMLDivElement>();
  let content = $state<HTMLDivElement>();
  let atBottom = $state(true);
  let below = $state(0);
  // Where the last scroll left the view: only a move up is the user leaving
  // the end. A scroll event can come a frame after the follow put the view
  // at the end, when streamed lines have grown the content since; that is
  // not the user scrolling away.
  let lastTop = 0;

  // A new session on screen starts at its end, with its newest turns.
  let shownId = "";
  $effect(() => {
    if (session.id !== shownId) {
      shownId = session.id;
      limit = STEP;
      atBottom = true;
      queueMicrotask(() => toEnd());
    }
  });

  function toEnd() {
    if (!scroller) return;
    scroller.scrollTop = scroller.scrollHeight;
    lastTop = scroller.scrollTop;
    atBottom = true;
    below = 0;
  }

  function scrolled() {
    if (!scroller) return;
    const top = scroller.scrollTop;
    const rest = scroller.scrollHeight - top - scroller.clientHeight;
    if (rest < 24) atBottom = true;
    else if (top < lastTop - 1) atBottom = false;
    lastTop = top;
    below = atBottom ? 0 : Math.max(1, Math.round(rest / 22));
  }

  // Follow the end while the user is there: the content's size changes as
  // frames arrive (no polling, no timers).
  $effect(() => {
    if (!content || !scroller) return;
    const ro = new ResizeObserver(() => {
      if (atBottom) {
        scroller!.scrollTop = scroller!.scrollHeight;
        lastTop = scroller!.scrollTop;
      } else scrolled();
    });
    ro.observe(content);
    // the viewport shrinks too: a card docked over the composer, a grown message box
    ro.observe(scroller);
    return () => ro.disconnect();
  });

  // Ctrl End follows again; a find result or a link asks to show an item.
  function key(e: KeyboardEvent) {
    if (e.ctrlKey && e.key === "End") {
      e.preventDefault();
      toEnd();
    }
  }

  $effect(() => {
    const reveal = (e: Event) => {
      const id = (e as CustomEvent<{ id: string }>).detail?.id;
      if (!id) return;
      const at = turns.findIndex((t) => t.blocks.some((b) => b.key === id || b.entries.some((x) => (x.type === "item" ? x.item.id : x.id) === id)));
      if (at >= 0 && turns.length - at > limit) limit = turns.length - at + 2;
      requestAnimationFrame(() => {
        const el = scroller?.querySelector(`[data-item="${CSS.escape(id)}"]`) as HTMLElement | null;
        if (!el) return;
        el.scrollIntoView({ block: "center", behavior: app.ui && document.documentElement.dataset.motion === "full" ? "smooth" : "auto" });
        el.classList.remove("flash");
        void el.offsetWidth;
        el.classList.add("flash");
      });
    };
    // The status bar's checks chip shows the last turn's proof.
    const proof = () => {
      const items = session.t.items;
      for (let i = items.length - 1; i >= 0; i--) {
        if (items[i].kind === "turn_end") {
          window.dispatchEvent(new CustomEvent("kd:reveal", { detail: { id: items[i].id } }));
          return;
        }
      }
    };
    window.addEventListener("kd:reveal", reveal);
    window.addEventListener("kd:show-proof", proof);
    return () => {
      window.removeEventListener("kd:reveal", reveal);
      window.removeEventListener("kd:show-proof", proof);
    };
  });

  function itemOf(e: { type: string; item?: Item }): Item {
    return e.item as Item;
  }
</script>

<div class="conv">
<!-- svelte-ignore a11y_no_noninteractive_element_interactions -->
<div class="viewport" bind:this={scroller} onscroll={scrolled} onkeydown={key} tabindex="-1" role="log" aria-label="Conversation" aria-live="off">
  <div class="column" bind:this={content}>
    {#if hiddenTurns > 0}
      <button type="button" class="earlier" onclick={() => (limit += STEP)} disabled={turns.length <= limit}>
        {turns.length > limit ? `Show ${Math.min(STEP, turns.length - limit)} earlier turns` : `${session.t.omitted} earlier items are not shown`}
      </button>
    {/if}
    {#each shown as t, ti (t.key)}
      <section class={["turn", { live: ti === shown.length - 1 }]}>
        {#each t.blocks as b (b.key)}
          {#if b.type === "user"}
            <div data-item={b.key}><UserMessage item={itemOf(b.entries[0]) as Item<"user_message">} session={session.id} /></div>
          {:else if b.type === "reply"}
            <ReplyBlock entries={b.entries} {session} last={ti === shown.length - 1} cont={b.cont} newest={thought} />
          {:else}
            <div data-item={b.key}><Line item={itemOf(b.entries[0])} {session} /></div>
          {/if}
        {/each}
      </section>
    {/each}
  </div>
</div>
{#if below > 0}
  <button type="button" class="below kd-pop" onclick={toEnd}>
    <Icon name="arrow-down" size={14} /><span class="tnum">{below} line{below === 1 ? "" : "s"} below</span><span class="dim">Ctrl End follows</span>
  </button>
{/if}
</div>

<style>
  .conv {
    flex: 1 1 0;
    min-height: 0;
    position: relative;
    display: flex;
    flex-direction: column;
  }
  .viewport {
    flex: 1 1 0;
    min-height: 0;
    overflow-y: auto;
    overflow-x: hidden;
    outline: none;
    overflow-anchor: none;
    /* the scrollbar's room is kept on both sides: the column stays centred
       on the composer's line and never shifts when the bar comes */
    scrollbar-gutter: stable both-edges;
    /* the welcome of an empty session fits the height left to it (a tall
       card docked over the composer): Line.svelte asks this container */
    container: conv / size;
    /* opaque (the window's own colour): the browser then scrolls it as a
       layer of its own, keeping LCD text, instead of painting the whole
       view again each time a streamed line moves it */
    background: var(--bg);
  }
  /* the newest content always sits at the bottom (design spec 5a) */
  .column {
    width: 100%;
    max-width: calc(760px + 56px);
    margin: 0 auto;
    padding: 20px 28px 24px;
    display: flex;
    flex-direction: column;
    justify-content: flex-end;
    gap: var(--turn-gap, 24px);
    min-height: 100%;
  }
  .turn {
    display: flex;
    flex-direction: column;
    gap: var(--conv-gap, 16px);
    content-visibility: auto;
    contain-intrinsic-size: auto 480px;
  }
  .turn.live {
    content-visibility: visible;
  }
  /* an empty session: the welcome stands in the middle */
  .turn:first-child:last-child:has(> div > :global([data-kind="welcome"])) {
    flex: 1;
    justify-content: center;
  }
  .earlier {
    align-self: center;
    height: 28px;
    padding: 0 12px;
    border-radius: 14px;
    border: 1px solid var(--line);
    background: var(--surface-1);
    color: var(--text-2);
    font: 500 12.5px var(--font);
  }
  .earlier:hover:not(:disabled) {
    color: var(--text);
    background: var(--surface-2);
  }
  .earlier:disabled {
    cursor: default;
    opacity: 0.7;
  }
  :global([data-item].flash) {
    position: relative;
  }
  :global([data-item].flash)::after {
    content: "";
    position: absolute;
    inset: -4px -8px;
    border-radius: 8px;
    background: var(--info-bg);
    opacity: 0;
    pointer-events: none;
    z-index: -1;
    animation: kd-flash-band 1000ms ease-out both;
  }
  .below {
    position: absolute;
    left: 50%;
    translate: -50% 0;
    bottom: 12px;
    height: 28px;
    padding: 0 12px;
    border-radius: 14px;
    background: var(--surface-2);
    border: 1px solid var(--line);
    box-shadow: var(--shadow-composer);
    font: 500 12.5px var(--font);
    color: var(--text);
    display: inline-flex;
    align-items: center;
    gap: 6px;
    z-index: 3;
    white-space: nowrap;
  }
  .dim {
    color: var(--text-3);
  }
</style>
