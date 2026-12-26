<script lang="ts">
  // Pictures (design spec 8c, MainLight board): the proof gallery of the
  // pictures this session's tools took, with how the model reviewed each
  // (Seen, Wrong: no proof until fixed, Not reviewed), the "screenshot due"
  // chip and a filter; a click opens the viewer.
  import "../panel.css";
  import Icon from "../Icon.svelte";
  import { ago } from "../lib/format";
  import { caption, review } from "../lib/pictures";
  import type { TurnEndFields } from "../../../lib/contract";
  import type { Session } from "../../../lib/session/store.svelte";

  let { session, embedded = false }: { session: Session; embedded?: boolean } = $props();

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

  const shown = $derived(
    filter === "missing" ? [] : pictures.map((p, i) => ({ p, i })).filter(({ p }) => filter === "all" || review(p) === filter),
  );
  const anyWrong = $derived(pictures.some((p) => !!p.no_proof));
  const failed = $state<Record<string, boolean>>({});
</script>

<div class={["pics", !embedded && "kdp standalone"]}>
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

  {#if filter === "missing"}
    <div class="grid">
      {#each missing as place (place)}
        <article class="card">
          <div class="thumb missing"><Icon name="image" size={18} /><span class="kdp-mono">{place}</span></div>
          <div class="cap"><span class="kdp-mono">{place} · not pictured</span><span class="kdp-chip warn">Missing</span></div>
          <p class="said"><strong>Missing:</strong> {place} not pictured yet</p>
        </article>
      {:else}
        {#if due}
          <article class="card">
            <div class="thumb missing"><Icon name="image" size={18} /><span>not pictured yet</span></div>
            <div class="cap"><span>A changed screen</span><span class="kdp-chip warn">Missing</span></div>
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
        {const r = $derived(review(p))}
        <article class="card">
          <button type="button" class="thumb" aria-label={`Open picture ${caption(p)} in the viewer`} onclick={() => (open = i)}>
            {#if failed[p.sha]}
              <span class="ph" aria-hidden="true"><Icon name="image" size={18} /></span>
            {:else}
              <img src={"/kd/blob/" + p.sha} alt="" loading="lazy" decoding="async" onerror={() => (failed[p.sha] = true)} />
            {/if}
          </button>
          <div class="cap">
            <span class="kdp-mono" title={p.path}>{caption(p)}</span>
            {#if r === "seen"}<span class="kdp-chip ok">Seen</span>{:else if r === "wrong"}<span class="kdp-chip bad">Wrong</span>{:else if p.number}<span class="kdp-chip">Not reviewed</span>{/if}
          </div>
          {#if r === "wrong"}
            <p class="said"><strong class="bad">Wrong:</strong> {p.no_proof}</p>
          {:else if r === "seen"}
            <p class="said"><strong class="ok">Seen:</strong> {p.note || "the model wrote what it saw in it"}</p>
          {:else if p.note}
            <p class="said">{p.note}</p>
          {/if}
          <p class="when">{ago(p.at)} · turn {p.turn}</p>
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
    <m.default {pictures} bind:index={open} onclose={() => (open = undefined)} root={session.info?.folder} />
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
    padding: 16px 24px;
    overflow: auto;
    background: var(--p-bg);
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
    background: var(--p-bg);
    display: flex;
    align-items: center;
    justify-content: center;
  }
  .thumb img {
    width: 100%;
    height: 100%;
    object-fit: cover;
    object-position: top;
    display: block;
  }
  .ph {
    color: var(--p-text-3);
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
