<script lang="ts">
  // The window (design spec 5): the title bar (Windows) or header bar
  // (GNOME), the rail, the conversation column (session header, find bar,
  // conversation, the docked card and the composer), the right panel (a
  // column, or a drawer below 1280 px) with the output viewer over it, and
  // the status bar. Full views (work, changes, sessions, pictures) take the
  // conversation column and the right panel; Settings and the first run
  // take the whole body. The other areas' parts are mounted here by name.
  import { Composer, CommandPalette } from "../composer";
  import { ChangesView, PicturesView, RightPanel, SessionsView, WorkView, setPanelHost } from "../panel";
  import { DialogHost, PromptHost, ToastHost, docksCard, trustDeclined } from "../prompts";
  import { Conversation, FindBar, OutputViewer, PictureViewer } from "../conversation";
  import { getApp } from "./app.svelte";
  import Divider from "./Divider.svelte";
  import HeaderBar from "./HeaderBar.svelte";
  import HelpDialog from "./HelpDialog.svelte";
  import Rail from "./Rail.svelte";
  import SessionHeader from "./SessionHeader.svelte";
  import Start from "./Start.svelte";
  import StatusBar from "./StatusBar.svelte";
  import TitleBar from "./TitleBar.svelte";
  import { endedLine, working } from "./session";
  import { openPopover } from "./actions";

  const app = getApp();
  const s = $derived(app.active);
  // The panel's links lead through the shell; its views use the app's backend.
  setPanelHost({ backend: app.backend, navigate: (v, nav) => app.openView(v, nav) });
  // Settings and the first run are not on the first screen: loaded when opened.
  const settings = () => import("../settings");
  const view = $derived(app.ui.view);
  const wide = $derived(app.width >= 1280);
  const railMode = $derived(app.width < 760 ? "hidden" : app.width < 1100 ? "compact" : "full");
  // the wizard stays up while it opens the project's session itself (it
  // sets firstRun false when it finishes or is skipped)
  const whole = $derived(view === "settings" || (app.firstRun && app.booted));
  const showRail = $derived(!whole && app.prefs.sidebar && railMode !== "hidden");
  const fullView = $derived(view === "work" || view === "changes" || view === "sessions" || view === "pictures");
  const rightCol = $derived(!whole && !fullView && !!s && wide && app.prefs.rightPanel);
  const rightDrawer = $derived(!whole && !fullView && !!s && !wide && app.ui.drawer);

  let railW = $state(264);
  let rightW = $state(360);
  $effect(() => {
    railW = Math.max(232, Math.min(360, app.prefs.sidebarWidth || 264));
    rightW = Math.max(300, Math.min(560, app.prefs.rightWidth || 360));
  });

  // A card Kyro asks on its own (a permission, a question) docks over the
  // composer, which the full views (work, changes, sessions, pictures)
  // hide: a new one brings the conversation back so it is seen. Pickers
  // come from what the user just did (a view's rewind or fork draws its
  // own), so they do not.
  let cardSeen = "";
  $effect(() => {
    const p = s?.prompt as { id?: string; kind?: string } | undefined;
    if (!p?.id || p.id === cardSeen) return;
    cardSeen = p.id;
    if (fullView && p.kind !== "picker" && docksCard(s)) app.back();
  });

  // Bypass on and a turn running, no card waiting: the composer's frame
  // flows (the composer reads data-bypass-flow on its zone).
  const bypassFlow = $derived(!!s && s.status?.mode === "bypass" && working(s));

  // Toasts (design spec 4): bottom right, up to 380 px wide (so a title
  // stays on one line), 16 px above the status bar. A toast that would
  // reach the composer or its card sits above them instead; one that keeps
  // to the right panel sits above the panel's foot ("Open the work view").
  // Sizes come from the browser's resize observer (bind:client*), nothing
  // polls.
  let columnW = $state(0);
  let zoneH = $state(0);
  const statusH = 28;
  // the right panel's foot: 10 px padding either side of a 20 px line, its rule
  const panelFootH = 41;
  const toastPlace = $derived.by(() => {
    const room = Math.min(380, app.width - 32);
    if (fullView || whole || !s || !zoneH || !columnW) return { width: room, bottom: statusH + 16 };
    const card = Math.min(760, columnW - 56);
    // from the window's right edge to the composer card's
    const free = (rightCol ? rightW : 0) + (columnW - card) / 2;
    if (16 + room + 8 <= free) return { width: room, bottom: rightCol ? statusH + panelFootH + 8 : statusH + 16 };
    // too wide for the room beside the composer, with the right panel
    // there: it keeps to the panel's column, as wide as it is (above the
    // composer it covered the newest reply's Copy and its lines)
    if (rightCol && rightW - 32 >= 240) return { width: Math.min(room, rightW - 32), bottom: statusH + panelFootH + 8 };
    return { width: room, bottom: statusH + zoneH + 8 };
  });
  const toastRoom = $derived(toastPlace.width);
  const toastBottom = $derived(toastPlace.bottom);
</script>

