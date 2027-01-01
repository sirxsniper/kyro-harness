<script lang="ts">
  // The window's own title bar (design spec 5b, Windows 11): the tile, the
  // app's name and what it shows, the search that opens the palette, and
  // the caption buttons. The bar is the window's drag area (Wails reads
  // --wails-draggable); a double click maximises, as the system's does.
  // On a Mac the system draws the traffic lights over the bar's left end
  // (main.go): the bar leaves them room (none in full screen, where they
  // are away) and draws no caption buttons of its own.
  import { Icon, Kbd, Tile } from "../../lib/ui";
  import { getApp } from "./app.svelte";
  import { openPalette } from "./actions";
  import { needsYou } from "./session";

  const app = getApp();
  const s = $derived(app.active);
  // Settings (design spec 8j: "Settings — Kyro Desktop", no palette field)
  // and the first run's setup say what they are, not a session's state.
  const settings = $derived(app.ui.view === "settings");
  const setup = $derived(app.firstRun && app.booted);
  const state = $derived(
    settings || setup || !s || s.info.state === "ended"
      ? "idle"
      : needsYou(s)
        ? "needs_you"
        : s.status?.state === "working" || s.t.state.desktop?.title?.state === "working"
          ? "working"
          : s.t.state.desktop?.title?.state === "done"
            ? "done"
            : "idle",
  );
  const word = $derived(state === "working" ? "Working" : state === "needs_you" ? "Needs you" : state === "done" ? "Done" : "");
  const what = $derived(settings ? "" : setup ? "Set up Kyro Desktop" : s ? [app.title(s), app.projectName(s)].filter(Boolean).join(" · ") : "");
  const mac = $derived(app.platform === "mac");
</script>

<!-- svelte-ignore a11y_no_static_element_interactions -->
<header class={["titlebar", mac && "mac", mac && app.win.fullscreen && "full"]} style="--wails-draggable: drag" ondblclick={(e) => (e.target as HTMLElement).closest("button,a,input") || app.backend.window("toggle")}>
  <div class="left">
    <Tile size={16} />
    {#if settings}
      <span class="name">Settings</span><span class="what">— Kyro Desktop</span>
    {:else}
      <span class="name">Kyro Desktop</span>
      <span class="what">
        {#if word}<span class={["state", state]}>{word}</span><span class="sep">·</span>{/if}{what}
      </span>
    {/if}
  </div>
  {#if !settings}
    <button type="button" class="search" style="--wails-draggable: no-drag" aria-label="Search or run a command" onclick={() => openPalette("palette")}>
      <Icon name="search" size={14} />
      <span class="ph">Search or run a command</span>
      <Kbd keys={app.keys("palette")} />
    </button>
  {/if}
  <div class="right">
    {#if !mac}
      <div class="caps" style="--wails-draggable: no-drag">
        <button type="button" aria-label="Minimise" onclick={() => app.backend.window("minimise")}>
          <svg width="10" height="10" viewBox="0 0 10 10" aria-hidden="true"><path d="M0 5.5h10" stroke="currentColor" stroke-width="1" /></svg>
        </button>
        <button type="button" aria-label={app.win.maximised ? "Restore" : "Maximise"} onclick={() => app.backend.window("toggle")}>
          {#if app.win.maximised}
            <svg width="10" height="10" viewBox="0 0 10 10" aria-hidden="true"><path d="M2.5 2.5V.5h7v7h-2M.5 2.5h7v7h-7z" fill="none" stroke="currentColor" stroke-width="1" /></svg>
          {:else}
            <svg width="10" height="10" viewBox="0 0 10 10" aria-hidden="true"><rect x="0.5" y="0.5" width="9" height="9" fill="none" stroke="currentColor" stroke-width="1" /></svg>
          {/if}
        </button>
        <button type="button" class="close" aria-label="Close" onclick={() => app.backend.window("close")}>
          <svg width="10" height="10" viewBox="0 0 10 10" aria-hidden="true"><path d="M.5.5l9 9M9.5.5l-9 9" stroke="currentColor" stroke-width="1" /></svg>
        </button>
      </div>
    {/if}
  </div>
</header>

<style>
  .titlebar {
    height: 40px;
    flex: none;
    display: flex;
    align-items: center;
    background: var(--chrome);
    border-bottom: 1px solid var(--line-soft);
    user-select: none;
  }
  .left {
    flex: 1 1 0;
    min-width: 0;
    display: flex;
    align-items: center;
    gap: 10px;
    padding-left: 12px;
  }
  .name {
    font: 600 12.5px/1 var(--font);
    color: var(--text);
    white-space: nowrap;
  }
  .what {
    font: 400 12.5px/1 var(--font);
    color: var(--text-3);
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
    min-width: 0;
  }
  .state {
    font-weight: 600;
    color: var(--cyan-text);
  }
  .state.needs_you {
    color: var(--warn-text);
  }
  .state.done {
    color: var(--ok-text);
  }
  .sep {
    margin: 0 4px;
  }
  .search {
    flex: 0 1 380px;
    min-width: 0;
    height: 28px;
    display: flex;
    align-items: center;
    gap: 8px;
    padding: 0 6px 0 10px;
    border-radius: 8px;
    border: 1px solid var(--line-soft);
    background: var(--surface-1);
    color: var(--text-3);
    font: 400 12.5px/1 var(--font);
    text-align: left;
  }
  .search:hover {
    border-color: var(--line);
  }
  .ph {
    flex: 1;
    min-width: 0;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .right {
    flex: 1 1 0;
    display: flex;
    justify-content: flex-end;
  }
  /* a Mac: the traffic lights take the first 70 px or so */
  .mac .left {
    padding-left: 80px;
  }
  .mac.full .left {
    padding-left: 12px;
  }
  .mac .right {
    padding-right: 12px;
  }
  .caps {
    display: flex;
  }
  .caps button {
    width: 46px;
    height: 40px;
    border: 0;
    background: transparent;
    color: var(--caption-glyph);
    display: flex;
    align-items: center;
    justify-content: center;
  }
  .caps button:hover {
    background: var(--surface-3);
  }
  .caps .close:hover {
    background: var(--close-hover);
    color: #fff;
  }
  @media (max-width: 760px) {
    .name {
      display: none;
    }
    .search {
      flex-basis: 40px;
    }
    .search .ph,
    .search :global(kbd) {
      display: none;
    }
  }
</style>
