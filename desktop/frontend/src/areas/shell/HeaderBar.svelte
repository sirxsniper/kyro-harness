<script lang="ts">
  // The GNOME header bar (design spec 5c, libadwaita): the sidebar toggle,
  // New session, the title and its project in the middle, search, the main
  // menu and the round close button. The bar is the drag area.
  import { Icon, Menu, type MenuItem } from "../../lib/ui";
  import { getApp } from "./app.svelte";
  import { openPalette, toggleSidebar } from "./actions";

  const app = getApp();
  const s = $derived(app.active);
  let menuBtn = $state<HTMLButtonElement>();
  let menu = $state(false);
  const title = $derived(app.ui.view === "settings" ? "Settings" : s ? app.title(s) : "Kyro Desktop");
  const sub = $derived(s ? `${app.projectName(s)} · Kyro Desktop` : "Kyro Desktop");

  const items: MenuItem[] = [
    { label: "New window", kbd: "Ctrl+Shift+N", run: () => app.backend.window("new") },
    { label: "Open a folder…", kbd: app.keys("openFolder"), run: () => app.openFolder() },
    { label: "Sessions", kbd: "Ctrl+H", run: () => app.openView("sessions") },
    { label: "Settings", kbd: "Ctrl+,", run: () => app.openView("settings") },
    { label: "Keyboard shortcuts", kbd: "Ctrl+/", run: () => app.openView("help") },
    { separator: true },
    { label: "About Kyro Desktop", run: () => app.openView("settings", { arg: "about" }) },
    { label: "Quit", kbd: "Ctrl+Q", run: () => app.quit() },
  ];
</script>

<!-- svelte-ignore a11y_no_static_element_interactions -->
<header class="headerbar" style="--wails-draggable: drag" ondblclick={(e) => (e.target as HTMLElement).closest("button") || app.backend.window("toggle")}>
  <button type="button" class="hb" aria-label={app.prefs.sidebar ? "Hide the sessions" : "Show the sessions"} aria-pressed={app.prefs.sidebar} style="--wails-draggable: no-drag" onclick={toggleSidebar}>
    <Icon name="sidebar-left" size={16} />
  </button>
  <button type="button" class="hb" aria-label="New session" style="--wails-draggable: no-drag" onclick={() => app.newSession()}>
    <Icon name="plus" size={16} />
  </button>
  <div class="mid">
    <span class="t">{title}</span>
    <span class="s">{sub}</span>
  </div>
  <button type="button" class="hb" aria-label="Search or run a command" style="--wails-draggable: no-drag" onclick={() => openPalette("palette")}>
    <Icon name="search" size={16} />
  </button>
  <button type="button" class="hb" aria-label="Main menu" aria-haspopup="menu" aria-expanded={menu} bind:this={menuBtn} style="--wails-draggable: no-drag" onclick={() => (menu = !menu)}>
    <Icon name="menu" size={16} />
  </button>
  <button type="button" class="x" aria-label="Close" style="--wails-draggable: no-drag" onclick={() => app.backend.window("close")}>
    <Icon name="close" size={12} />
  </button>
</header>
<Menu bind:open={menu} anchor={menuBtn} {items} label="Main menu" placement="bottom-end" />

<style>
  .headerbar {
    height: 47px;
    flex: none;
    display: flex;
    align-items: center;
    gap: 6px;
    padding: 0 8px;
    background: var(--chrome);
    border-bottom: 1px solid var(--line-soft);
    user-select: none;
  }
  :global(:root[data-resolved="dark"]) .headerbar {
    background: var(--surface-1);
  }
  .hb {
    width: 34px;
    height: 34px;
    border: 0;
    border-radius: 8px;
    background: transparent;
    color: var(--text);
    display: flex;
    align-items: center;
    justify-content: center;
    flex: none;
  }
  .hb:hover,
  .hb[aria-pressed="true"],
  .hb[aria-expanded="true"] {
    background: var(--surface-3);
  }
  :global(:root[data-resolved="light"]) .hb[aria-pressed="true"] {
    background: var(--line-soft);
  }
  .mid {
    flex: 1;
    min-width: 0;
    display: flex;
    flex-direction: column;
    align-items: center;
    gap: 2px;
  }
  .t {
    font: 700 14px/18px var(--font);
    color: var(--text);
    max-width: 100%;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .s {
    font: 400 12px/14px var(--font);
    color: var(--text-3);
    max-width: 100%;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .x {
    width: 24px;
    height: 24px;
    margin: 0 4px 0 6px;
    border: 0;
    border-radius: 50%;
    background: color-mix(in srgb, var(--text) 10%, transparent);
    color: var(--text);
    display: flex;
    align-items: center;
    justify-content: center;
    flex: none;
  }
  .x:hover {
    background: color-mix(in srgb, var(--text) 18%, transparent);
  }
</style>
