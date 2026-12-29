<script lang="ts">
  // Your message (design spec 7): a bubble on the right, inline `code`,
  // kept-out secrets and paste tokens as chips, a long message folded (8
  // lines, "… N more lines", the last 2), its attachments and notes under
  // it, and on hover Rewind to here, Fork from here and Copy: the rewind
  // and fork dialogs start on this message (a rewind goes straight to what
  // goes back), as the sessions view's own buttons do. A message the
  // engine took out of the conversation (a refused reply) is drawn dimmed.
  import { Button, Icon } from "../../lib/ui";
  import { Toasts } from "../panel/lib/host.svelte";
  import type { BlobRef, Item } from "../../lib/contract";
  import { getApp } from "../shell/app.svelte";
  import { messageParts as parts, pasteTokens, withoutAttached, type MessagePart } from "./text";

  let {
    item,
    session,
    side = false,
  }: {
    item: Item<"user_message">;
    session: string;
    /** A side question (/btw): not in the conversation, so nothing to rewind or fork to. */
    side?: boolean;
  } = $props();
  const app = getApp();
  const f = $derived(item.fields);
  // the @path of a file the window handed over is the engine's, for the
  // model: the file's chip under the bubble says it
  const text = $derived(withoutAttached(f.text ?? "", (f.attachments ?? []).map((a) => a.name ?? "").filter(Boolean)));
  const lines = $derived(text.split("\n"));
  let full = $state(false);
  const folded = $derived(!full && lines.length > 12);
  const head = $derived(folded ? lines.slice(0, 8).join("\n") : text);
  const tail = $derived(folded ? lines.slice(-2).join("\n") : "");
  const secret = $derived(/\$KYRO_SECRET_\d+/.test(text));
  // a paste shows once: as its chip in the bubble, where its token is
  const pastes = $derived((f.pastes ?? []).slice(pasteTokens(text)));
  const note = $derived(
    f.private ? "· not shown to Kyro" : f.shell ? "· a command" : f.note ? f.note.replace(/^·?\s*/, "· ").replace("Kyro reads it at its next step", "at its next step") : "",
  );

  function chip(b: BlobRef): string {
    const name = b.name ?? "file";
    if (/\.(png|jpe?g|gif|webp)$/i.test(name)) return `${name} · picture`;
    return b.lines ? `${name} · ${b.lines} lines` : name;
  }

  const s = $derived(app.sessions.get(session));
  // Rewind to here or Fork from here, open
  let asking = $state<"rewind" | "fork" | undefined>();
  const toasts = new Toasts();
  // a message that runs a command starts with it as a code chip ("/plan
  // dark mode for the settings page", Plan board), when it is one of the
  // session's commands
  const lead = $derived.by(() => {
    if (f.shell || f.private) return "";
    const m = /^\/([\w-]+)(?=\s|$)/.exec(text);
    if (!m) return "";
    const cmds = s?.t.state.commands;
    if (cmds?.length && !cmds.some((c) => c.name === m[1] || c.aliases?.includes(m[1]))) return "";
    return m[0];
  });
  // the engine's own words under the message ("1 password kept out of the
  // chat as $KYRO_SECRET_1: …"), from its notice after it (which the
  // conversation leaves out, so it is said once)
  const keptLine = $derived.by(() => {
    if (!secret || !s) return "";
    const items = s.t.items;
    for (let i = items.findIndex((x) => x.id === item.id) + 1; i > 0 && i < items.length; i++) {
      const it = items[i];
      if (it.kind === "user_message") break;
      if (it.kind === "notice" && (it.fields as { tag?: string }).tag === "secrets") return String((it.fields as { text?: string }).text ?? "");
    }
    return "";
  });

  // the engine took this message out of the conversation (a refused reply):
  // its notice after it says so, and the model no longer has it
  const takenOut = $derived.by(() => {
    if (!s) return false;
    const items = s.t.items;
    for (let i = items.findIndex((x) => x.id === item.id) + 1; i > 0 && i < items.length; i++) {
      const it = items[i];
      if (it.kind === "user_message") break;
      if (it.kind === "notice" && /^Your message was taken out of the conversation\b/.test(String((it.fields as { text?: string }).text ?? ""))) return true;
    }
    return false;
  });
</script>

