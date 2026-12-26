<script lang="ts">
  // Your message (design spec 7): a bubble on the right, inline `code` and
  // kept-out secrets as chips, a long message folded (8 lines, "… N more
  // lines", the last 2), its attachments and notes under it, and on hover
  // Rewind to here, Fork from here and Copy.
  import { Button, Icon, bytes } from "../../lib/ui";
  import type { BlobRef, Item } from "../../lib/contract";
  import { getApp } from "../shell/app.svelte";

  let { item, session }: { item: Item<"user_message">; session: string } = $props();
  const app = getApp();
  const f = $derived(item.fields);
  const text = $derived(f.text ?? "");
  const lines = $derived(text.split("\n"));
  let full = $state(false);
  const folded = $derived(!full && lines.length > 12);
  const head = $derived(folded ? lines.slice(0, 8).join("\n") : text);
  const tail = $derived(folded ? lines.slice(-2).join("\n") : "");
  const secret = $derived(/\$KYRO_SECRET_\d+/.test(text));
  const note = $derived(
    f.private ? "· not shown to Kyro" : f.shell ? "· a command" : f.note ? f.note.replace(/^·?\s*/, "· ").replace("Kyro reads it at its next step", "at its next step") : "",
  );

  // `code` and $KYRO_SECRET_N as chips; the rest as text.
  function parts(s: string): { t: string; code?: boolean; secret?: boolean }[] {
    const out: { t: string; code?: boolean; secret?: boolean }[] = [];
    const re = /`([^`\n]+)`|(\$KYRO_SECRET_\d+)/g;
    let pos = 0;
    let m: RegExpExecArray | null;
    while ((m = re.exec(s))) {
      if (m.index > pos) out.push({ t: s.slice(pos, m.index) });
      out.push(m[1] !== undefined ? { t: m[1], code: true } : { t: m[2], secret: true });
      pos = m.index + m[0].length;
    }
    if (pos < s.length) out.push({ t: s.slice(pos) });
    return out;
  }

  function chip(b: BlobRef): string {
    const name = b.name ?? "file";
    if (/\.(png|jpe?g|gif|webp)$/i.test(name)) return `${name} · picture`;
    return b.lines ? `${name} · ${b.lines} lines` : name;
  }

  const s = $derived(app.sessions.get(session));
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
</script>

<div class="user" data-kind="user_message">
  <div class={["bubble", { shell: f.shell || f.private }]}>
    {#if f.shell || f.private}<span class="bang">{f.private ? "!!" : "!"}</span>{/if}
    {#if lead}<code>{lead}</code>{/if}{#each parts(head.slice(lead.length)) as p, i (i)}{#if p.code}<code>{p.t}</code>{:else if p.secret}<code class="secret">{p.t}</code>{:else}{p.t}{/if}{/each}
    {#if folded}
      <button type="button" class="more" onclick={() => (full = true)}>… {lines.length - 10} more lines</button>
      {#each parts(tail) as p, i (i)}{#if p.code}<code>{p.t}</code>{:else}{p.t}{/if}{/each}
    {/if}
  </div>
  {#if f.attachments?.length || f.pastes?.length || note}
    <div class="under">
      {#each f.attachments ?? [] as a (a.blob)}<span class="att"><Icon name={/\.(png|jpe?g|gif|webp)$/i.test(a.name ?? "") ? "image" : "file"} size={12} />{chip(a)}</span>{/each}
      {#each f.pastes ?? [] as p (p.blob)}<span class="att"><Icon name="text" size={12} />{p.name ?? "Pasted text"}{p.lines ? ` · ${p.lines.toLocaleString()} lines` : ""}</span>{/each}
      {#if note}<span>{note}</span>{/if}
    </div>
  {/if}
  {#if secret}
    <div class="kept"><Icon name="lock" size={12} />{keptLine || "A password is kept out of the chat: the commands that need it get it, the model never sees it, and Kyro forgets it when you close this session."}</div>
  {/if}
  {#if s && s.info.state !== "ended"}
    <div class="acts">
      <Button variant="ghost" size="sm" icon="rewind" iconSize={12} onclick={() => app.run("rewind", "", s)}>Rewind to here</Button>
      <Button variant="ghost" size="sm" icon="fork" iconSize={12} onclick={() => app.run("fork", "", s)}>Fork from here</Button>
      <Button variant="ghost" size="sm" icon="copy" iconSize={12} onclick={() => app.copy(text)}>Copy</Button>
    </div>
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
  .acts {
    display: flex;
    gap: 2px;
    opacity: 0;
    transition: opacity 120ms;
    position: absolute;
    bottom: -30px;
    right: 0;
    z-index: 1;
  }
  .user:hover .acts,
  .user:focus-within .acts {
    opacity: 1;
  }
  .acts :global(button) {
    font-size: 12px;
    background: var(--bg);
  }
</style>
