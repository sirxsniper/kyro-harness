<script lang="ts">
  // The command palette's content (design spec 8b). With nothing typed,
  // every command in two columns (Work, Your commands, Skills, Session |
  // Project, Settings) with its description, key or source tag. Typing
  // filters to one column of matches, and sessions, settings rows and
  // project files match too, each under its own header. ↑↓ choose, Enter
  // runs, Tab completes (the command and a space, for its arguments), Esc
  // closes. While Kyro works, the commands that wait are greyed.
  import { onMount } from "svelte";
  import type { Conversation } from "../../../lib/contract";
  import Icon from "../../../lib/ui/Icon.svelte";
  import Kbd from "../../../lib/ui/Kbd.svelte";
  import { runCommand } from "../actions.svelte";
  import { matchCommands, mergeCommands, parseSlash, findCommand, type Cmd, type Match } from "../commands";
  import { draftOf, focusBox } from "../draft.svelte";
  import { host } from "../host.svelte";
  import { fuzzy, splitPath } from "../text";
  import { searchIndex } from "../../settings/sections";
  import { findSettings } from "./settings";

  let { text = "", onclose }: { text?: string; onclose: () => void } = $props();

  type Entry =
    | { kind: "cmd"; m: Match; head?: string; more?: string }
    | { kind: "choice"; cmd: Cmd; value: string }
    | { kind: "session"; c: Conversation; head?: string }
    | { kind: "setting"; key: string; label: string; value: string; section: string; head?: string }
    | { kind: "file"; path: string; hits: number[]; head?: string };

  // svelte-ignore state_referenced_locally (the text it opens with)
  let q = $state(text);
  let input = $state<HTMLInputElement>();
  let sel = $state(0);
  let list = $state<HTMLElement>();
  let problem = $state("");

  const session = $derived(host.session);
  const st = $derived(session?.t.state);
  const working = $derived(st?.status?.state === "working");
  const commands = $derived(mergeCommands(st?.commands));

  let conversations = $state<Conversation[]>([]);
  let settings = $state<{ key: string; label: string; value: string; section: string }[]>([]);
  let files = $state<{ path: string; hits: number[] }[]>([]);

  onMount(() => {
    input?.focus();
    const folder = session?.info.folder;
    if (folder) void host.backend.conversations(folder).then((c) => (conversations = c)).catch(() => {});
    if (session) {
      void session
        .send({ type: "desktop.settings" })
        .then((ack) => {
          const groups = (ack.result as { groups?: { name: string; rows: { key: string; label: string; value: string; desktop?: string }[] }[] } | undefined)?.groups ?? [];
          settings = groups.flatMap((g) => g.rows.filter((r) => r.desktop !== "hidden").map((r) => ({ ...r, section: sectionOf(g.name, r.key) })));
        })
        .catch(() => {});
    }
  });

  const typed = $derived(q.trim());
  const word = $derived(typed.replace(/^\//, ""));
  const slash = $derived(parseSlash(typed.startsWith("/") ? typed : "/" + typed));
  // "/diff " (Tab completed it): its arguments show before one is typed
  const withArgs = $derived(!!slash && /\s/.test(q.trimStart().replace(/^\//, "")));

  // project files, for what is typed (not a command with arguments)
  let n = 0;
  $effect(() => {
    const w = word;
    const mine = ++n;
    if (!session || w.length < 2 || withArgs || typed.startsWith("/")) {
      files = [];
      return;
    }
    const t = setTimeout(async () => {
      try {
        const got = await host.backend.complete(session.id, "file", w);
        if (mine === n)
          files = got
            .map((c) => ({ path: c.value, f: fuzzy(c.value, w) }))
            .filter((x) => x.f)
            .slice(0, 5)
            .map((x) => ({ path: x.path, hits: x.f!.hits }));
      } catch {
        files = [];
      }
    }, 80);
    return () => clearTimeout(t);
  });

  // the Settings window's section for a /settings row
  function sectionOf(group: string, key: string): string {
    if (key === "mcp" || key === "hooks" || key === "plugins") return "extensions";
    if (key === "skills" || key === "otherskills") return "skills";
    if (key === "memory" || key === "memoryauto" || key === "memorynotes" || group === "Memory") return "memory";
    if (key === "motion" || key === "thinking") return "appearance";
    if (key === "alerts") return "alerts";
    return { Model: "models", Behaviour: "behaviour", Connections: "models", Safety: "safety", Screen: "appearance" }[group] ?? "models";
  }

  const leftGroups = ["Work", "Your commands", "Skills", "Session"];
  const rightGroups = ["Project", "Settings"];

  /** The two columns with nothing typed; one column of matches else. */
  const columns = $derived.by((): Entry[][] => {
    if (!typed) {
      const all = matchCommands(commands, "");
      const col = (groups: string[]) => {
        const out: Entry[] = [];
        for (const g of groups) {
          let rows = all.filter((m) => m.cmd.group === g);
          // a few skills, then the line that finds the rest, under them
          const cut = g === "Skills" && rows.length > 2;
          if (cut) rows = rows.slice(0, 2);
          rows.forEach((m, i) => {
            out.push({ kind: "cmd", m, head: i === 0 ? g : undefined, more: cut && i === rows.length - 1 ? "Type /sk to see all skills" : undefined });
            if (m.cmd.name === "goal" && m.cmd.choices) for (const v of m.cmd.choices) out.push({ kind: "choice", cmd: m.cmd, value: v });
          });
        }
        return out;
      };
      return [col(leftGroups), col(rightGroups)];
    }
    const out: Entry[] = [];
    if (withArgs && slash) {
      const c = findCommand(commands, slash.name);
      if (c) {
        out.push({ kind: "cmd", m: { cmd: c, rank: 0 }, head: "Command" });
        for (const v of (c.choices ?? []).filter((v) => v.startsWith(slash.args.toLowerCase()) && v !== slash.args.toLowerCase())) out.push({ kind: "choice", cmd: c, value: v });
      }
      return [out];
    }
    const name = slash?.name ?? word.toLowerCase();
    matchCommands(commands, name).forEach((m, i) => out.push({ kind: "cmd", m, head: i === 0 ? "Commands" : undefined }));
    if (!typed.startsWith("/")) {
      const w = word.toLowerCase();
      conversations
        .filter((c) => c.title.toLowerCase().includes(w))
        .slice(0, 5)
        .forEach((c, i) => out.push({ kind: "session", c, head: i === 0 ? "Sessions" : undefined }));
      // Kyro's settings rows and the window's own (theme, text size, keys …)
      findSettings(w, settings, searchIndex).forEach((s, i) => out.push({ kind: "setting", ...s, head: i === 0 ? "Settings" : undefined }));
      files.forEach((f, i) => out.push({ kind: "file", ...f, head: i === 0 ? "Files" : undefined }));
    }
    return [out];
  });
  const flat = $derived(columns.flat());
  const chosen = $derived(flat[sel]);

  $effect(() => {
    void typed;
    sel = 0;
  });
  $effect(() => {
    void sel;
    list?.querySelector('[aria-selected="true"]')?.scrollIntoView({ block: "nearest" });
  });

  const usage = $derived.by(() => {
    const e = chosen;
    // nothing matches: the list says so, once
    if (!e) return "";
    if (e.kind === "cmd") return e.m.cmd.usage ?? "/" + e.m.cmd.name;
    if (e.kind === "choice") return `/${e.cmd.name} ${e.value}`;
    if (e.kind === "session") return `Open “${e.c.title}”`;
    if (e.kind === "setting") return `Settings › ${e.label}${e.value ? " · " + e.value : ""}`;
    return `Attach @${e.path} to your message`;
  });

  function off(cmd: Cmd): string | undefined {
    if (!session && cmd.how !== "view" && cmd.how !== "quit" && !cmd.settings) return "Open a session first";
    if (working && cmd.waits) return "Kyro is working; stop it first (Esc)";
    return undefined;
  }

  async function run(e: Entry | undefined, complete = false) {
    if (!e) return;
    problem = "";
    if (e.kind === "cmd" || e.kind === "choice") {
      const cmd = e.kind === "cmd" ? e.m.cmd : e.cmd;
      const args = e.kind === "choice" ? e.value : withArgs && slash ? slash.args : "";
      if (complete || (cmd.needsArgs && !args)) {
        q = `/${cmd.name} `;
        input?.focus();
        return;
      }
      const why = off(cmd);
      if (why) {
        problem = why;
        return;
      }
      onclose();
      if (session) await runCommand(session, cmd, args);
      else if (cmd.how === "view") host.open(cmd.view as never, args);
      else if (cmd.settings) host.open("settings", cmd.settings);
      else if (cmd.how === "quit") void host.quit();
      return;
    }
    if (complete) return;
    onclose();
    if (e.kind === "session" && session) {
      host.openConversation(session.info.folder, e.c.path, e.c.session);
    } else if (e.kind === "setting") {
      host.open("settings", e.section);
    } else if (e.kind === "file" && session) {
      const d = draftOf(session.id);
      d.add({ kind: "mention", path: e.path, name: e.path.split(/[\\/]/).pop() || e.path });
      focusBox.n += 1;
    }
  }

  function key(e: KeyboardEvent) {
    if (e.key === "ArrowDown" || e.key === "ArrowUp") {
      e.preventDefault();
      if (flat.length) sel = (sel + (e.key === "ArrowDown" ? 1 : -1) + flat.length) % flat.length;
    } else if (e.key === "Enter") {
      e.preventDefault();
      void run(chosen);
    } else if (e.key === "Tab" && !e.shiftKey) {
      e.preventDefault();
      void run(chosen, true);
    }
  }

  function idx(e: Entry): number {
    return flat.indexOf(e);
  }
</script>

<label class="inrow">
  <Icon name="command" size={18} />
  <span class="sr-only">Command</span>
  <input
    bind:this={input}
    bind:value={q}
    placeholder="Type a command, or search sessions and settings"
    spellcheck="false"
    role="combobox"
    aria-expanded="true"
    aria-controls="kdc-palette-list"
    aria-activedescendant={chosen ? `kdc-pal-${sel}` : undefined}
    onkeydown={key} />
  <Kbd keys="Escape" />
</label>

<div class={["list", { two: !typed }]} role="listbox" id="kdc-palette-list" aria-label="Commands" bind:this={list}>
  {#each columns as col, ci (ci)}
    <!-- the names' column fits the column's longest command name, 150px at
         least, the same for every group in it ("/skill:create-command" whole) -->
    <div class="col" style:--kdc-name-w="{col.reduce((n, e) => (e.kind === 'cmd' ? Math.max(n, e.m.cmd.name.length + 1) : n), 0)}ch">
      {#each col as e (e.kind + (e.kind === "cmd" ? e.m.cmd.name : e.kind === "choice" ? e.cmd.name + e.value : e.kind === "session" ? e.c.path : e.kind === "setting" ? e.key : e.path))}
        {const i = $derived(idx(e))}
        {#if "head" in e && e.head}<h3>{e.head}</h3>{/if}
        {#if e.kind === "cmd"}
          {const why = $derived(off(e.m.cmd))}
          <!-- svelte-ignore a11y_click_events_have_key_events (the field's keys drive the list) -->
          <div
            role="option"
            id="kdc-pal-{i}"
            tabindex="-1"
            aria-selected={i === sel}
            aria-disabled={why ? "true" : undefined}
            class={["row", { on: i === sel, off: why }]}
            title={e.m.cmd.description}
            onmousedown={(ev) => ev.preventDefault()}
            onclick={() => run(e)}
            onmousemove={() => (sel = i)}>
            <Icon name={e.m.cmd.icon} size={16} class={e.m.cmd.name === "ultracode" ? "ultra" : ""} />
            <span class="name">/{e.m.cmd.name}</span>
            <span class="desc">{why ?? (e.m.alias ? `${e.m.alias}: ${e.m.cmd.description}` : e.m.cmd.description)}</span>
            {#if e.m.cmd.tag}<span class="tag">{e.m.cmd.tag}</span>{/if}
            {#if e.m.cmd.key}<Kbd keys={e.m.cmd.key.replace(/ /g, "+").replace("Esc+Esc", "Escape Escape")} />{/if}
          </div>
          {#if e.more}<p class="more"><Icon name="search" size={16} />{e.more}</p>{/if}
        {:else if e.kind === "choice"}
          <!-- svelte-ignore a11y_click_events_have_key_events (the field's keys drive the list) -->
          <div
            role="option"
            id="kdc-pal-{i}"
            tabindex="-1"
            aria-selected={i === sel}
            class={["sub", { on: i === sel }]}
            onmousedown={(ev) => ev.preventDefault()}
            onclick={() => run(e)}
            onmousemove={() => (sel = i)}>
            /{e.cmd.name} {e.value}
          </div>
        {:else if e.kind === "session"}
          <!-- svelte-ignore a11y_click_events_have_key_events (the field's keys drive the list) -->
          <div role="option" id="kdc-pal-{i}" tabindex="-1" aria-selected={i === sel} class={["row", { on: i === sel }]} onmousedown={(ev) => ev.preventDefault()} onclick={() => run(e)} onmousemove={() => (sel = i)}>
            <Icon name="history" size={16} /><span class="title">{e.c.title}</span><span class="tag plain">{e.c.turns} turns{e.c.session ? " · open" : ""}</span>
          </div>
        {:else if e.kind === "setting"}
          <!-- svelte-ignore a11y_click_events_have_key_events (the field's keys drive the list) -->
          <div role="option" id="kdc-pal-{i}" tabindex="-1" aria-selected={i === sel} class={["row", { on: i === sel }]} onmousedown={(ev) => ev.preventDefault()} onclick={() => run(e)} onmousemove={() => (sel = i)}>
            <Icon name="settings" size={16} /><span class="title">{e.label}</span><span class="desc">{e.value}</span>
          </div>
        {:else}
          {const p = $derived(splitPath(e.path, e.hits))}
          <!-- svelte-ignore a11y_click_events_have_key_events (the field's keys drive the list) -->
          <div role="option" id="kdc-pal-{i}" tabindex="-1" aria-selected={i === sel} class={["row", { on: i === sel }]} onmousedown={(ev) => ev.preventDefault()} onclick={() => run(e)} onmousemove={() => (sel = i)}>
            <Icon name="file" size={16} /><span class="title mono">{#each p.name as s, j (j)}<span class={{ hit: s.hit }}>{s.t}</span>{/each}</span><span class="desc mono">{p.dir}</span>
          </div>
        {/if}
      {/each}
    </div>
  {/each}
  {#if !flat.length}
    <p class="none">No command named /{word.split(/\s/)[0]}.</p>
  {/if}
  {#if !typed}
    <aside class="tips">
      <h3>Typing finds more</h3>
      <p>Sessions, settings rows and project files match too, each under its own header.</p>
      <p>Names from other tools work: clear, config, status, history, keys, rc, find, rename.</p>
      <p>Typed with / in an empty message box, the same list opens above it.</p>
    </aside>
  {/if}
</div>

<div class="foot">
  {#if problem}<div class="usage problem" role="alert">{problem}</div>{:else if usage}<div class="usage">{usage}</div>{/if}
  <div class="keys"><span>↑↓ choose · Enter runs · Tab completes · Esc closes</span><button type="button" class="help" onclick={() => (onclose(), host.open("help"))}>Help <Kbd keys="Ctrl+/" /></button></div>
</div>

<style>
  .inrow {
    height: 56px;
    flex: none;
    display: flex;
    align-items: center;
    gap: 12px;
    padding: 0 16px 0 18px;
    border-bottom: 1px solid var(--line);
    color: var(--text-2);
  }
  .inrow input {
    flex: 1;
    min-width: 0;
    border: 0;
    outline: 0;
    background: transparent;
    color: var(--text);
    font: 400 16px/24px var(--font);
  }
  .list {
    flex: 1;
    min-height: 0;
    overflow-y: auto;
    padding: 8px 16px;
    display: grid;
    gap: 8px 24px;
    align-items: start;
  }
  .list.two {
    grid-template-columns: repeat(auto-fit, minmax(min(460px, 100%), 1fr));
  }
  /* a column of rows; a command's choices (/goal status …) flow on one line */
  .col {
    display: flex;
    flex-wrap: wrap;
    align-content: flex-start;
    column-gap: 6px;
    min-width: 0;
  }
  .col > :not(.sub) {
    flex: 1 0 100%;
    min-width: 0;
  }
  h3 {
    padding: 10px 10px 4px;
    font: 600 11px/14px var(--font);
    letter-spacing: 0.06em;
    text-transform: uppercase;
    color: var(--text-3);
  }
  .row {
    display: flex;
    align-items: center;
    gap: 10px;
    height: 30px;
    flex: none;
    padding: 0 10px;
    border-radius: var(--r-btn);
    color: var(--text);
    font: 400 13px/1 var(--font);
    cursor: pointer;
  }
  .row > :global(svg) {
    color: var(--text-2);
  }
  .row > :global(svg.ultra) {
    color: var(--purple);
  }
  .row.on {
    background: var(--selection);
  }
  .row.on > :global(svg) {
    color: var(--cyan);
  }
  .row.off {
    opacity: 0.55;
  }
  .name {
    width: clamp(150px, var(--kdc-name-w, 0px), 45%);
    flex: none;
    font: 600 13px/1 var(--mono);
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .title {
    flex: 0 1 auto;
    min-width: 0;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .mono {
    font-family: var(--mono);
    font-size: 12.5px;
  }
  .hit {
    color: var(--cyan-text);
  }
  .desc {
    flex: 1;
    min-width: 0;
    color: var(--text-2);
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .tag {
    height: 18px;
    padding: 0 6px;
    border-radius: var(--r-chip);
    border: 1px solid var(--line);
    color: var(--text-3);
    font: 400 11px/16px var(--font);
    white-space: nowrap;
  }
  .tag.plain {
    margin-left: auto;
    border: 0;
  }
  .sub {
    height: 28px;
    margin: 2px 0 4px;
    padding: 0 10px;
    border-radius: 7px;
    border: 1px solid var(--line-soft);
    color: var(--text-2);
    font: 400 12px/26px var(--mono);
    white-space: nowrap;
    cursor: pointer;
  }
  :not(.sub) + .sub {
    margin-left: 36px;
  }
  .sub.on {
    background: var(--selection);
    color: var(--text);
  }
  /* the row that finds the rest of the skills (the Palette board) */
  .more {
    height: 30px;
    display: flex;
    align-items: center;
    gap: 10px;
    padding: 0 10px;
    font: 400 12.5px/1 var(--font);
    color: var(--text-3);
  }
  .more > :global(svg) {
    flex: none;
  }
  .none {
    padding: 10px;
    color: var(--text-2);
  }
  .tips {
    grid-column: 2;
    padding: 6px 10px 10px;
    display: flex;
    flex-direction: column;
    gap: 4px;
    font: 400 12.5px/18px var(--font);
    color: var(--text-2);
  }
  .tips h3 {
    padding: 4px 0;
  }
  @media (max-width: 1000px) {
    .tips {
      grid-column: 1;
    }
  }
  .foot {
    flex: none;
    border-top: 1px solid var(--line);
    padding: 8px 18px 0;
  }
  .usage {
    font: 400 12px/18px var(--mono);
    color: var(--text-2);
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .usage.problem {
    color: var(--warn-text);
    font-family: var(--font);
  }
  .keys {
    height: 40px;
    display: flex;
    align-items: center;
    gap: 8px;
    font: 400 12px/16px var(--font);
    color: var(--text-3);
  }
  .help {
    margin-left: auto;
    display: inline-flex;
    align-items: center;
    gap: 6px;
    height: 28px;
    padding: 0 8px;
    border: 0;
    border-radius: var(--r-btn);
    background: transparent;
    color: var(--text-2);
    font: 400 12px/1 var(--font);
  }
  .help:hover {
    background: var(--surface-3);
    color: var(--text);
  }
</style>