<div class="window" data-view={view} data-platform={app.platform}>
  {#if app.platform === "linux"}<HeaderBar />{:else}<TitleBar />{/if}
  <div class="body">
    {#if whole}
      <main class="whole">
        {#if app.info}
          {#await settings() then m}
            {#if view === "settings"}
              <m.SettingsWindow backend={app.backend} app={app.info} prefs={app.prefs} session={app.settingsSession} section={app.ui.nav.arg} onclose={() => app.back()} />
            {:else}
              <m.FirstRun
                backend={app.backend}
                app={app.info}
                sessions={app.sessions}
                ondone={(id: string) => {
                  app.firstRun = false;
                  app.show(id);
                  void app.loadProjects();
                }}
                oncancel={() => (app.firstRun = false)} />
            {/if}
          {/await}
        {/if}
      </main>
    {:else}
      {#if showRail}
        <div class="railcol" style="width: {railMode === 'compact' ? 56 : railW}px">
          <Rail compact={railMode === "compact"} />
        </div>
        {#if railMode === "full"}
          <Divider value={railW} min={232} max={360} side="left" label="Resize the sessions" onchange={(w) => (railW = w)} ondone={(w) => app.setPrefs({ sidebarWidth: w })} />
        {/if}
      {/if}
      <main class="column" aria-label="Session" bind:clientWidth={columnW}>
        {#if fullView && s}
          {#if view === "work"}<WorkView session={s} select={app.ui.nav.item} />
          {:else if view === "changes"}<ChangesView session={s} path={app.ui.nav.path} scope={app.ui.nav.scope} />
          {:else if view === "sessions"}<SessionsView session={s} sessions={app.sessions} />
          {:else}<PicturesView session={s} item={app.ui.nav.item} />{/if}
        {:else if fullView}
          <Start />
        {:else if s}
          {#key s.id}
            <SessionHeader session={s} />
            {#if app.ui.find}<FindBar session={s} />{/if}
            <Conversation session={s} />
            <div class="composer-zone" data-bypass-flow={bypassFlow ? "" : undefined} bind:clientHeight={zoneH}>
              <PromptHost session={s} />
              <Composer session={s} />
              {#if s.info.state === "ended"}
                <div class="ended">
                  <span>{endedLine(s.info.why, trustDeclined(s.t.items))}</span>
                  <button type="button" onclick={() => app.reopen(s)}>Open it again</button>
                </div>
              {/if}
            </div>
          {/key}
        {:else if app.booted}
          <Start />
        {/if}
      </main>
      {#if rightCol}
        <Divider value={rightW} min={300} max={560} side="right" label="Resize the right panel" onchange={(w) => (rightW = w)} ondone={(w) => app.setPrefs({ rightWidth: w })} />
        <div class="rightcol" style="width: {rightW}px">
          <RightPanel session={s} bind:tab={app.ui.rightTab} onContext={() => openPopover("context")} />
        </div>
      {/if}
      {#if rightDrawer}
        <div class="drawer kd-drawer" style="width: {Math.min(rightW, app.width - 16)}px">
          <RightPanel session={s} bind:tab={app.ui.rightTab} onContext={() => openPopover("context")} />
        </div>
      {/if}
      {#if app.ui.output}<OutputViewer />{/if}
      {#if app.ui.picture}{#key app.ui.picture}<PictureViewer />{/key}{/if}
    {/if}
  </div>
  <!-- Settings stands as a window of its own (design spec 8j) and the first
       run is a wizard window (8k): no status bar under either -->
  {#if !whole}<StatusBar session={s} />{/if}
</div>

<CommandPalette />
<DialogHost />
<ToastHost width={toastRoom} bottom={toastBottom} />
{#if app.ui.help}<HelpDialog />{/if}

<style>
  .window {
    height: 100%;
    display: flex;
    flex-direction: column;
    background: var(--bg);
    min-width: 0;
  }
  .body {
    flex: 1;
    min-height: 0;
    display: flex;
    position: relative;
    min-width: 0;
  }
  .railcol,
  .rightcol {
    flex: none;
    min-width: 0;
    height: 100%;
    overflow: hidden;
  }
  .column {
    flex: 1 1 0;
    min-width: 0;
    display: flex;
    flex-direction: column;
    position: relative;
  }
  .whole {
    flex: 1;
    min-width: 0;
    display: flex;
    flex-direction: column;
    overflow: auto;
  }
  .composer-zone {
    position: relative;
    flex: none;
    display: flex;
    flex-direction: column;
  }
  .ended {
    width: min(760px, calc(100% - 56px));
    margin: 0 auto 12px;
    display: flex;
    align-items: center;
    gap: 12px;
    padding: 10px 14px;
    border-radius: var(--r-card);
    border: 1px solid var(--line-soft);
    background: var(--surface-1);
    font: 400 13px/20px var(--font);
    color: var(--text-2);
  }
  .ended button {
    margin-left: auto;
    height: 28px;
    padding: 0 12px;
    border-radius: 8px;
    border: 0;
    background: var(--cyan);
    color: var(--on-cyan);
    font: 600 12.5px var(--font);
    flex: none;
  }
  .drawer {
    position: absolute;
    top: 0;
    right: 0;
    bottom: 0;
    z-index: 15;
    box-shadow: var(--shadow-pop);
    background: var(--surface-1);
  }
</style>
