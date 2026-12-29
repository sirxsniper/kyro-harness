<script lang="ts">
  // The picture viewer (design spec 8c): a modal of 90 % of the window, the
  // picture fitted (a click shows it at its real size), ← → through the
  // session's pictures, and a side column with its caption, when, the tool
  // and turn it came from, its file and how the model reviewed it. A
  // picture Kyro Cloud made shows whole here (an animation plays: the
  // conversation shows only its still), with Save a copy…. Built when
  // opened, dropped when closed. Opened from the Pictures tab, or over the
  // conversation (PictureViewer), where a picture the tab does not list
  // shows on its own.
  import "../panel.css";
  import Icon from "../Icon.svelte";
  import { ago, dayTime } from "../lib/format";
  import { Toasts, getBackend, openFile } from "../lib/host.svelte";
  import { caption, review, reviewLines } from "../lib/pictures";
  import type { DesktopPicture } from "../../../lib/contract";

  let { pictures, index = $bindable(0), onclose, root }: { pictures: DesktopPicture[]; index?: number; onclose: () => void; root?: string } = $props();

  let dlg = $state<HTMLDialogElement>();
  let real = $state(false);
  const broken = $state<Record<string, boolean>>({});
  const p = $derived(pictures[index]);
  const r = $derived(p ? review(p) : "none");
  // The picture shown: an animation's GIF (it plays), else the picture.
  const src = $derived(p ? (p.moving ? "/kd/blob/" + p.moving + "?type=image/gif" : "/kd/blob/" + p.sha) : "");
  const toasts = new Toasts();

  async function saveCopy() {
    if (!p) return;
    const base = p.path?.split(/[\\/]/).pop();
    const name = (p.moving ? base : p.name) || base || "picture.png";
    try {
      const to = await (await getBackend()).saveBlob({ blob: p.moving ?? p.sha, name });
      if (to) toasts.show({ title: "Saved to " + to, level: "ok" });
    } catch (e) {
      toasts.show({ title: "The copy was not saved", body: e instanceof Error ? e.message : String(e), level: "error" });
    }
  }

  $effect(() => {
    const d = dlg;
    d?.showModal();
    return () => d?.close();
  });

  function step(d: number) {
    if (!pictures.length) return;
    index = (index + d + pictures.length) % pictures.length;
    real = false;
  }

  function keys(e: KeyboardEvent) {
    if (e.key === "ArrowRight") step(1);
    else if (e.key === "ArrowLeft") step(-1);
    else return;
    e.preventDefault();
  }
</script>

<dialog
  bind:this={dlg}
  class="kdp lb kdp-dialog-in"
  aria-label="Picture viewer"
  onclose={onclose}
  onkeydown={keys}
  onclick={(e) => e.target === dlg && dlg?.close()}
