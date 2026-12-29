<script lang="ts">
  // Skills (SPEC 7.3): add from a link (one question with what it adds; a
  // collection's pick list), other apps' skills found on this computer
  // (copy them, or use them in place), every skill with its switch grouped
  // by where it is from (imports by bundle: on or off, update, go back,
  // remove, their programs), the prompt's budget, and other apps' skill
  // folders. kyro skill's own code answers (the backend's skill and
  // skillList: no session needed); an open session reloads a change when
  // it is idle, new conversations use it either way.
  import type { SetupAsk, SetupLine, SetupResult, SkillBundle, SkillHarness, SkillList, SkillRequest, SkillRow } from "../../../lib/contract";
  import { giveBack } from "../../prompts/held.svelte";
  import { getApp } from "../../shell/app.svelte";
  import { settings } from "../ctx.svelte";
  import Check from "../ui/Check.svelte";
  import Icon from "../ui/Icon.svelte";
  import Menu, { type MenuItem } from "../ui/Menu.svelte";
  import SetupLines from "../ui/SetupLines.svelte";
  import Toggle from "../ui/Toggle.svelte";
  import { seen } from "../ui/seen";
  import { count } from "../ui/words";
  import { budgetLine, bundleLine, folderLine, groupSkills, noRowsLine, originWord, skillOn, sourceWord, unsharedWords, type AskOptions } from "./skills";

  /** initial: a list read before (a test's), shown until the section reads its own. */
  let { initial }: { initial?: SkillList } = $props();
  const ctx = settings();
  const { engine, backend, setup } = ctx;
  const shell = getApp();
  let visible = $state(false);
  // svelte-ignore state_referenced_locally (the first list only: the section reads its own from then on)
  let list = $state<SkillList | undefined>(initial);
  let error = $state("");
  let out = $state<Record<string, { lines: SetupLine[]; error?: string; loaded?: boolean }>>({});
  /** The row or card an action runs for. */
  let busy = $state("");
  let confirm = $state("");
  /** The engine's own question for the bundle being removed: its words (the folder deleted) and its id. */
  let confirmAsk = $state<SetupAsk | undefined>();
  let source = $state("");
  let project = $state(false);

  const folder = $derived(ctx.folder || undefined);
  const groups = $derived(list ? groupSkills(list) : []);
  const onCount = $derived(list?.skills.filter((s) => s.state !== "off").length ?? 0);
  const offCount = $derived(list?.skills.filter((s) => s.state === "off").length ?? 0);
  const message = (e: unknown) => (e instanceof Error ? e.message : String(e));

  let reading = 0;
  let focusedAt = 0;
  async function load() {
    const n = ++reading;
    const want = folder;
    try {
      const l = await backend.skillList({ folder: want });
      if (n === reading) {
        list = l;
        error = "";
      }
    } catch (e) {
      if (n === reading) error = message(e);
    }
  }

  // Read when it comes near, again when the project changes and when the window gets the focus back (a skill the
  // model installed, a switch turned in Kyro Code), at most once every few seconds of focusing (each read is a run of
  // the core's program).
  $effect(() => {
    if (visible) void [folder, load()];
  });
  $effect(() => {
    if (!visible) return;
    const f = () => {
      // a burst of focus changes (switching windows back and forth) reads once
      if (Date.now() - focusedAt < 3000) return;
      focusedAt = Date.now();
      void load();
    };
    window.addEventListener("focus", f);
    return () => window.removeEventListener("focus", f);
  });
  // the open session's own list says which changes wait for its reload
  $effect(() => {
    if (visible && engine.usable && !engine.ext) void engine.loadExt();
  });
  const waiting = (s: SkillRow) => engine.ext?.skills.find((x) => x.name === s.name && x.after_reload)?.after_reload;

  /** A change saved: the open session loads it when it is idle (new conversations list it either way). */
  async function done(key: string, r: SetupResult) {
    out[key] = { lines: r.lines };
    if (!r.reload || !engine.usable) return;
    if (engine.session?.status?.state === "working") {
      out[key] = { lines: [...r.lines, { level: "info", text: "This session loads it once Kyro finishes this turn." }] };
      later = key;
      return;
    }
    await reloadInto(key, r.lines);
  }
  async function reloadInto(key: string, lines: SetupLine[]) {
    const res = await engine.command("skills", "reload", "", [], { quiet: true, affects: ["ext", "skills"] });
    out[key] = { lines: res.ok ? [...lines.filter((l) => !/once Kyro finishes this turn/.test(l.text)), { level: "ok", text: "Loaded in this session too." }] : lines, loaded: res.ok };
  }
  /** A change made while the session worked: it reloads once the turn is over. */
  let later = $state("");
  $effect(() => {
    const key = later;
    if (!key || !engine.usable || engine.session?.status?.state === "working") return;
    later = "";
    void reloadInto(key, out[key]?.lines ?? []);
  });

  /** Runs a kyro skill request through its questions (each answered with its id), then reads the list again. */
  async function act(key: string, row: string, req: SkillRequest, o: AskOptions & { note?: string } = {}): Promise<SetupResult | undefined> {
    busy = row;
    delete out[key];
    try {
      const r = await setup.skill((a) => backend.skill({ ...req, folder, ...a }), o);
      if (r) await done(key, r);
      return r;
    } catch (e) {
      out[key] = { lines: [], error: message(e) };
      return undefined;
    } finally {
      busy = "";
      void load();
    }
  }

  // ---- add from a link
  async function add(e: SubmitEvent) {
    e.preventDefault();
    const src = source.trim();
    if (!src) return;
    const r = await act("add", "add", { action: "add", source: src, project: project && !!folder });
    // installed: the field empties, unless another link was typed meanwhile
    if (r?.done && source.trim() === src) source = "";
  }
  async function pickFolder() {
    const dir = await backend.pickFolder({ title: "A folder of skills" }).catch(() => "");
    if (dir) source = dir;
  }

  // ---- found on this computer
  /** The window's own pick list of another app's skills (each with its line), answered with the rows ticked. */
  function pickFrom(h: SkillHarness): Promise<number[] | undefined> {
    return new Promise((resolve) => {
      setup.current = {
        ask: {
          title: `Import from ${h.title}`,
          detail: `From ${h.folders.join(", ") || h.title}\nInto Kyro's own folder (yours, every project). The ones you tick are copied at once; a skill adds instructions only, and nothing in it runs by itself.`,
          options: ["Import", "Cancel"],
          multi: true,
          items: h.skills.map((label, i) => ({ label, detail: h.descriptions?.[i] ?? "", on: false })),
        },
        lines: [],
        answer: () => {
          setup.current = undefined;
          resolve(undefined);
        },
        pick: (rows) => {
          setup.current = undefined;
          resolve(rows);
        },
      };
    });
  }
  /** Another app's skills: one is asked about with what it adds; several, the pick list is the question (they add
   * instructions only), each import's own "Install it?" answered by it and its preview kept with the result. Anything
   * more (a name clash, programs) is still asked. */
  async function importFrom(h: SkillHarness) {
    if (h.skills.length <= 1) {
      await act("found", "found:" + h.id, { action: "add", source: `${h.id}:${h.skills[0]}` });
      return;
    }
    const names = ((await pickFrom(h)) ?? []).map((i) => h.skills[i]);
    const all: SetupLine[] = [];
    for (const [i, name] of names.entries()) {
      const r = await act("found", "found:" + h.id, { action: "add", source: `${h.id}:${name}` }, {
        note: `${name}: ${i + 1} of ${names.length}`,
        auto: (q) => (q.options.length === 2 && /^install/i.test(q.options[0]) && /^install it\?$/i.test(q.title) ? 0 : undefined),
        keepAuto: true,
      });
      // what each said (its preview kept under "Show what it wrote"), one after another
      all.push(...(out.found?.lines ?? []));
      if (!r) break;
    }
    if (names.length) out.found = { ...out.found, lines: all };
  }

  // ---- your skills
  const bundleKey = (b: SkillBundle) => "b:" + b.name + b.scope;
  /** The copy a bundle's request acts on: its row's (Kyro Desktop's own, Kyro Code's shared one, the project's). */
  const scopeOf = (b: SkillBundle): SkillRequest["scope"] => (b.scope === "user" || b.scope === "shared" || b.scope === "project" ? b.scope : "");
  const of = (b: SkillBundle) => ({ name: b.name, scope: scopeOf(b), project: b.scope === "project" });
  function bundleMenu(b: SkillBundle): MenuItem[] {
    const items: MenuItem[] = [];
    if (b.from) items.push({ label: "Copy where it is from", icon: "copy", onselect: () => void backend.clipboardWrite(b.from) });
    if (b.format) items.push({ label: "Go back one version…", desc: "the one before its last update", icon: "refresh", onselect: () => void act("list", bundleKey(b), { action: "rollback", ...of(b) }) });
    items.push({ label: "Remove…", icon: "trash", danger: true, sep: items.length > 0, onselect: () => void askRemove(b) });
    return items;
  }
  /** Remove…: the inline confirm says what the engine would delete (its own question, read first), and for a bundle
   * shared with Kyro Code that Kyro Code loses it too. A Kyro plugin (added in Extensions) is removed as Extensions does. */
  async function askRemove(b: SkillBundle) {
    const key = bundleKey(b);
    confirm = key;
    confirmAsk = undefined;
    if (!b.format) return;
    try {
      const r = await backend.skill({ action: "remove", ...of(b), folder });
      if (confirm === key) confirmAsk = r.ask;
    } catch (e) {
      if (confirm === key) confirm = "";
      out.list = { lines: [], error: message(e) };
    }
  }
  function remove(b: SkillBundle) {
    const q = confirmAsk;
    confirm = "";
    confirmAsk = undefined;
    if (!b.format) {
      void removePlugin(b);
      return;
    }
    // the inline confirm was the question: the engine's own, the one shown, is answered so; one it asks besides (a
    // skill of a bigger bundle) is asked
    void act("list", bundleKey(b), { action: "remove", ...of(b) }, { auto: (a) => (q?.id && a.id === q.id ? 0 : undefined) });
  }
  async function removePlugin(b: SkillBundle) {
    busy = bundleKey(b);
    delete out.list;
    try {
      const r = await backend.plugin({ action: "remove", name: b.name, folder, project: b.scope === "project", yes: true });
      await done("list", r);
    } catch (e) {
      out.list = { lines: [], error: message(e) };
    } finally {
      busy = "";
      void load();
    }
  }
  function useNow(name: string) {
    const id = engine.session?.info.id;
    if (!id) return;
    giveBack(id, "/skill:" + name + " ");
    shell?.back();
  }