{#snippet piece(p: MessagePart)}{#if p.code}<code>{p.t}</code>{:else if p.secret}<code class="secret">{p.t}</code>{:else if p.paste}<span class="paste"><Icon name="text" size={12} />{p.t}</span>{:else if p.at && !(f.shell || f.private)}<code class="at">{p.t}</code>{:else}{p.t}{/if}{/snippet}

<div class={["user", { out: takenOut }]} data-kind="user_message">
  {#if text || !(f.attachments?.length || f.pastes?.length)}
    <div class={["bubble", { shell: f.shell || f.private }]}>
      {#if f.shell || f.private}<span class="bang">{f.private ? "!!" : "!"}</span>{/if}
      {#if lead}<code>{lead}</code>{/if}{#each parts(head.slice(lead.length)) as p, i (i)}{@render piece(p)}{/each}
      {#if folded}
        <button type="button" class="more" onclick={() => (full = true)}>… {lines.length - 10} more lines</button>
        {#each parts(tail) as p, i (i)}{@render piece(p)}{/each}
      {/if}
    </div>
  {/if}
  {#if f.attachments?.length || pastes.length || note || takenOut}
    <div class="under">
      {#each f.attachments ?? [] as a (a.blob)}<span class="att"><Icon name={/\.(png|jpe?g|gif|webp)$/i.test(a.name ?? "") ? "image" : "file"} size={12} />{chip(a)}</span>{/each}
      {#each pastes as p (p.blob)}<span class="att"><Icon name="text" size={12} />{p.name ?? "Pasted text"}{p.lines ? ` · ${p.lines.toLocaleString()} lines` : ""}</span>{/each}
      {#if note}<span>{note}</span>{/if}
      {#if takenOut}<span>· taken out, not sent again</span>{/if}
    </div>
  {/if}
  {#if secret}
    <div class="kept"><Icon name="lock" size={12} />{keptLine || "A password is kept out of the chat: the commands that need it get it, the model never sees it, and Kyro forgets it when you close this session."}</div>
  {/if}
  {#if s && s.info.state !== "ended"}
    <!-- in the gap under the message, shown on hover or focus: never over the reply below -->
    <div class="acts">
      {#if !takenOut && !side}
        <Button variant="ghost" size="sm" icon="rewind" iconSize={12} onclick={() => (asking = "rewind")}>Rewind to here</Button>
        <Button variant="ghost" size="sm" icon="fork" iconSize={12} onclick={() => (asking = "fork")}>Fork from here</Button>
      {/if}
      <Button variant="ghost" size="sm" icon="copy" iconSize={12} onclick={() => app.copy(text)}>Copy</Button>
    </div>
  {/if}
  {#if asking && s}
    <!-- the sessions view's own dialog, loaded when first asked for -->
    {#await import("../panel/sessions/RewindDialog.svelte") then m}
      <m.default session={s} kind={asking} message={f.text ?? text} turn={f.turn} {toasts} onclose={() => (asking = undefined)} />
    {/await}
  {/if}
</div>

<style>
  .user {
    display: flex;
    flex-direction: column;
    align-items: flex-end;
    gap: 6px;
    position: relative;
  }
  .bubble {
    max-width: 85%;
    background: var(--user);
    border: 1px solid var(--user-line);
    border-radius: 14px 14px 4px 14px;
    padding: 10px 14px;
    font: 400 var(--conv-size) / var(--conv-line) var(--font);
    color: var(--text);
    white-space: pre-wrap;
    overflow-wrap: anywhere;
  }
  .bubble.shell {
    font-family: var(--mono);
    font-size: 13px;
  }
  .bang {
    color: var(--ok-text);
    font-weight: 600;
    margin-right: 6px;
  }
  code {
    font: 400 12.5px var(--mono);
    padding: 1px 5px;
    border-radius: var(--r-chip);
    background: var(--code-bg);
    color: var(--cyan-text);
  }
  .secret {
    border: 1px solid var(--code-line);
  }
  /* the paste chip (design spec 4 Chips: paste) */
  .paste {
    display: inline-flex;
    align-items: center;
    gap: 5px;
    height: 20px;
    padding: 0 7px;
    border-radius: 6px;
    border: 1px solid var(--user-line);
    background: var(--code-bg);
    color: var(--cyan-text);
    font: 400 12px/18px var(--mono);
    white-space: nowrap;
    vertical-align: 1px;
  }
  .out .bubble {
    opacity: 0.55;
  }
  /* a file mention, the chip-styled token the box drew */
  .at {
    box-shadow: 0 0 0 1px var(--code-line);
  }
  .more {
    display: block;
    margin: 4px 0;
    border: 0;
    background: transparent;
    padding: 0;
    color: var(--text-3);
    font: 500 12.5px var(--font);
  }
  .more:hover {
    color: var(--text);
  }
  .under {
    display: flex;
    flex-wrap: wrap;
    justify-content: flex-end;
    gap: 4px 12px;
    font: 400 12px/16px var(--font);
    color: var(--text-3);
  }
  .att {
    display: inline-flex;
    align-items: center;
    gap: 5px;
    font-family: var(--mono);
  }
  .kept {
    display: flex;
    gap: 6px;
    align-items: flex-start;
    max-width: 85%;
    font: 400 12.5px/18px var(--font);
    color: var(--text-2);
  }
  /* Under the message, in the 16 px gap before the next item: it takes no
     room of its own (the rhythm stays 16 between items) and, as tall as
     that gap, it never covers the reply below. Shown on hover or focus. */
  .acts {
    display: flex;
    gap: 2px;
    position: absolute;
    top: 100%;
    right: 0;
    height: 18px;
    z-index: 1;
    opacity: 0;
    visibility: hidden;
    transition:
      opacity 120ms,
      visibility 0s 120ms;
  }
  .user:hover .acts,
  .user:focus-within .acts {
    opacity: 1;
    visibility: visible;
    transition: opacity 120ms;
  }
  .acts :global(button) {
    height: 18px;
    padding: 0 6px;
    font-size: 12px;
    line-height: 18px;
  }
</style>
