<script lang="ts">
  // A view's short messages (design spec 4, Toast): bottom right, newest at
  // the bottom, at most three.
  import Icon from "./Icon.svelte";
  import type { Toasts } from "./lib/host.svelte";
  import type { IconName } from "./lib/icons";

  let { toasts }: { toasts: Toasts } = $props();
  const look: Record<string, [IconName, string]> = {
    info: ["info", "var(--p-text-2)"],
    ok: ["check", "var(--p-ok)"],
    warn: ["warn", "var(--p-warn)"],
    error: ["close", "var(--p-bad)"],
    limit: ["bench", "var(--p-light)"],
  };
</script>

{#if toasts.list.length}
  <div class="stack">
    {#each toasts.list as t (t.id)}
      <div class="toast kdp-toast-in" role={t.level === "error" || t.level === "warn" ? "alert" : "status"}>
        <span style:color={look[t.level]?.[1]}><Icon name={look[t.level]?.[0] ?? "info"} /></span>
        <div class="words">
          <span class="title">{t.title}</span>
          {#if t.body}<span class="body">{t.body}</span>{/if}
        </div>
        {#if t.action}
          <button
            type="button"
            class="kdp-btn ghost small"
            onclick={() => {
              t.action?.run();
              toasts.close(t.id);
            }}>{t.action.label}</button
          >
        {/if}
        <button type="button" class="kdp-btn icon small" aria-label="Close" onclick={() => toasts.close(t.id)}><Icon name="close" size={14} /></button>
      </div>
    {/each}
  </div>
{/if}

<style>
  .stack {
    position: absolute;
    right: 16px;
    bottom: 16px;
    z-index: 30;
    display: flex;
    flex-direction: column;
    gap: 8px;
    width: min(380px, calc(100% - 32px));
    pointer-events: none;
  }
  .toast {
    pointer-events: auto;
    background: var(--p-s2);
    border: 1px solid var(--p-line);
    border-radius: 12px;
    box-shadow: 0 12px 32px rgba(2, 6, 16, 0.5);
    padding: 12px 14px;
    display: flex;
    gap: 10px;
    align-items: flex-start;
  }
  .toast > span {
    margin-top: 1px;
  }
  .words {
    flex: 1;
    min-width: 0;
    display: flex;
    flex-direction: column;
    gap: 2px;
  }
  .title {
    font: 600 13px/18px var(--p-ui);
    color: var(--p-text);
  }
  .body {
    font: 400 12.5px/18px var(--p-ui);
    color: var(--p-text-2);
    overflow-wrap: anywhere;
  }
  .toast :global(.kdp-btn) {
    margin: -5px 0;
  }
</style>
