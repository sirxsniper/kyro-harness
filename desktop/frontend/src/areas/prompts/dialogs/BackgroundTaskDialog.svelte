<script lang="ts">
  // "Run a task in the background" (Dialogs board): a session of its own in
  // the folder, started with the task as its first message, in the mode
  // chosen, not shown (the rail lists it); "Share to your phone" turns on
  // remote control for it once it is ready.
  import type { Mode, SessionEvent } from "../../../lib/contract";
  import Icon from "../Icon.svelte";
  import Modal from "./Modal.svelte";
  import { findSession, promptsBackend, showSession } from "../app";
  import { newCommandId } from "../../../lib/contract";
  import { toast } from "../toasts.svelte";
  import { baseName, pathBreaks, tail } from "../logic";

  let { id, folder, mode: startMode, task: startTask, onclose }: { id: number; folder: string; mode: Mode; task: string; onclose: () => void } = $props();

  // svelte-ignore state_referenced_locally
  let task = $state(startTask);
  // svelte-ignore state_referenced_locally
  let mode = $state<Mode>(startMode);
  let share = $state(false);
  let busy = $state(false);
  let error = $state("");
  const modes: { value: Mode; label: string }[] = [
    { value: "ask", label: "Ask" },
    { value: "auto", label: "Auto" },
    { value: "bypass", label: "Bypass" },
  ];

  // said when Start finds no task; typing one takes it away
  const noTask = "Say what the task is.";

  async function start() {
    const text = task.trim();
    if (!text) {
      error = noTask;
      return;
    }
    busy = true;
    error = "";
    try {
      const b = await promptsBackend();
      const info = await b.openSession({ folder, mode, message: text });
      if (share) {
        // Remote control once the session is ready (the shared session's page
        // answers its cards).
        const off = b.on("kd:session", (e: SessionEvent) => {
          if (e.session !== info.id || e.what !== "ready") return;
          off();
          const s = findSession(info.id);
          const cmd = { type: "run_command" as const, name: "remote-control" };
          const sent = s ? s.send(cmd) : b.command(info.id, { ...cmd, id: newCommandId() }).then(() => undefined);
          void sent.then((ack) => {
            if (ack && ack.status === "refused") toast({ level: "warn", title: "Not shared to your phone", body: ack.message });
          });
        });
      }
      toast({ level: "ok", title: "Running in the background", body: `${tail(text, 60)} · ${baseName(folder)}`, actions: [{ label: "Show", run: () => showSession(info.id) }] });
      onclose();
    } catch (e) {
      error = e instanceof Error ? e.message : String(e);
    } finally {
      busy = false;
    }
  }

  function seg(e: KeyboardEvent) {
    if (e.key !== "ArrowRight" && e.key !== "ArrowLeft") return;
    e.preventDefault();
    const i = modes.findIndex((m) => m.value === mode);
    mode = modes[(i + (e.key === "ArrowRight" ? 1 : modes.length - 1)) % modes.length].value;
    (e.currentTarget as HTMLElement).querySelector<HTMLElement>('[aria-checked="true"]')?.focus();
  }
</script>

<Modal labelledby={"kdp-bg-" + id} oncancel={onclose}>
  <h2 id={"kdp-bg-" + id}>Run a task in the background</h2>
  <label class="kdp-field">
    Task
    <!-- svelte-ignore a11y_autofocus -->
    <textarea rows="2" bind:value={task} maxlength="20000" autofocus placeholder="What should Kyro do?" oninput={() => error === noTask && task.trim() && (error = "")} onkeydown={(e) => e.key === "Enter" && (e.ctrlKey || e.metaKey) && start()}></textarea>
  </label>
  <div class="row">
    <span class="lbl" id={"kdp-bg-mode-" + id}>Mode</span>
    <div class="kdp-seg" role="radiogroup" aria-labelledby={"kdp-bg-mode-" + id} tabindex="-1" onkeydown={seg}>
      {#each modes as m (m.value)}
        <button type="button" role="radio" class={{ bypass: m.value === "bypass" }} aria-checked={mode === m.value} tabindex={mode === m.value ? 0 : -1} onclick={() => (mode = m.value)}>{m.label}</button>
      {/each}
    </div>
  </div>
  <div class="share">
    <span class="phone"><Icon name="phone" size={16} /></span>
    <span class="share-text">
      <span id={"kdp-bg-share-" + id} class="share-title">Share to your phone</span>
      <span class="share-sub">Watch it and answer its cards from the Kyro console</span>
    </span>
    <button type="button" role="switch" class="kdp-switch" aria-checked={share} aria-labelledby={"kdp-bg-share-" + id} onclick={() => (share = !share)}></button>
  </div>
  <p class="where">In <code class="kdp-path">{#each pathBreaks(folder) as part, i (i)}{#if i}<wbr />{/if}{part}{/each}</code></p>
  {#if error}<div class="kdp-error" role="alert">{error}</div>{/if}
  <div class="kdp-buttons">
    <button type="button" class="kdp-btn" disabled={busy} onclick={onclose}>Cancel</button>
    <button type="button" class="kdp-btn primary" disabled={busy} onclick={start}>Start</button>
  </div>
</Modal>

<style>
  .row {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 8px 12px;
  }
  .lbl {
    font: 500 12.5px/16px var(--font);
    color: var(--text-2);
  }
  .share {
    display: flex;
    align-items: center;
    gap: 12px;
  }
  .phone {
    display: flex;
    color: var(--text-2);
  }
  .share-text {
    flex: 1;
    min-width: 0;
    display: flex;
    flex-direction: column;
    gap: 1px;
  }
  .share-title {
    font: 500 13px/18px var(--font);
  }
  .share-sub {
    font: 400 12px/16px var(--font);
    color: var(--text-3);
  }
  .where {
    font-size: 12.5px !important;
    line-height: 18px !important;
  }
  .where code {
    font: 400 12px var(--mono);
  }
</style>
