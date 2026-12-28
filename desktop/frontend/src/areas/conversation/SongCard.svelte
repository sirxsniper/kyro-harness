<script lang="ts">
  // A song Kyro Cloud made (a make_song row, a reopened conversation's
  // history): its title and style tags, the system's own player (play,
  // progress and seek, time, volume; themed by the page's colour scheme),
  // Save a copy…, Show in folder and its Lyrics folded. The file comes from
  // the window's cache (/kd/blob/<sha>, same origin: the page's rules allow
  // no data: or blob: sound). A file gone or changed since says so; an old
  // one past the history's newest is only named.
  import { Button, Chip, Icon } from "../../lib/ui";
  import type { BlobRef, TextOrBlob } from "../../lib/contract";
  import { getApp } from "../shell/app.svelte";
  import { baseName, songLength, styleTags } from "./media";
  import { blobUrl, whole } from "./text";

  let {
    clip,
    mime = "audio/mpeg",
    title,
    style,
    lyrics,
    path,
    name,
    durationMs,
    missing = false,
    notLoaded = false,
    compact = false,
  }: {
    clip?: BlobRef;
    mime?: string;
    title?: string;
    style?: string;
    lyrics?: TextOrBlob;
    path?: string;
    name?: string;
    durationMs?: number;
    missing?: boolean;
    notLoaded?: boolean;
    /** A history's: smaller, and its player reads the file's head only once the card comes into view (a reopened
     * conversation with many songs starts no media pipeline for each one far off; one in view shows its length and
     * says when its file is gone, unplayed). */
    compact?: boolean;
  } = $props();
  const app = getApp();

  let card = $state<HTMLElement>();
  let player = $state<HTMLAudioElement>();
  // In view (or near it): its player reads the file's head (preload metadata, as SPEC 4.5 says). A row's card
  // (not compact) always does.
  let seen = $state(false);
  const near = $derived(!compact || seen);
  $effect(() => {
    const el = card;
    if (near || !el) return;
    if (typeof IntersectionObserver === "undefined") {
      seen = true;
      return;
    }
    const io = new IntersectionObserver((es) => es.some((e) => e.isIntersecting) && ((seen = true), io.disconnect()), {
      root: el.closest("[role=log]"),
      rootMargin: "300px 0px",
    });
    io.observe(el);
    return () => io.disconnect();
  });
  // A player that waited (preload none) reads its head once near; one played already has.
  $effect(() => {
    const a = player;
    if (compact && near && a && a.readyState === 0 && a.paused && a.networkState !== HTMLMediaElement.NETWORK_LOADING) a.load();
  });

  const heading = $derived(title?.trim() || "Song");
  const tags = $derived(styleTags(style));
  // The player failed: the file is not in the cache (gone, or changed since
  // it was made), or the window cannot play it.
  let failed = $state<"" | "gone" | "unplayable">("");
  let showLyrics = $state(false);
  let lyricsText = $state<string | undefined>();
  const fileName = $derived(name || baseName(path) || clip?.name || "song");

  async function onError() {
    if (!clip) return;
    try {
      const r = await fetch(blobUrl(clip.blob), { method: "HEAD" });
      failed = r.status === 404 ? "gone" : "unplayable";
    } catch {
      failed = "unplayable";
    }
  }

  async function toggleLyrics() {
    showLyrics = !showLyrics;
    if (showLyrics && lyricsText === undefined) lyricsText = await whole(lyrics);
  }

  async function saveCopy() {
    if (!clip) return;
    try {
      const to = await app.backend.saveBlob({ blob: clip.blob, name: fileName });
      if (to) app.toast({ level: "ok", title: "Saved to " + to });
    } catch (e) {
      app.toast({ level: "error", title: "The copy was not saved", body: e instanceof Error ? e.message : String(e) });
    }
  }
</script>

