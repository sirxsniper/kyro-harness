<script lang="ts">
  // The window's dialogs, one at a time: the shell's questions
  // (getApp().dialogs: "Quit Kyro Desktop?", "Close this session?"…) and the
  // area's own (dialogs.svelte.ts: confirm questions, "Run a task in the
  // background"), and the code map drawer beside them. Without the shell it
  // also follows kd:window (the last window's close while Kyro works asks
  // first) and kd:open (a notification clicked, a second launch with a
  // folder, a /worktree new session: shown). Mounted once; the heavier
  // dialogs load when first opened.
  import { onMount } from "svelte";
  import type { OpenEvent, WindowInfo } from "../../lib/contract";
  import ConfirmDialog from "./dialogs/ConfirmDialog.svelte";
  import QuitDialog from "./dialogs/QuitDialog.svelte";
  import { promptsBackend, routeOpen, shell } from "./app";
  import { answerDialog, askQuit, closeDialog, dialogs, type ConfirmButton } from "./dialogs.svelte";
  import { toast } from "./toasts.svelte";

  const app = shell();
  const shellTop = $derived(app?.dialogs[app.dialogs.length - 1]);
  const modals = $derived(dialogs.list.filter((d) => d.kind !== "codemap"));
  const top = $derived(modals[modals.length - 1]);
  const map = $derived(dialogs.list.filter((d) => d.kind === "codemap").at(-1));

  function style(variant: string | undefined): ConfirmButton["style"] {
    return variant === "danger-solid" ? "danger" : variant === "primary" ? "primary" : variant === "ghost" ? "ghost" : "secondary";
  }

  onMount(() => {
    if (app) return; // the shell follows kd:window and kd:open itself
    const offs: (() => void)[] = [];
    let gone = false;
    void promptsBackend().then((b) => {
      if (gone) return;
      offs.push(
        b.on("kd:window", (w: WindowInfo) => {
          if (w.closing) askQuit(w.working ?? [], true);
        }),
        b.on("kd:open", (e: OpenEvent) => {
          routeOpen(e).catch((err) => toast({ level: "error", title: "Could not open it", body: err instanceof Error ? err.message : String(err) }));
        }),
      );
    });
    return () => {
      gone = true;
      offs.forEach((f) => f());
    };
  });
</script>

{#if shellTop}
  {#key shellTop.id}
    <ConfirmDialog
      id={shellTop.id}
      title={shellTop.title}
      body={shellTop.body}
      buttons={shellTop.buttons.map((b) => ({ value: b.id, label: b.label, style: style(b.variant) }))}
      onanswer={(v) => shellTop.answer(v)}
      oncancel={() => shellTop.answer(shellTop.cancel ?? "")}
      focus={shellTop.cancel}
    />
  {/key}
{:else if top}
  {#key top.id}
    {#if top.kind === "confirm"}
      <ConfirmDialog id={top.id} title={top.title} body={top.body} buttons={top.buttons} onanswer={(v) => answerDialog(top.id, v)} oncancel={() => closeDialog(top.id)} focus={top.cancel} />
    {:else if top.kind === "quit"}
      <QuitDialog id={top.id} working={top.working} closing={top.closing} onclose={() => closeDialog(top.id)} />
    {:else if top.kind === "background"}
      {#await import("./dialogs/BackgroundTaskDialog.svelte") then m}
        <m.default id={top.id} folder={top.folder} mode={top.mode} task={top.task} onclose={() => closeDialog(top.id)} />
      {/await}
    {/if}
  {/key}
{/if}

{#if map && map.kind === "codemap"}
  {#key map.id}
    {#await import("./dialogs/CodeMapDrawer.svelte") then m}
      <m.default id={map.id} session={map.session} focus={map.focus} onclose={() => closeDialog(map.id)} />
    {/await}
  {/key}
{/if}
