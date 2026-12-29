<script lang="ts">
  // Pictures (design spec 8c, MainLight board): the proof gallery of the
  // pictures this session's tools took, with how the model reviewed each
  // (Seen, Wrong: no proof until fixed, Not reviewed), the "screenshot due"
  // chip and a filter; a click opens the viewer.
  import "../panel.css";
  import Icon from "../Icon.svelte";
  import { ago } from "../lib/format";
  import { navigate } from "../lib/host.svelte";
  import { caption, review, reviewLines } from "../lib/pictures";
  import type { TurnEndFields } from "../../../lib/contract";
  import type { Session } from "../../../lib/session/store.svelte";

  let { session, embedded = false, item }: { session: Session; embedded?: boolean; /** A picture to open in the viewer at once (its sha, or an animation's GIF): a click on a picture in the conversation. */ item?: string } = $props();

  type Filter = "all" | "seen" | "wrong" | "missing";
  let filter = $state<Filter>("all");
  let open = $state<number | undefined>();

  const pictures = $derived(session.t.state.desktop?.pictures ?? []);
  const due = $derived(!!session.t.state.status?.chips?.some((c) => /screenshot due/i.test(c.text)));
  // Places the last turn says are not pictured yet ("not pictured yet: /login and /admin").
  const missing = $derived.by(() => {
    for (let i = session.t.items.length - 1; i >= 0; i--) {
      const it = session.t.items[i];
      if (it.kind !== "turn_end") continue;
      const ev = ((it.fields as TurnEndFields).evidence ?? []).join(" · ");
      const m = /not pictured yet: (.+)$/.exec(ev);
      return m ? m[1].split(/ and |, /).map((s) => s.trim()).filter(Boolean) : [];
    }
    return [];
  });

  const shown = $derived(pictures.map((p, i) => ({ p, i })).filter(({ p }) => filter === "all" || review(p) === filter || (filter !== "seen" && reviewLines(p).some((l) => l.kind === filter))));
  const anyWrong = $derived(pictures.some((p) => review(p) === "wrong"));
  // A thumbnail's width: the view it was taken in against a desktop's 1280.
  function scaled(p: { size?: string }): string {
    const w = Number(/^(\d+)×/.exec(p.size ?? "")?.[1]);
    return w > 0 ? `${Math.min(100, (w / 1280) * 100).toFixed(2)}%` : "100%";
  }
  const failed = $state<Record<string, boolean>>({});
  // A picture asked for (a click in the conversation) opens in the viewer
  // once it is listed; closing the viewer goes back to the conversation.
  let opened = "";
  let back = false;
  $effect(() => {
    if (!item || opened === item) return;
    const i = pictures.findIndex((p) => p.sha === item || p.moving === item);
    if (i >= 0) {
      opened = item;
      open = i;
      back = !embedded;
    }
  });
  function closed() {
    open = undefined;
    if (back) {
      back = false;
      navigate("conversation");
    }
  }
</script>

<!-- svelte-ignore a11y_no_noninteractive_element_interactions -->
<div
  class={["pics", !embedded && "kdp standalone"]}
  role={embedded ? undefined : "region"}
  aria-label={embedded ? undefined : "Pictures"}
  onkeydown={(e) => {
    if (!embedded && e.key === "Escape" && !(e.target as HTMLElement).closest("input")) {
      e.preventDefault();
      navigate("conversation");
    }
  }}