</script>

{#snippet skillRow(s: SkillRow, b?: SkillBundle)}
  {const off = $derived(b?.state === "off")}
  {const later = $derived(waiting(s))}
  <div class={["sk", { inner: !!b }]}>
    <Icon name="sparkle" />
    <div class="sk-main">
      <span class="sk-head">
        <span class="sk-name mono" title={s.name}>{s.name}</span>
        {#if !b}<span class={["chip", "src-" + (s.source === "built-in" ? "built" : s.source === "user" ? "yours" : s.source === "project" ? "project" : s.source.startsWith("plugin") ? "plugin" : "other")]}>{sourceWord(s)}</span>{/if}
        {#if b && originWord(s.origin) && b.format}<span class="chip">{originWord(s.origin)}</span>{/if}
        {#if s.state === "user-only"}<span class="chip info" title="The model does not start it: /skill:{s.name} does">you start it</span>{/if}
        {#if s.offInCode}<span class="chip warn" title="Kyro Code's own choice; Kyro Desktop keeps its own">off in Kyro Code</span>{/if}
      </span>
      <span class="sk-desc" title={s.description}>{s.description || "No description."}</span>
      {#if later}<span class="row-note quiet"><Icon name="info" size={12} />Turned {later}: applies to new conversations, and here once the session reloads.</span>{/if}
    </div>
    <div class="sk-acts">
      {#if engine.usable && s.state !== "off" && !off}
        <button type="button" class="btn ghost small use" aria-label="Use {s.name} now" onclick={() => useNow(s.name)}>Use now</button>
      {/if}
      <Toggle
        label={s.name}
        checked={!off && skillOn(s)}
        disabled={off || (busy !== "" && busy !== "s:" + s.name)}
        busy={busy === "s:" + s.name}
        onchange={(v) => act("list", "s:" + s.name, { action: v ? "on" : "off", name: s.name })} />
    </div>
  </div>
{/snippet}

<div class="group" {@attach seen(() => (visible = true))}>
  <h3 class="caption">Add from a link</h3>
  <div class="card">
    <form class="addl" aria-label="Add skills from a link" onsubmit={add}>
      <div class="src-row">
        <label class="field-label grow"
          >Link, folder, or claude:/pi:/dsh: and a name<input
            class="input mono"
            bind:value={source}
            placeholder="https://github.com/anthropics/skills/tree/main/skills/pdf"
            spellcheck="false"
            autocomplete="off" /></label>
        <button type="button" class="btn small" onclick={pickFolder}><Icon name="folder" size={14} />Choose a folder…</button>
      </div>
      <div class="add-foot">
        <Check bind:checked={project} disabled={!folder}><span>This project only</span><span class="row-desc">{folder ? "Kept in this project's .kyro/plugins" : "Open a project to keep skills in it"}</span></Check>
        <button type="submit" class="btn primary" disabled={!source.trim() || busy !== ""}>{#if busy === "add"}<Icon name="spinner" spin size={14} />{/if}Add</button>
      </div>
    </form>
    <div class="info-line">
      <Icon name="info" size={14} />
      <span>GitHub and GitLab links, Claude Code plugins and marketplaces, pi packages, DeepSeek Harness skills, .zip files and folders. Kyro shows what it adds and asks once; nothing in it runs at install, and hooks and MCP servers stay off until you turn them on.</span>
    </div>
    {#if out.add}<SetupLines {...out.add} />{/if}
  </div>
</div>

<div class="group" {@attach seen(() => (visible = true))}>
  <div class="caption-row">
    <h3 class="caption">Found on this computer</h3>
    <span class="meta">{list ? count(list.found.length, "app") : ""}</span>
  </div>
  <div class="card">
    {#if !list}
      {#if error}<div class="empty-line">Other apps' skills show once Kyro can read the skills.</div>{:else}<div class="skeleton" aria-busy="true"></div>{/if}
    {:else}
      {#each list.found as h (h.id)}
        <div class="item">
          <span class="item-icon" aria-hidden="true"><Icon name="folder" /></span>
          <div class="item-main">
            <span class="item-name">{h.title}<span class="src">{count(h.count, "skill")}</span></span>
            {#if h.skills.length}<span class="item-sub names" title={h.skills.join(", ")}>{h.skills.slice(0, 6).join(", ")}{h.skills.length > 6 ? ` and ${h.skills.length - 6} more` : ""}</span>{/if}
            {#if h.folders.length}<span class="item-sub mono" title={h.folders.join("\n")}>{h.folders[0]}{h.folders.length > 1 ? ` and ${h.folders.length - 1} more` : ""}</span>{/if}
            {#if h.note}<span class="row-note quiet"><Icon name="info" size={12} />{h.note}</span>{/if}
          </div>
          {#if h.count > 0}
            <div class="item-acts">
              <button type="button" class="btn small" disabled={busy !== ""} aria-label="Import from {h.title}…" onclick={() => importFrom(h)}
                >{#if busy === "found:" + h.id}<Icon name="spinner" spin size={14} />{/if}Import…</button>
              <button type="button" class="btn ghost small" disabled={busy !== ""} aria-label="Use {h.title}'s skills in place" onclick={() => act("found", "found:" + h.id, { action: "link", source: h.id })}>Use in place</button>
            </div>
          {/if}
        </div>
      {:else}
        <div class="empty-line">No other app's skills on this computer (Claude Code, pi, DeepSeek Harness, Codex, the .agents folder).</div>
      {/each}
      <div class="info-line"><Icon name="info" size={14} /><span>Import copies a skill into Kyro's folder. Use in place reads the other app's folder as it is, so it changes when that app changes it.</span></div>
    {/if}
    {#if out.found}<SetupLines {...out.found} />{/if}
  </div>
</div>

<div class="group" {@attach seen(() => (visible = true))}>
  <div class="caption-row">
    <h3 class="caption">Your skills</h3>
    <span class="meta">{list ? `${onCount} on · ${offCount} off` : ""}</span>
  </div>
  <div class="card">
    {#if !list}
      {#if error}
        <div class="empty-line bad" role="alert">Kyro could not list the skills: {error}</div>
        <div class="foot plain"><button type="button" class="btn small" onclick={() => load()}><Icon name="refresh" size={14} />Try again</button></div>
      {:else}
        <div class="skeleton" aria-busy="true"></div>
        <div class="skeleton" aria-busy="true"></div>
      {/if}
    {:else}
      <p class="intro lead-in">The model sees each skill's name and line and reads the whole skill only when a task needs it. Skills are guidance: nothing in one runs by itself. A switch applies to new conversations.</p>
      {#if list.unshared}
        <!-- Settings › Memory's Share with Kyro Code is off: Kyro Code's imports are not used here -->
        <div class="info-line">
          <Icon name="info" size={14} /><span
            >Not shared with Kyro Code (Settings › Memory): Kyro Desktop uses its own memory and skills, and {unsharedWords(list.unshared)} stay with Kyro Code. Turn sharing on
            to use them here.</span>
        </div>
      {/if}
      {#each groups as g (g.key)}
        <div class={["sub-head", "g-" + g.key]}>
          <h4>{g.title}</h4>
          {#if g.key === "imports"}
            <button type="button" class="btn ghost small" disabled={busy !== ""} onclick={() => act("list", "update-all", { action: "update" })}
              >{#if busy === "update-all"}<Icon name="spinner" spin size={14} />{:else}<Icon name="refresh" size={14} />{/if}Check for updates</button>
          {/if}
        </div>
        {#each g.bundles as { bundle: b, rows } (bundleKey(b))}
          <div class="item bundle" data-bundle={b.name}>
            <span class="item-icon" aria-hidden="true"><Icon name="puzzle" /></span>
            <div class="item-main">
              <span class="item-name">{b.name}{#if b.runsPrograms}<span class="chip warn">runs programs</span>{/if}</span>
              <span class={["item-sub", { warnline: b.state === "problem" || b.state === "replaced" }]} title={b.from}>{bundleLine(b)}</span>
              {#if b.runsPrograms && !b.format}
                <span class="item-sub prog">Its hooks and MCP servers run while it is on (a plugin added in <button type="button" class="link" onclick={() => ctx.go("extensions")}>Extensions</button>).</span>
              {:else if b.runsPrograms}
                <span class="item-sub prog">
                  {#if b.programsOn}
                    Programs on ·
                    <button type="button" class="link" disabled={busy !== ""} onclick={() => act("list", bundleKey(b), { action: "programs_off", ...of(b) })}>Turn off</button>
                  {:else}
                    Programs off ·
                    <button type="button" class="link" disabled={busy !== ""} onclick={() => act("list", bundleKey(b), { action: "programs_on", ...of(b) })}>Turn on…</button>
                  {/if}
                </span>
              {/if}
              {#if confirm === bundleKey(b)}
                <span class="item-sub confirm-what" role="note">
                  {#if !b.format}
                    Its folder is deleted (a plugin added in Extensions).
                  {:else if confirmAsk}
                    {confirmAsk.detail}{#if b.scope === "shared"}<strong> Kyro Code loses it too: the two apps share this copy.</strong>{/if}
                  {:else}
                    <Icon name="spinner" spin size={12} />Reading what it deletes…
                  {/if}
                </span>
              {/if}
            </div>
            {#if confirm === bundleKey(b)}
              <div class="item-acts kd-unfold" role="group" aria-label="Remove {b.name}?">
                <span class="ask">{b.scope === "shared" ? `Remove ${b.name} from both apps?` : `Remove ${b.name}?`}</span>
                <button type="button" class="btn danger-solid small" disabled={!!b.format && !confirmAsk} onclick={() => remove(b)}>Remove it</button>
                <button type="button" class="btn small" onclick={() => ((confirm = ""), (confirmAsk = undefined))}>Keep it</button>
              </div>
            {:else}
              <div class="item-acts">
                {#if b.format}
                  <button type="button" class="btn small" disabled={busy !== ""} onclick={() => act("list", bundleKey(b), { action: "update", ...of(b) })}
                    >{#if busy === bundleKey(b)}<Icon name="spinner" spin size={14} />{/if}Update</button>
                {/if}
                <Menu label="More for {b.name}" items={bundleMenu(b)} />
                <Toggle
                  label="{b.name}, the whole bundle"
                  checked={b.state !== "off"}
                  disabled={b.state === "problem" || b.state === "replaced" || busy !== ""}
                  onchange={(v) => act("list", bundleKey(b), { action: v ? "on" : "off", name: b.name, bundle: true, project: b.scope === "project" })} />
              </div>
            {/if}
          </div>
          {#each rows as s (s.name + s.source)}
            {@render skillRow(s, b)}
          {:else}
            <div class="empty-line inner">{noRowsLine(b)}</div>
          {/each}
        {/each}
        {#each g.rows as s (s.name + s.source)}
          {@render skillRow(s)}
        {/each}
      {:else}
        <div class="empty-line">No skills yet. Add one from a link above, or import one from another app on this computer.</div>
      {/each}
      <div class="foot">
        <span class="budget" role="note"><Icon name="info" size={14} />{budgetLine(list.promptBytes, list.promptBudget)}</span>
        <span class="hint">A skill past the budget is listed by its name only. Turning skills off makes room.</span>
      </div>
    {/if}
    {#if out.list}<SetupLines {...out.list} />{/if}
  </div>
</div>

<div class="group" {@attach seen(() => (visible = true))}>
  <div class="caption-row">
    <h3 class="caption">Other apps' skill folders</h3>
    <span class="meta">{list ? count(list.folders.length, "folder") : ""}</span>
  </div>
  <div class="card">
    {#if !list}
      {#if error}<div class="empty-line">The folders show once Kyro can read the skills.</div>{:else}<div class="skeleton" aria-busy="true"></div>{/if}
    {:else}
    <div class="sub-row">
      <div class="row-text">
        <span class="row-label">Read in place</span>
        <span class="row-desc">Kyro loads the skills in these folders too, as they are, below yours. Yours only, never a project's.</span>
      </div>
      <div class="folders">
        {#each list?.folders ?? [] as fo (fo.dir)}
          <div class="folder">
            <span class="fp mono" title={fo.dir}>{fo.dir}</span>
            <span class="fn">{folderLine(fo)}</span>
            <button type="button" class="btn icon small" aria-label="Stop reading {fo.dir}" disabled={busy !== ""} onclick={() => act("folders", "f:" + fo.dir, { action: "unlink", source: fo.dir })}
              ><Icon name="close" size={12} /></button>
          </div>
        {/each}
        <button
          type="button"
          class="btn small"
          disabled={!list || busy !== ""}
          onclick={async () => {
            const dir = await backend.pickFolder({ title: "Another app's skills folder" }).catch(() => "");
            if (dir) void act("folders", "f:" + dir, { action: "link", source: dir });
          }}><Icon name="plus" size={14} />Add a folder…</button>
      </div>
    </div>
    {/if}
    {#if out.folders}<SetupLines {...out.folders} />{/if}
  </div>
</div>

<style>
  .addl {
    display: flex;
    flex-direction: column;
    gap: 12px;
    padding: 16px;
  }
  .src-row {
    display: flex;
    flex-wrap: wrap;
    align-items: flex-end;
    gap: 8px;
  }
  .grow {
    flex: 1 1 260px;
    min-width: 0;
  }
  .grow .input {
    width: 100%;
  }
  .add-foot {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: space-between;
    gap: 10px 16px;
  }
  .names {
    display: block;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .item-sub.mono {
    display: block;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .intro.lead-in {
    padding: 12px 16px;
  }
  .sub-head {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    min-height: 40px;
    padding: 8px 16px 6px;
    background: var(--k-s1);
  }
  .sub-head h4 {
    margin: 0;
    font: 600 11px/16px var(--k-font);
    letter-spacing: 0.06em;
    text-transform: uppercase;
    color: var(--k-text3);
  }
  .bundle .item-name {
    flex-wrap: wrap;
  }
  .warnline {
    color: var(--k-warn-text);
  }
  .prog {
    color: var(--k-text2);
  }
  .prog .link {
    font-size: 12.5px;
  }
  .ask {
    font: 500 12.5px/1 var(--k-font);
    color: var(--k-text2);
    margin-right: 4px;
  }
  .confirm-what {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    flex-wrap: wrap;
    color: var(--k-warn-text);
    overflow-wrap: anywhere;
  }
  .confirm-what strong {
    font-weight: 600;
  }
  /* a skill: its name and chips, its line on one line, its switch (the SettingsExtensions board's skill row) */
  .sk {
    display: flex;
    align-items: center;
    gap: 6px 12px;
    min-height: 52px;
    padding: 8px 16px;
    color: var(--k-light);
  }
  .sk.inner {
    padding-left: 32px;
  }
  .sk > :global(svg) {
    flex: none;
  }
  .sk-main {
    flex: 1 1 auto;
    min-width: 0;
    display: flex;
    flex-direction: column;
    gap: 2px;
  }
  .sk-head {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 4px 8px;
    min-width: 0;
  }
  .sk-name {
    min-width: 0;
    max-width: 100%;
    font: 600 13px/18px var(--k-mono);
    font-variant-ligatures: none;
    color: var(--k-text);
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .sk-desc {
    font: 400 12.5px/18px var(--k-font);
    color: var(--k-text2);
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .sk-acts {
    flex: none;
    display: flex;
    align-items: center;
    gap: 8px;
  }
  .use {
    color: var(--k-cyan-text);
  }
  .empty-line.inner {
    padding-left: 32px;
    font-size: 12.5px;
  }
  .empty-line.bad {
    color: var(--k-bad);
  }
  .budget {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    font: 500 12.5px/18px var(--k-font);
    color: var(--k-text2);
    font-variant-numeric: tabular-nums;
  }
  .chip.src-built {
    background: var(--k-s3);
    color: var(--k-text2);
  }
  .chip.src-yours {
    background: var(--k-info-bg);
    color: var(--k-light);
  }
  .chip.src-project {
    background: var(--k-ok-bg);
    color: var(--k-ok-text);
  }
  .chip.src-plugin {
    background: var(--ultra-bg, #1a1438);
    color: var(--k-purple);
  }
  .chip.src-other {
    background: var(--k-code-bg);
    color: var(--k-cyan-text);
  }
  .sub-row {
    display: flex;
    flex-wrap: wrap;
    align-items: flex-start;
    gap: 10px 24px;
    padding: 14px 16px 16px;
  }
  .sub-row .row-text {
    flex: 1 1 260px;
  }
  .folders {
    flex: 0 1 340px;
    min-width: 0;
    display: flex;
    flex-direction: column;
    gap: 6px;
  }
  .folders > .btn {
    align-self: flex-start;
  }
  .folder {
    display: flex;
    align-items: center;
    gap: 8px;
    height: 32px;
    padding: 0 2px 0 10px;
    border-radius: 8px;
    background: var(--k-s1);
    border: 1px solid var(--k-line-soft);
  }
  .fp {
    flex: 1;
    min-width: 0;
    font-size: 12.5px;
    color: var(--k-text);
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .fn {
    font: 400 12px/16px var(--k-font);
    color: var(--k-text3);
    white-space: nowrap;
  }
  /* phone width: the switch stays on the row, the line wraps under the name */
  @media (max-width: 520px) {
    .sk.inner {
      padding-left: 20px;
    }
    .use {
      display: none;
    }
  }
</style>
