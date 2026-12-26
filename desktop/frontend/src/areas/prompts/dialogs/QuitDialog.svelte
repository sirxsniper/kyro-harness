<script lang="ts">
  // "Quit Kyro Desktop?" (design spec 8h): asked when Kyro works or waits and
  // the app would quit (Ctrl Q, the last window's close button). Quitting
  // ends every session as /exit does; their jobs stop too.
  import type { Item, SessionInfo } from "../../../lib/contract";
  import Modal from "./Modal.svelte";
  import { findSession, promptsBackend } from "../app";
  import { baseName } from "../logic";

  let { id, working, closing = false, onclose }: { id: number; working: SessionInfo[]; closing?: boolean; onclose: () => void } = $props();

  let busy = $state(false);
  let error = $state("");

  /** What each working session is doing, and the jobs that would stop. */
  const said = $derived.by(() => {
    const doing: string[] = [];
    const jobs: string[] = [];
    for (const info of working) {
      const s = findSession(info.id);
      const name = baseName(s?.status?.folder || info.folder);
      const what = s?.t.state.live?.working?.text || (s?.status?.state === "waiting" ? "waiting for your answer" : "working");
      doing.push(working.length > 1 ? `${name} (${what})` : what);
      for (const it of s?.t.items ?? []) {
        if (it.kind !== "job") continue;
        const f = (it as Item<"job">).fields;
        if (f.state === "running") jobs.push(f.label ? `${it.id.replace(/^job/, "job ")} (${f.label})` : it.id.replace(/^job/, "job "));
      }
    }
    const lead = working.length > 1 ? `Kyro is working in ${working.length} sessions: ${doing.join(", ")}.` : `Kyro is working: ${doing[0] ?? "working"}.`;
    const stop = working.length > 1 ? "Quitting stops them" : "Quitting stops it";
    return `${lead} ${stop}${jobs.length ? `, and ${jobs.join(", ")} ${jobs.length > 1 ? "stop" : "stops"} too` : ""}.`;
  });

  async function hide() {
    onclose();
    const b = await promptsBackend();
    await b.window("hide").catch(() => {});
  }

  async function quit() {
    busy = true;
    error = "";
    try {
      const b = await promptsBackend();
      const r = await b.quit(true);
      if (!r.quitting) error = "Kyro Desktop could not quit yet.";
      else onclose();
    } catch (e) {
      error = e instanceof Error ? e.message : String(e);
    } finally {
      busy = false;
    }
  }
</script>

<Modal labelledby={"kdp-quit-" + id} describedby={"kdp-quit-b-" + id} oncancel={onclose}>
  <h2 id={"kdp-quit-" + id}>Quit Kyro Desktop?</h2>
  <p id={"kdp-quit-b-" + id}>{said}</p>
  {#if error}<div class="kdp-error" role="alert">{error}</div>{/if}
  <div class="kdp-buttons">
    {#if closing}<button type="button" class="kdp-btn ghost left" disabled={busy} onclick={hide}>Keep working in the background</button>{/if}
    <button type="button" class="kdp-btn" disabled={busy} onclick={onclose}>Keep working</button>
    <button type="button" class="kdp-btn danger-solid" disabled={busy} onclick={quit}>Quit</button>
  </div>
</Modal>