>
  {#if !embedded}
    <div class="vhead">
      <button type="button" class="back" onclick={() => navigate("conversation")}><Icon name="chevron-left" size={16} />Conversation<kbd>Esc</kbd></button>
      <span class="sep" aria-hidden="true"></span>
      <h1 class="vtitle">Pictures</h1>
    </div>
  {/if}
  <div class="head">
    <h2 class="title kdp-num">
      {pictures.length}
      {pictures.length === 1 ? "picture" : "pictures"} <span class="dim">· this session</span>
    </h2>
    {#if due}<span class="kdp-chip"><Icon name="capture" size={12} />screenshot due</span>{/if}
    <div class="kdp-seg" role="radiogroup" aria-label="Show pictures">
      {#each [["all", "All"], ["seen", "Seen"], ["wrong", "Wrong"], ["missing", "Missing"]] as [id, label] (id)}
        <button type="button" role="radio" aria-checked={filter === id} onclick={() => (filter = id as Filter)}>{label}</button>
      {/each}
    </div>
  </div>

  {#if anyWrong && filter !== "seen"}
    <div class="kdp-note warn" role="note">
      <Icon name="warn" />
      <span>A picture with something wrong is no proof until it is fixed and pictured again.</span>
    </div>
  {/if}

  {#if filter === "missing" && !shown.length}
    <div class="grid">
      {#each missing as place (place)}
        <article class="card">
          <div class="thumb missing"><Icon name="image" size={18} /><span class="kdp-mono">{place}</span><span class="kdp-chip warn badge">Missing</span></div>
          <div class="cap"><span class="kdp-mono">{place} · not pictured</span></div>
          <p class="said"><strong>Missing:</strong> {place} not pictured yet</p>
        </article>
      {:else}
        {#if due}
          <article class="card">
            <div class="thumb missing"><Icon name="image" size={18} /><span>not pictured yet</span><span class="kdp-chip warn badge">Missing</span></div>
            <div class="cap"><span>A changed screen</span></div>
            <p class="said"><strong>Missing:</strong> a screen that changed since its last picture</p>
          </article>
        {:else}
          <p class="empty">Nothing is missing: every changed screen is pictured.</p>
        {/if}
      {/each}
    </div>
  {:else if shown.length}
    <div class="grid">
      {#each shown as { p, i } (p.sha + i)}
        <!-- the badge says what the filter chose it for (Missing under Missing) -->
        {const r = $derived(filter === "wrong" || filter === "missing" ? (reviewLines(p).some((l) => l.kind === filter) ? filter : review(p)) : review(p))}
        <article class="card">
          <button type="button" class="thumb" aria-label={`Open picture ${caption(p)} in the viewer`} onclick={() => (open = i)}>
            {#if failed[p.sha]}
              <span class="ph" aria-hidden="true"><Icon name="image" size={18} /></span>
            {:else}
              <img src={"/kd/blob/" + p.sha} alt="" loading="lazy" decoding="async" style:width={scaled(p)} onerror={() => (failed[p.sha] = true)} />
            {/if}
            {#if r === "seen"}<span class="kdp-chip ok badge">Seen</span>{:else if r === "wrong"}<span class="kdp-chip bad badge">Wrong</span>{:else if r === "missing"}<span class="kdp-chip warn badge">Missing</span>{:else if p.number}<span class="kdp-chip badge">Not reviewed</span>{/if}
          </button>
          <div class="cap">
            <span class="kdp-mono" title={p.path}>{caption(p)}</span>
          </div>
          {#each reviewLines(p) as l (l.kind)}
            <p class="said"><strong class={l.kind === "wrong" ? "bad" : l.kind === "seen" ? "ok" : "warnt"}>{l.kind === "wrong" ? "Wrong" : l.kind === "seen" ? "Seen" : "Missing"}:</strong> {l.text}</p>
          {:else}
            {#if p.note}<p class="said">{p.note}</p>{/if}
          {/each}
          <p class="when">{ago(p.at)} · {p.turn ? "turn " + p.turn : "earlier"}{p.kind === "made" ? " · Kyro Cloud" : ""}{p.moving ? " · moving" : ""}</p>
        </article>
      {/each}
    </div>
  {:else}
    <p class="empty">
      {pictures.length ? "No picture is " + (filter === "seen" ? "reviewed as seen." : "marked wrong.") : "No pictures yet. The screenshots Kyro takes of its work show here, with what it saw in them."}
    </p>
  {/if}
</div>

{#if open !== undefined}
  {#await import("./Lightbox.svelte") then m}
    <m.default {pictures} bind:index={open} onclose={closed} root={session.info?.folder} />
  {/await}
{/if}

<style>
  .pics {
    display: flex;
    flex-direction: column;
    gap: 12px;
    container: pics / inline-size;
  }
  .standalone {
    height: 100%;
    padding: 0 24px 24px;
    overflow: auto;
    background: var(--p-bg);
  }
  .vhead {
    height: 56px;
    flex: none;
    display: flex;
    align-items: center;
    gap: 12px;
    margin: 0 -24px 4px -12px;
    padding: 0 16px 0 12px;
    border-bottom: 1px solid var(--p-line-soft);
  }
  .back {
    height: 32px;
    padding: 0 8px;
    border: 0;
    border-radius: 8px;
    background: transparent;
    color: var(--p-text);
    font: 500 13px/1 var(--p-ui);
    display: inline-flex;
    align-items: center;
    gap: 6px;
    white-space: nowrap;
  }
  .back:hover {
    background: var(--p-s3);
  }
  .sep {
    width: 1px;
    height: 20px;
    background: var(--p-line-soft);
  }
  .vtitle {
    margin: 0;
    font: 600 20px/26px var(--p-display);
  }
  .head {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 8px;
  }
  .title {
    margin: 0;
    font: 600 13px/18px var(--p-ui);
    color: var(--p-text);
  }
  .dim {
    font-weight: 400;
    color: var(--p-text-3);
  }
  .head .kdp-seg {
    margin-left: auto;
  }
  .grid {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(min(180px, 100%), 1fr));
    gap: 12px;
  }
  .card {
    background: var(--p-s2);
    border: 1px solid var(--p-line-soft);
    border-radius: 10px;
    padding: 10px;
    display: flex;
    flex-direction: column;
    gap: 8px;
    min-width: 0;
    content-visibility: auto;
    contain-intrinsic-size: auto 220px;
  }
  .thumb {
    position: relative;
    width: 100%;
    aspect-ratio: 16 / 10;
    padding: 0;
    border: 1px solid var(--p-line);
    border-radius: 8px;
    overflow: hidden;
    background: var(--p-s1);
    display: flex;
    align-items: center;
    justify-content: center;
  }
  /* every picture at one scale, its top first (its width set from the view
     it was taken in, a desktop's 1280 filling the card): a phone's tall shot
     is not cropped and blown up beside tiny desktop ones */
  .thumb img {
    width: 100%;
    height: auto;
    align-self: flex-start;
    display: block;
  }
  .ph {
    color: var(--p-text-3);
  }
  .badge {
    position: absolute;
    top: 6px;
    right: 6px;
    box-shadow: 0 1px 3px rgba(2, 6, 16, 0.35);
  }
  .thumb.missing {
    flex-direction: column;
    gap: 6px;
    border-style: dashed;
    border-color: var(--p-warn);
    color: var(--p-text-2);
    font: 400 12px/16px var(--p-ui);
  }
  .cap {
    display: flex;
    align-items: center;
    gap: 8px;
    min-width: 0;
  }
  .cap > span:first-child {
    flex: 1;
    min-width: 0;
    font: 400 12px/16px var(--p-mono);
    color: var(--p-text-2);
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .said {
    margin: 0;
    font: 400 12.5px/18px var(--p-ui);
    color: var(--p-text-2);
    display: -webkit-box;
    -webkit-line-clamp: 3;
    line-clamp: 3;
    -webkit-box-orient: vertical;
    overflow: hidden;
  }
  .said strong {
    font-weight: 600;
    color: var(--p-text);
  }
  .said strong.bad {
    color: var(--p-bad);
  }
  .said strong.ok {
    color: var(--p-ok);
  }
  .said strong.warnt {
    color: var(--p-warn);
  }
  .when {
    margin: 0;
    font: 400 12px/16px var(--p-ui);
    color: var(--p-text-3);
  }
  .empty {
    margin: 0;
    font: 400 13px/20px var(--p-ui);
    color: var(--p-text-3);
  }
</style>
