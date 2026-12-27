<script lang="ts">
  // In-app toasts (design spec 4 Toast, 8i), bottom right above the status
  // bar, at most three. With the shell there it draws the shell's list
  // (getApp().toasts: the shell already toasts kd:alert for a session not on
  // screen); without it, the area's own list, and kd:alert itself.
  import { onMount } from "svelte";
  import type { AlertEvent } from "../../lib/contract";
  import Icon from "./Icon.svelte";
  import { promptsBackend, promptsSessions, shell, showSession } from "./app";
  import { closeToast, holdToast, toast, toasts, type Toast, type ToastLevel } from "./toasts.svelte";

  // Where the shell places the stack (its width and its bottom, in px):
  // inside the right panel's column, or above the composer it would cover.
  let { width, bottom }: { width?: number; bottom?: number } = $props();

  const icon: Record<ToastLevel, "info" | "check" | "warn" | "close" | "bench"> = { info: "info", ok: "check", warn: "warn", error: "close", limit: "bench" };

  const app = shell();
  // The shell's toasts in the area's shape (one action, drawn as a link).
  const list = $derived<Toast[]>(
    app ? app.toasts.slice(-3).map((t) => ({ id: t.id, level: t.level as ToastLevel, title: t.title, body: t.body, actions: t.action ? [t.action] : undefined })) : toasts.list,
  );

  onMount(() => {
    if (app) return;
    let off: (() => void) | undefined;
    let gone = false;
    void promptsBackend().then((b) => {
      if (gone) return;
      off = b.on("kd:alert", (e: AlertEvent) => {
        if (!document.hasFocus() || document.visibilityState !== "visible") return; // the system's notification does it
        if (promptsSessions()?.activeId === e.session) return;
        toast({ level: "info", title: e.title, body: e.body, actions: [{ label: "Open", run: () => showSession(e.session) }] });
      });
    });
    return () => {
      gone = true;
      off?.();
    };
  });
</script>

<div class="toasts" data-kdp="toasts" role="region" aria-label="Notices" style:width={width ? width + "px" : undefined} style:bottom={bottom ? bottom + "px" : undefined}>
  {#each list as t (t.id)}
    <div
      class={["toast", t.level, t.leaving ? "out" : "kd-toast"]}
      role={t.level === "error" || t.level === "warn" ? "alert" : "status"}
      onpointerenter={() => holdToast(t.id, true)}
      onpointerleave={() => holdToast(t.id, false)}
      onfocusin={() => holdToast(t.id, true)}
      onfocusout={() => holdToast(t.id, false)}
    >
      <span class="icon"><Icon name={icon[t.level] ?? "info"} size={16} /></span>
      <div class="text">
        <span class="title">{t.title}</span>
        {#if t.body}<span class="body">{t.body}</span>{/if}
        {#if t.actions?.some((a) => a.primary)}
          <span class="actions">
            {#each t.actions as a, i (i)}
              <button type="button" class={["kdp-btn small", a.primary ? "primary" : "ghost"]} onclick={() => { a.run(); closeToast(t.id); }}>{a.label}</button>
            {/each}
          </span>
        {/if}
      </div>
      {#if t.actions?.length && !t.actions.some((a) => a.primary)}
        {#each t.actions as a, i (i)}
          <button type="button" class="kdp-btn ghost small link" onclick={() => { a.run(); closeToast(t.id); }}>{a.label}</button>
        {/each}
      {/if}
      <button type="button" class="kdp-btn icon close" aria-label="Close" onclick={() => closeToast(t.id)}><Icon name="close" size={14} /></button>
    </div>
  {/each}
</div>

<style>
  .toasts {
    position: fixed;
    right: 16px;
    bottom: 44px;
    z-index: 50;
    /* 380 at most; the shell gives the room it has (the right panel's column) */
    width: min(380px, calc(100vw - 32px));
    display: flex;
    flex-direction: column;
    gap: 8px;
    pointer-events: none;
  }
  .toast {
    pointer-events: auto;
    background: var(--surface-2);
    border: 1px solid var(--line);
    border-radius: var(--r-pop);
    box-shadow: var(--shadow-toast);
    padding: 12px 14px;
    display: flex;
    gap: 10px;
    align-items: flex-start;
    color: var(--text);
  }
  .toast.out {
    animation: kd-toast-out 160ms ease-in both;
  }
  .icon {
    display: flex;
    padding-top: 1px;
    color: var(--text-2);
  }
  .ok .icon {
    color: var(--ok);
  }
  .warn .icon {
    color: var(--warn);
  }
  .error .icon {
    color: var(--bad);
  }
  .limit .icon {
    color: var(--light);
  }
  .text {
    flex: 1;
    min-width: 0;
    display: flex;
    flex-direction: column;
    gap: 2px;
  }
  .title {
    font: 600 13px/18px var(--font);
    overflow-wrap: anywhere;
  }
  .body {
    font: 400 12.5px/18px var(--font);
    color: var(--text-2);
    overflow-wrap: anywhere;
  }
  .actions {
    display: flex;
    flex-wrap: wrap;
    gap: 8px;
    margin-top: 6px;
  }
  .link {
    color: var(--cyan-text);
    margin-top: -4px;
    font-weight: 600;
  }
  .close {
    width: 24px;
    height: 24px;
    margin: -2px -4px 0 0;
  }
  :global(:root[data-motion="reduced"]) .toast.out,
  :global(:root[data-motion="off"]) .toast.out {
    animation: none;
    opacity: 0;
  }
</style>