>
  {#if p}
    <div class="frame">
      <div class={["stage", real && "real"]}>
        <button type="button" class="pic" aria-label={real ? "Fit the picture" : "Show it at its real size"} onclick={() => (real = !real)}>
          {#if broken[p.sha]}
            <span class="gone"><Icon name="image" size={28} /><span>The picture's file is gone.</span></span>
          {:else}
            <img {src} alt={p.note || caption(p)} onerror={() => (broken[p.sha] = true)} />
          {/if}
        </button>
        {#if pictures.length > 1}
          <button type="button" class="nav prev kdp-btn icon" aria-label="Previous picture" onclick={() => step(-1)}><Icon name="chevron-left" size={20} /></button>
          <button type="button" class="nav next kdp-btn icon" aria-label="Next picture" onclick={() => step(1)}><Icon name="chevron-right" size={20} /></button>
        {/if}
      </div>
      <aside class="side">
        <div class="top">
          <span class="kdp-meta kdp-num">{index + 1} of {pictures.length}</span>
          <button type="button" class="kdp-btn icon small" aria-label="Close" onclick={() => dlg?.close()}><Icon name="close" size={16} /></button>
        </div>
        <h2 class="cap kdp-mono">{caption(p)}</h2>
        <dl>
          {#if p.at > 0}
            <dt>When</dt>
            <dd>{dayTime(p.at)} · {ago(p.at)}</dd>
          {/if}
          <dt>From</dt>
          <dd>{p.kind === "made" ? "Kyro Cloud · " : ""}{p.tool}{p.turn ? " · turn " + p.turn : p.kind === "made" ? " · earlier in this conversation" : " · turn " + p.turn}</dd>
          {#if p.note}
            <dt>Shows</dt>
            <dd>{p.note}</dd>
          {/if}
          {#if p.path}
            <dt>File</dt>
            <dd class="kdp-mono path">{#each p.path.split(/(?<=[\\/])/) as part, i (i)}{part}<wbr />{/each}</dd>
          {/if}
        </dl>
        {#if p.number}
          <div class="review">
            <h3 class="kdp-caps">Review</h3>
            {#each reviewLines(p) as l (l.kind)}
              <p><span class={["kdp-chip", l.kind === "wrong" ? "bad" : l.kind === "seen" ? "ok" : "warn"]}>{l.kind === "wrong" ? "Wrong" : l.kind === "seen" ? "Seen" : "Missing"}</span> {l.text}</p>
            {:else}
              <p><span class="kdp-chip">Not reviewed</span> The model has not said what it saw in it yet.</p>
            {/each}
            {#if r === "wrong"}<p class="dim">No proof until it is fixed and pictured again.</p>{/if}
          </div>
        {/if}
        {#if p.path || p.sha}
          <div class="acts">
            {#if p.path}<button type="button" class="kdp-btn small" onclick={() => openFile(p.path!, "default", root)}><Icon name="external" size={14} />Open</button>{/if}
            <button type="button" class="kdp-btn ghost small" onclick={saveCopy}><Icon name="export" size={14} />Save a copy…</button>
            {#if p.path}<button type="button" class="kdp-btn ghost small" onclick={() => openFile(p.path!, "reveal", root)}><Icon name="folder" size={14} />Show in folder</button>{/if}
          </div>
        {/if}
        <p class="keys">← → pictures · click: real size · Esc closes</p>
      </aside>
    </div>
  {/if}
</dialog>

<style>
  .lb {
    width: 90vw;
    height: 90vh;
    max-width: none;
    max-height: none;
    padding: 0;
    border: 1px solid var(--p-line);
    border-radius: 16px;
    background: var(--p-s2);
    color: var(--p-text);
    box-shadow: var(--p-shadow-dialog);
    overflow: hidden;
  }
  .lb::backdrop {
    background: var(--p-scrim, rgba(3, 7, 16, 0.62));
  }
  .frame {
    display: flex;
    height: 100%;
    min-height: 0;
  }
  .stage {
    position: relative;
    flex: 1;
    min-width: 0;
    background: var(--p-bg);
    display: flex;
    align-items: center;
    justify-content: center;
    overflow: hidden;
  }
  .stage.real {
    overflow: auto;
    align-items: flex-start;
    justify-content: flex-start;
  }
  .pic {
    border: 0;
    padding: 16px;
    background: transparent;
    width: 100%;
    height: 100%;
    display: flex;
    align-items: center;
    justify-content: center;
    cursor: zoom-in;
  }
  .real .pic {
    width: auto;
    height: auto;
    cursor: zoom-out;
  }
  /* framed, so a white page stands off the stage in the light theme too */
  .pic img {
    max-width: 100%;
    max-height: 100%;
    object-fit: contain;
    border: 1px solid var(--p-line);
    border-radius: 8px;
    box-shadow: var(--p-shadow-pop);
  }
  .gone {
    display: flex;
    flex-direction: column;
    align-items: center;
    gap: 8px;
    color: var(--p-text-3);
    font: 400 13px/18px var(--p-ui);
  }
  .real .pic img {
    max-width: none;
    max-height: none;
  }
  .nav {
    position: absolute;
    top: 50%;
    margin-top: -16px;
    background: var(--p-s2) !important;
    border: 1px solid var(--p-line) !important;
  }
  .prev {
    left: 12px;
  }
  .next {
    right: 12px;
  }
  .side {
    width: 300px;
    flex: none;
    border-left: 1px solid var(--p-line-soft);
    padding: 12px 16px 16px;
    display: flex;
    flex-direction: column;
    gap: 12px;
    overflow: auto;
  }
  .top {
    display: flex;
    align-items: center;
    justify-content: space-between;
  }
  .cap {
    margin: 0;
    font-size: 13px;
    font-weight: 600;
    overflow-wrap: anywhere;
  }
  dl {
    margin: 0;
    display: grid;
    grid-template-columns: 56px minmax(0, 1fr);
    gap: 6px 10px;
    font: 400 12.5px/18px var(--p-ui);
  }
  dt {
    color: var(--p-text-3);
  }
  dd {
    margin: 0;
    color: var(--p-text);
  }
  /* breaks after a separator (<wbr>), never inside a folder's name; a name
     longer than the column still breaks rather than running out */
  .path {
    font-size: 12px;
    overflow-wrap: break-word;
  }
  .review {
    display: flex;
    flex-direction: column;
    gap: 6px;
  }
  .review p {
    margin: 0;
    font: 400 12.5px/18px var(--p-ui);
    color: var(--p-text-2);
  }
  .review .dim {
    color: var(--p-text-3);
  }
  .acts {
    display: flex;
    flex-wrap: wrap;
    gap: 6px;
  }
  .keys {
    margin: auto 0 0;
    font: 400 12px/16px var(--p-ui);
    color: var(--p-text-3);
  }
  @media (max-width: 760px) {
    .frame {
      flex-direction: column;
    }
    .side {
      width: auto;
      border-left: 0;
      border-top: 1px solid var(--p-line-soft);
      max-height: 40%;
    }
  }
</style>
