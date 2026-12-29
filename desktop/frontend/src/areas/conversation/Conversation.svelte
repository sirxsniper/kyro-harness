<script lang="ts">
  // The conversation (design spec 7): turns of blocks in a 760 px column,
  // the newest at the bottom, followed while you are there; "↓ N lines
  // below" when you scrolled up. Only the newest turns are in the page
  // (older ones come as the view nears the top, or all at once for the
  // top), and each turn off screen skips its layout and paint
  // (content-visibility, at about its own height), so a long session stays
  // light. A long chat has its ways through: the jump buttons (top, your
  // previous and next message, the latest), and the keys from the chat or
  // the message box (Page Up and Down, Ctrl Home and End, Ctrl ↑ and ↓).
  import { tick } from "svelte";
  import { Icon, noModelNotice, tooltip, weekLimited } from "../../lib/ui";
  import { keycap, keyName } from "../composer/keys";
  import type { Session } from "../../lib/session/store.svelte";
  import { getApp } from "../shell/app.svelte";
  import { drawnElsewhere } from "../prompts";
  import { layout, turnLines } from "./blocks";
  import { chatMove, pickMessage } from "./nav";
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
  // a chat of more than 3 screens (or with turns not in the page yet) has
  // the jump buttons; they show while the pointer is over it or the view
  // is not at its end
  let tall = $state(false);
  // turns being added above the view: one load at a time
  let loading = false;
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

  function measure() {
    if (!scroller) return;
    const t = scroller.scrollHeight > 3 * scroller.clientHeight || turns.length > limit;
    if (t !== tall) tall = t;
  }

  function scrolled() {
    if (!scroller) return;
    const top = scroller.scrollTop;
    const h = scroller.clientHeight;
    const rest = scroller.scrollHeight - top - h;
    if (rest < 24) atBottom = true;
    else if (top < lastTop - 1) atBottom = false;
    lastTop = top;
    below = atBottom ? 0 : Math.max(1, Math.round(rest / 22));
    measure();
    // within a screen of the top with turns not in the page: the next ones
    // come, and what is in view stays where it is (dragging the thumb to
    // the top goes on to the real top)
    if (top < h && !atBottom && turns.length > limit) void earlier();
  }

  /** More of the older turns into the page, above the view: the view keeps
   * what it showed. The first block in view is held where it was, now and
   * on the next frames, while the new turns just above it are drawn at
   * their real height (until the user scrolls on). */
  async function earlier(n = STEP) {
    if (!scroller || loading || turns.length <= limit) return;
    loading = true;
    const a = inView();
    limit = Math.min(turns.length, limit + n);
    await tick();
    if (a) hold(a.el, a.at);
    loading = false;
  }

  /** The first block of a turn in view, and its place under the view's top. */
  function inView(): { el: HTMLElement; at: number } | undefined {
    if (!scroller) return;
    const top = scroller.getBoundingClientRect().top;
    for (const el of scroller.querySelectorAll<HTMLElement>(".turn > *")) {
      const r = el.getBoundingClientRect();
      if (r.bottom > top) return { el, at: r.top - top };
    }
  }

  function hold(el: HTMLElement, at: number, frames = 4, want?: number) {
    if (!scroller || !el.isConnected) return;
    // the user scrolled since: theirs
    if (want !== undefined && Math.abs(scroller.scrollTop - want) > 1) return;
    const off = el.getBoundingClientRect().top - scroller.getBoundingClientRect().top - at;
    if (Math.abs(off) > 0.5) {
      scroller.scrollTop += off;
      lastTop = scroller.scrollTop;
    }
    const now = scroller.scrollTop;
    if (frames > 0) requestAnimationFrame(() => hold(el, at, frames - 1, now));
  }

  /** The conversation's start: every turn into the page, the view at the top. */
  async function toTop() {
    if (!scroller) return;
    if (turns.length > limit) {
      loading = true;
      limit = turns.length;
      await tick();
      loading = false;
    }
    if (!scroller) return;
    scroller.scrollTop = 0;
    lastTop = 0;
    atBottom = scroller.scrollHeight <= scroller.clientHeight + 24;
    scrolled();
  }

  /** Your previous (-1) or next (1) message brought to the top of the view.
   * Past the last one, the latest; before the first in the page, older turns come. */
  async function toMessage(dir: -1 | 1) {
    if (!scroller) return;
    const find = () => {
      const view = scroller!.getBoundingClientRect().top;
      const all = [...scroller!.querySelectorAll<HTMLElement>('.turn > [data-item] > [data-kind="user_message"]')];
      return all[pickMessage(all.map((el) => el.getBoundingClientRect().top - view), dir)];
    };
    let el = find();
    while (!el && dir < 0 && turns.length > limit) {
      await earlier();
      el = find();
    }
    if (!el) {
      if (dir > 0) toEnd();
      else void toTop();
      return;
    }
    bringToTop(el);
  }

  /** An element 12 px under the view's top; again on the next frames while
   * the turns it passes are drawn at their real height. */
  function bringToTop(el: HTMLElement, tries = 4) {
    if (!scroller || !el.isConnected) return;
    const off = el.getBoundingClientRect().top - scroller.getBoundingClientRect().top - 12;
    if (Math.abs(off) > 2) {
      const before = scroller.scrollTop;
      scroller.scrollTop += off;
      // a move up leaves the end; one that reaches it follows again
      if (scroller.scrollTop < before) atBottom = false;
      scrolled();
    }
    if (tries > 0) requestAnimationFrame(() => bringToTop(el, tries - 1));
    else flash(el.parentElement ?? el);
  }

  function flash(el: HTMLElement) {
    el.classList.remove("flash");
    void el.offsetWidth;
    el.classList.add("flash");
  }

  function page(dir: -1 | 1) {
    scroller?.scrollBy({ top: dir * 0.85 * scroller.clientHeight });
  }

  // Follow the end while the user is there: the content's size changes as
  // frames arrive (no polling, no timers).
  $effect(() => {
    if (!content || !scroller) return;
    const ro = new ResizeObserver(() => {
      if (atBottom) {
        scroller!.scrollTop = scroller!.scrollHeight;
        lastTop = scroller!.scrollTop;
        measure();
      } else scrolled();
    });
    ro.observe(content);
    // the viewport shrinks too: a card docked over the composer, a grown message box
    ro.observe(scroller);
    return () => ro.disconnect();
  });

  // The chat's keys, with the keys in the chat or in the message box (or
  // nowhere), and nothing over it (a dialog, a popover, a card's own keys
  // took theirs first): Home or Ctrl Home the top, End or Ctrl End the
  // latest (it follows again), Page Up and Down a screen, Ctrl ↑ and ↓
  // (prefs.keys) your previous and next message. From the message box,
  // Page Up and Down only from its first and last line, and Ctrl Home and
  // End only with the caret already at the draft's start or end, so a
  // draft keeps its own keys.
  function onkey(e: KeyboardEvent) {
    if (e.defaultPrevented || e.isComposing || !scroller) return;
    const t = e.target as HTMLElement | null;
    const inChat = !!t && scroller.contains(t);
    const box = t instanceof HTMLTextAreaElement && t.dataset.messageBox !== undefined ? t : undefined;
    const nowhere = !t || t === document.body || t === document.documentElement;
    if (!inChat && !box && !nowhere) return;
    if (inChat && t !== scroller && (t!.isContentEditable || /^(INPUT|TEXTAREA|SELECT)$/.test(t!.tagName))) return;
    // a card docked over the composer has its own keys (Page Up and Down scroll behind it)
    if (session.prompt || app.dialogs.length || app.ui.palette || app.ui.output || app.ui.picture || app.ui.help) return;
    if (document.querySelector("dialog[open], :popover-open")) return;
    const move = chatMove(keyName(e), box && { value: box.value, start: box.selectionStart, end: box.selectionEnd }, {
      prev: app.keys("prevMessage"),
      next: app.keys("nextMessage"),
    });
    if (!move) return;
    e.preventDefault();
    go(move);
  }

  function go(move: string) {
    if (move === "top") void toTop();
    else if (move === "end") toEnd();
    else if (move === "prev") void toMessage(-1);
    else if (move === "next") void toMessage(1);
    else if (move === "pageUp") page(-1);
    else if (move === "pageDown") page(1);
  }

  // Asked from elsewhere: sending brings the view to the end (your message,
  // and the reply as it comes); any of top, end, prev, next, pageUp and
  // pageDown may be asked for.
  $effect(() => {
    const nav = (e: Event) => go((e as CustomEvent<{ to: string }>).detail?.to ?? "");
    window.addEventListener("kd:conversation", nav);
    return () => window.removeEventListener("kd:conversation", nav);
  });

  $effect(() => {
    const reveal = (e: Event) => {
      const id = (e as CustomEvent<{ id: string }>).detail?.id;
      if (!id) return;
      const at = turns.findIndex((t) => t.blocks.some((b) => b.key === id || b.entries.some((x) => (x.type === "item" ? x.item.id : x.id) === id)));
      if (at >= 0 && turns.length - at > limit) limit = Math.min(turns.length, turns.length - at + 2);
      requestAnimationFrame(() => {
        const el = scroller?.querySelector(`[data-item="${CSS.escape(id)}"]`) as HTMLElement | null;
        if (!el) return;
        el.scrollIntoView({ block: "center", behavior: app.ui && document.documentElement.dataset.motion === "full" ? "smooth" : "auto" });
        flash(el);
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

<svelte:window onkeydown={onkey} />

<div class="conv">
<div class={["viewport", { away: !atBottom }]} bind:this={scroller} onscroll={scrolled} tabindex="-1" role="log" aria-label="Conversation" aria-live="off">
  <div class="column" bind:this={content}>
    {#if hiddenTurns > 0}
      <button type="button" class="earlier" onclick={() => void earlier()} disabled={turns.length <= limit}>
        {turns.length > limit ? `Show ${Math.min(STEP, turns.length - limit)} earlier turn${Math.min(STEP, turns.length - limit) === 1 ? "" : "s"}` : `${session.t.omitted} earlier item${session.t.omitted === 1 ? " is" : "s are"} not shown`}
      </button>
    {/if}
    {#each shown as t, ti (t.key)}
      {const live = $derived(ti === shown.length - 1)}
      <section class={["turn", { live }]} style:contain-intrinsic-size={live ? undefined : `auto calc(var(--conv-line, 22px) * ${turnLines(t)})`}>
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
{#if tall}
  <div class={["jumps", { away: !atBottom }]} role="toolbar" aria-label="Move through the conversation" aria-orientation="vertical">
    <button type="button" aria-label="The conversation's start" {@attach tooltip("The conversation's start · Ctrl Home")} onclick={() => void toTop()}><Icon name="to-top" size={14} /></button>
    <button type="button" aria-label="Your previous message" {@attach tooltip(`Your previous message · ${keycap(app.keys("prevMessage") || "Ctrl+ArrowUp")}`)} onclick={() => void toMessage(-1)}><Icon name="chevron-up" size={14} /></button>
    <button type="button" aria-label="Your next message" {@attach tooltip(`Your next message · ${keycap(app.keys("nextMessage") || "Ctrl+ArrowDown")}`)} onclick={() => void toMessage(1)}><Icon name="chevron-down" size={14} /></button>
    <button type="button" aria-label="The latest" {@attach tooltip("The latest · Ctrl End follows")} onclick={toEnd}><Icon name="to-end" size={14} /></button>
  </div>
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
    /* at the end the follow keeps the view (ResizeObserver); away from it,
       the browser's anchoring does: turns drawn at their real height as
       they come into view, or older ones put in the page above, leave what
       is read where it is */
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
  .viewport.away {
    overflow-anchor: auto;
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
  /* the jump buttons: at the chat's bottom right, beside the scrollbar;
     shown with the pointer over the chat, or the view away from the end
     (never changing while it follows a reply) */
  .jumps {
    position: absolute;
    right: 18px;
    bottom: 12px;
    display: flex;
    flex-direction: column;
    gap: 2px;
    padding: 3px;
    border-radius: 10px;
    background: var(--surface-2);
    border: 1px solid var(--line);
    /* a small shadow: none of it over the scrollbar beside */
    box-shadow: var(--shadow-seg);
    z-index: 3;
    opacity: 0;
    pointer-events: none;
    transition: opacity 120ms ease-out;
  }
  .conv:hover .jumps,
  .jumps.away,
  .jumps:focus-within {
    opacity: 1;
    pointer-events: auto;
  }
  .jumps button {
    width: 26px;
    height: 26px;
    padding: 0;
    border: 0;
    display: grid;
    place-items: center;
    border-radius: 7px;
    background: transparent;
    color: var(--text-2);
  }
  .jumps button:hover {
    color: var(--text);
    background: var(--surface-3);
  }
</style>
