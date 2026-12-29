<script lang="ts">
  // The right panel (design spec 5f): four tabs, Work · Changes · Pictures ·
  // Session, each built only while it is shown; its footer opens the work
  // view. The shell keeps the tab (bind:tab) and maps Ctrl 1-4 to it.
  import "./panel.css";
  import Icon from "./Icon.svelte";
  import ToastStack from "./ToastStack.svelte";
  import WorkTab from "./right/WorkTab.svelte";
  import ChangesTab from "./right/ChangesTab.svelte";
  import SessionTab from "./right/SessionTab.svelte";
  import { navigate, Toasts, type PanelTab } from "./lib/host.svelte";
  import { useHidden } from "./lib/live.svelte";
  import type { IconName } from "./lib/icons";
  import type { Session } from "../../lib/session/store.svelte";

  let {
    session,
    tab = $bindable("work"),
    onContext,
  }: {
    session: Session | undefined;
    tab?: PanelTab;
    /** "Details" on the context meter: the shell opens the composer's context popover (Ctrl I). */
    onContext?: () => void;
  } = $props();

  const tabs: { id: PanelTab; label: string; icon: IconName; key: string }[] = [
    { id: "work", label: "Work", icon: "workflow", key: "Ctrl 1" },
    { id: "changes", label: "Changes", icon: "changes", key: "Ctrl 2" },
    { id: "pictures", label: "Pictures", icon: "pictures", key: "Ctrl 3" },
    { id: "session", label: "Session", icon: "info", key: "Ctrl 4" },
  ];
  const toasts = new Toasts();
  const vis = useHidden();
  let tabEls: HTMLButtonElement[] = $state([]);

  function keyTabs(e: KeyboardEvent, i: number) {
    let to = -1;
    if (e.key === "ArrowRight") to = (i + 1) % tabs.length;
    else if (e.key === "ArrowLeft") to = (i - 1 + tabs.length) % tabs.length;
    else if (e.key === "Home") to = 0;
    else if (e.key === "End") to = tabs.length - 1;
    if (to < 0) return;
    e.preventDefault();
    tab = tabs[to].id;
    tabEls[to]?.focus();
  }
</script>

<aside class={["kdp", "rp", vis.hidden && "kdp-paused"]} aria-label="Work and session">
  <div class="tabs-row">
    <div class="tabs" role="tablist" aria-label="Right panel">
      {#each tabs as t, i (t.id)}
        <button
          bind:this={tabEls[i]}
          type="button"
          role="tab"
          id={"kdp-tab-" + t.id}
          aria-selected={tab === t.id}
          aria-controls="kdp-tabpanel"
          tabindex={tab === t.id ? 0 : -1}
          title={`${t.label} (${t.key})`}
          onclick={() => (tab = t.id)}
          onkeydown={(e) => keyTabs(e, i)}
        >
          <Icon name={t.icon} size={14} />{t.label}
        </button>
      {/each}
    </div>
  </div>

  <div class="body kdp-scroll kd-thin-scroll" id="kdp-tabpanel" role="tabpanel" aria-labelledby={"kdp-tab-" + tab} tabindex="-1">
    {#if !session}
      <p class="empty">Open a session to see its work here.</p>
    {:else}
      {#key session.id}
        {#if tab === "work"}
          <WorkTab {session} {toasts} />
        {:else if tab === "changes"}
          <ChangesTab {session} {toasts} />
        {:else if tab === "pictures"}
          {#await import("./pictures/PicturesView.svelte") then m}
            <m.default {session} embedded />
          {/await}
        {:else}
          <SessionTab {session} {onContext} />
        {/if}
      {/key}
    {/if}
  </div>

  <div class="foot">
    <button type="button" class="open-work" onclick={() => navigate("work")}>Open the work view<kbd>Ctrl E</kbd></button>
  </div>
  <ToastStack {toasts} />
</aside>

<style>
  .rp {
    position: relative;
    height: 100%;
    min-width: 0;
    overflow: hidden;
    background: var(--p-s1);
    border-left: 1px solid var(--p-line-soft);
    display: flex;
    flex-direction: column;
    container: rp / inline-size;
  }
  .tabs-row {
    height: 48px;
    flex: none;
    display: flex;
    align-items: center;
    padding: 0 12px;
  }
  .tabs {
    flex: 1;
    min-width: 0;
    display: flex;
    padding: 3px;
    gap: 2px;
    border-radius: 9px;
    background: var(--p-bg);
    border: 1px solid var(--p-line);
  }
  /* each tab as wide as its words and some room (the bolder active label
     filled an equal share to its edges), sharing what is left */
  .tabs button {
    flex: 1 1 auto;
    min-width: 0;
    height: 28px;
    padding: 0 8px;
    border: 0;
    border-radius: 6px;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    gap: 4px;
    font: 500 12.5px/1 var(--p-ui);
    white-space: nowrap;
    background: transparent;
    color: var(--p-text-2);
    overflow: hidden;
  }
  .tabs button:hover {
    color: var(--p-text);
  }
  .tabs button[aria-selected="true"] {
    background: var(--p-s3);
    color: var(--p-text);
    font-weight: 600;
    box-shadow: 0 1px 2px rgba(0, 0, 0, 0.35);
  }
  @container rp (max-width: 300px) {
    .tabs button :global(.kdp-icon) {
      display: none;
    }
  }
  .body {
    flex: 1;
    min-height: 0;
    /* 8 px on the right plus the 8 px kept for the (thin) scrollbar: the
       content ends 16 px from the edge, as it starts 16 px from the left,
       and does not shift when the bar comes; rows reach 8 px into the
       padding on either side */
    padding: 8px 8px 16px 16px;
    display: flex;
    flex-direction: column;
    gap: 20px;
    outline: none;
    scrollbar-gutter: stable;
  }
  .empty {
    margin: 0;
    font: 400 13px/20px var(--p-ui);
    color: var(--p-text-3);
  }
  .foot {
    flex: none;
    padding: 10px 16px;
    border-top: 1px solid var(--p-line-soft);
  }
  .open-work {
    border: 0;
    padding: 0;
    background: transparent;
    font: 500 13px/20px var(--p-ui);
    color: var(--p-cyan-text);
    display: inline-flex;
    gap: 8px;
    align-items: center;
  }
  .open-work:hover {
    text-decoration: underline;
  }
  .open-work kbd {
    background: var(--p-bg);
  }
</style>