<div class={["song", { compact }]} data-kind="song" aria-label="Song {heading}" role="group" bind:this={card}>
  <div class="head">
    <Icon name="music" size={compact ? 14 : 16} style="color: var(--purple); flex: none" />
    <span class="title">{heading}</span>
    {#if songLength(durationMs)}<span class="len tnum">{songLength(durationMs)}</span>{/if}
    {#each tags as t, i (i)}<Chip kind="muted" class="tag" title={t}><span class="tagtext">{t}</span></Chip>{/each}
  </div>
  {#if missing || failed === "gone"}
    <p class="line">The song file is no longer at {path || fileName}.</p>
  {:else if notLoaded}
    <p class="line">Older song: {#if path}<button type="button" class="link" onclick={() => app.openPath(path!, "default")}>Open file</button>{:else}{fileName}{/if}</p>
  {:else if clip}
    {#if failed === "unplayable"}
      <p class="line">Kyro Desktop cannot play this file. {#if path}<button type="button" class="link" onclick={() => app.openPath(path!, "default")}>Open file</button>{/if}</p>
    {:else}
      <audio controls preload={near ? "metadata" : "none"} src={blobUrl(clip.blob, mime)} data-kind="song-audio" aria-label="Play {heading}" onerror={onError} bind:this={player}></audio>
    {/if}
    <div class="acts">
      <Button variant="ghost" size="sm" icon="export" onclick={saveCopy} aria-label="Save a copy of {heading}">Save a copy…</Button>
      {#if path}<Button variant="ghost" size="sm" icon="folder" onclick={() => app.openPath(path!, "reveal")} aria-label="Show {heading} in its folder">Show in folder</Button>{/if}
      {#if lyrics}
        <Button variant="ghost" size="sm" icon="text" aria-expanded={showLyrics} onclick={toggleLyrics} aria-label="Lyrics of {heading}">Lyrics</Button>
      {/if}
    </div>
    {#if showLyrics}
      <pre class="lyrics kd-unfold" aria-label="Lyrics of {heading}">{lyricsText ?? "…"}</pre>
    {/if}
    <p class="foot">Personal use only · made with Kyro Cloud</p>
  {/if}
</div>

<style>
  .song {
    display: flex;
    flex-direction: column;
    gap: 6px;
    padding: 10px 12px;
    max-width: 560px;
    border: 1px solid var(--line);
    border-radius: var(--r-card);
    background: var(--surface-1);
    min-width: 0;
  }
  .song.compact {
    padding: 8px 10px;
    gap: 4px;
  }
  .head {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 6px 8px;
    min-width: 0;
  }
  .title {
    font: 600 13px/18px var(--font);
    color: var(--text);
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .len {
    font-size: 12px;
    color: var(--text-3);
  }
  /* a long tag (a style with no comma) shortens with … in the card, never past its edge */
  .head :global(.kd-chip.tag) {
    flex: 0 1 auto;
    min-width: 0;
    max-width: 100%;
  }
  .tagtext {
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  audio {
    width: 100%;
    height: 36px;
    color-scheme: inherit;
  }
  .acts {
    display: flex;
    flex-wrap: wrap;
    gap: 4px;
    margin-left: -8px;
  }
  .lyrics {
    margin: 0;
    padding: 8px 12px;
    max-height: 260px;
    overflow: auto;
    white-space: pre-wrap;
    overflow-wrap: anywhere;
    font: 400 12.5px/19px var(--font);
    color: var(--text-2);
    background: var(--code-box);
    border: 1px solid var(--line-soft);
    border-radius: 8px;
  }
  .line {
    margin: 0;
    font: 400 12.5px/18px var(--font);
    color: var(--text-2);
    overflow-wrap: anywhere;
  }
  .foot {
    margin: 0;
    font: 400 11.5px/16px var(--font);
    color: var(--text-3);
  }
  .link {
    border: 0;
    padding: 0;
    background: none;
    font: inherit;
    color: var(--cyan-text);
    text-decoration: underline;
    text-underline-offset: 2px;
  }
</style>
