<script lang="ts">
  // The turn's footer, its proof (design spec 7): checked or not, the
  // files it changed (each opens in the Changes view), its pictures, its
  // figures, and the background work that goes on.
  import { Button, Icon, duration } from "../../lib/ui";
  import type { Item } from "../../lib/contract";
  import type { Session } from "../../lib/session/store.svelte";
  import { getApp } from "../shell/app.svelte";

  let { item, session }: { item: Item<"turn_end">; session: Session } = $props();
  const app = getApp();
  const f = $derived(item.fields);
  const evidence = $derived((f.evidence ?? []).join(" · "));
  const changed = $derived(f.changed ?? []);
  const shownFiles = $derived(changed.slice(0, 4));
  const pictures = $derived((session.t.state.desktop?.pictures ?? []).filter((p) => p.turn === f.turn && p.number).sort((a, b) => (a.number ?? 0) - (b.number ?? 0)));
  const jobs = $derived(session.t.items.filter((i) => i.kind === "job" && (i.fields as { state?: string }).state === "running"));
  // "Stop job 1": the footer names the job as the "Still working" line does
  const jobName = $derived(/^job \d+/.exec(f.still_working?.[0] ?? "")?.[0] ?? "the job");
  const tps = $derived(f.write_tps ? ` · ${f.write_tps.toFixed(1)} tok/s` : "");
  // Checks that failed in this turn although the project's checks passed
  // (a goal's or an extra check, tried in a fresh copy): the proof says
  // so too, never a bare "Checked" right under their failure.
  const failedAbove = $derived.by(() => {
    if (f.checks !== "checked") return 0;
    const items = session.t.items;
    let n = 0;
    for (let i = items.findIndex((x) => x.id === item.id) - 1; i >= 0; i--) {
      const it = items[i];
      if (it.parent) continue;
      if (it.kind === "turn_end" || it.kind === "user_message") break;
      const t = it.fields as { name?: string; status?: string; display?: string };
      if (it.kind !== "tool_call" || (t.name !== "try_checks" && t.name !== "verify") || t.status !== "error") continue;
      const m = /(\d+) of (\d+) checks? passed/.exec(t.display ?? "");
      n += m ? Math.max(1, Number(m[2]) - Number(m[1])) : 1;
    }
    return n;
  });
  // What still goes on is said by the newest footer only: an older one's
  // "Still working" (with its Watch and Stop) would stack the same row
  // under every turn while the job runs.
  const newest = $derived.by(() => {
    const items = session.t.items;
    for (let i = items.length - 1; i >= 0; i--) if (items[i].kind === "turn_end" && !items[i].parent) return items[i].id === item.id;
    return false;
  });
</script>

<div class="end" data-kind="turn_end">
  {#if f.outcome === "stopped" && f.checks === "none"}
    <div class="row"><Icon name="stop" size={16} style="color: var(--warn)" /><span class="b warn">Stopped</span></div>
  {:else if f.checks === "checked"}
    <div class="row proof"><Icon name="checks" size={16} style="color: var(--ok)" /><span class="b ok">Checked</span>{#if evidence}<span class="dim">· {evidence}</span>{/if}{#if failedAbove}<span class="warn">· {failedAbove === 1 ? "another check" : `${failedAbove} other checks`} failed above</span>{/if}</div>
  {:else if f.checks === "failing"}
    <div class="row proof"><Icon name="warn" size={16} style="color: var(--warn)" /><span class="b warn">Checks failing</span><span class="dim">· {evidence || "the project's checks did not pass after the last change"}</span></div>
  {:else if f.checks === "unchecked"}
    <div class="row proof"><Icon name="info" size={16} style="color: var(--text-2)" /><span class="dim">Not checked since the last change{evidence ? ` · ${evidence}` : ""}</span></div>
  {:else if f.checks === "no_checks" && changed.length}
    <div class="row proof"><Icon name="info" size={16} style="color: var(--text-3)" /><span class="dim3">Not checked · Kyro has no checks it can run here</span></div>
  {/if}
  {#if changed.length}
    <div class="row wrap">
      <span class="b">Changed {changed.length} file{changed.length === 1 ? "" : "s"}</span>
      {#each shownFiles as c (c.path)}
        <button type="button" class="file" onclick={() => app.openView("changes", { path: c.path, scope: "turn" })}>
          {c.path}
          {#if c.binary}<span class="dim3">binary</span>{:else}
            {#if c.added}<span class="add">+{c.added}</span>{/if}{#if c.removed}<span class="del">−{c.removed}</span>{/if}
          {/if}
        </button>
      {/each}
      {#if changed.length > shownFiles.length}
        <button type="button" class="file more" onclick={() => app.openView("changes", { scope: "turn" })}>and {changed.length - shownFiles.length} more</button>
      {/if}
    </div>
  {/if}
  {#if pictures.length}
    <div class="row wrap small">
      <span>Pictures:</span>
      {#each pictures as p (p.sha)}
        <button type="button" class="pic" onclick={() => app.openView("pictures", { item: p.sha })}>#{p.number} {p.place ?? ""} {p.size ?? ""}</button>
      {/each}
    </div>
  {/if}
  <div class="row figs tnum">{f.tool_calls} tool call{f.tool_calls === 1 ? "" : "s"} · {duration(f.duration_ms)}{tps}</div>
  {#if f.still_working?.length && newest}
    <div class="row wrap">
      <Icon name="agent" size={14} style="color: var(--purple)" />
      <span class="dim">Still working: {f.still_working.join(", ")} · Kyro carries on when it ends</span>
      <Button variant="ghost" size="sm" kbd="Ctrl+E" onclick={() => app.openView("work")}>Watch</Button>
      {#if jobs.length === 1}
        <Button variant="danger" size="sm" onclick={() => session.send({ type: "stop", target: jobs[0].id })}>Stop {jobName}</Button>
      {/if}
    </div>
  {/if}
</div>

<style>
  .end {
    display: flex;
    flex-direction: column;
    gap: 6px;
    padding-top: 12px;
    border-top: 1px solid var(--line-soft);
    font: 400 13px/20px var(--font);
    color: var(--text);
    max-width: 760px;
  }
  .row {
    display: flex;
    align-items: center;
    gap: 6px;
    min-width: 0;
  }
  .wrap {
    flex-wrap: wrap;
    gap: 4px 10px;
  }
  /* The proof's icon and word stay on its first line, whole, however long
     what it names (a turn's pictures, each with its clicks). */
  .proof {
    align-items: flex-start;
  }
  .proof > :global(svg) {
    flex: none;
    margin-top: 2px;
  }
  .proof > .b {
    flex: none;
  }
  .b {
    font-weight: 600;
  }
  .ok {
    color: var(--ok-text);
  }
  .warn {
    color: var(--warn-text);
  }
  .dim {
    color: var(--text-2);
  }
  .dim3 {
    color: var(--text-3);
  }
  .file {
    border: 0;
    background: transparent;
    padding: 0;
    font: 400 12.5px var(--mono);
    color: var(--cyan-text);
    display: inline-flex;
    gap: 6px;
  }
  .file:hover {
    text-decoration: underline;
  }
  .add {
    color: var(--ok-text);
  }
  .del {
    color: var(--bad);
  }
  .small {
    font-size: 12.5px;
    color: var(--text-2);
  }
  .pic {
    border: 0;
    background: transparent;
    padding: 0;
    color: var(--cyan-text);
    font: inherit;
  }
  .pic:hover {
    text-decoration: underline;
  }
  .figs {
    font-size: 12px;
    color: var(--text-3);
  }
</style>
