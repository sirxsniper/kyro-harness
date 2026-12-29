<script lang="ts">
  // The Settings window (spec 8j, boards SettingsModels, SettingsSafety,
  // SettingsExtensions, SettingsAppearance): a nav of ten sections and one
  // long page that loads each section as it comes near. Kyro's own
  // settings come from the session on screen (EngineLink); the window's own
  // are prefs. The engine's prompts a change opens show in PromptHost.
  import "./styles.css";
  import { onMount, tick } from "svelte";
  import type { AppInfo, Backend, Prefs, UpdateInfo } from "../../lib/contract";
  import { defaultPrefs } from "../../lib/contract";
  import type { Session } from "../../lib/session/store.svelte";
  import { getApp } from "../shell/app.svelte";
  import { EngineLink } from "./engine.svelte";
  import { PrefsStore, SetupAsks, setSettings } from "./ctx.svelte";
  import { sections, searchIndex } from "./sections";
  import Icon from "./ui/Icon.svelte";
  import Tile from "./ui/Tile.svelte";
  import PromptHost from "./prompts/PromptHost.svelte";
  import SetupAskDialog from "./prompts/SetupAskDialog.svelte";
  import SkillPick from "./dialogs/SkillPick.svelte";

  // Every prop is optional inside the app: the shell's state (getApp())
  // gives the backend, the app, the prefs, the session on screen, the
  // section asked for (ui.nav.arg) and the way back.
  let {
    backend: backendProp,
    app: appProp,
    prefs: prefsProp,
    session: sessionProp,
    section: sectionProp,
    chrome = false,
    onclose: oncloseProp,
  }: {
    backend?: Backend;
    app?: AppInfo;
    prefs?: Prefs;
    /** The session on screen: Kyro's settings are read through it. */
    session?: Session;
    /** The section to show first ("models", "keyboard"…). */
    section?: string;
    /** Draw the window's own title bar with its buttons (when Settings is the whole window). */
    chrome?: boolean;
    onclose?: () => void;
  } = $props();

  const shell = getApp();
  // svelte-ignore state_referenced_locally (props given once, when the window opens)
  const backend = (backendProp ?? shell?.backend)!;
  const appInfo = $derived<AppInfo>(
    appProp ?? shell?.info ?? { name: "Kyro Desktop", version: "", coreVersion: "", platform: "windows", home: "", dev: false, isolated: false, portable: false },
  );
  // the one on screen, or another that runs while that one has ended
  const session = $derived(sessionProp ?? shell?.settingsSession);
  // svelte-ignore state_referenced_locally (the store follows the prefs from here on)
  const store = new PrefsStore(backend, prefsProp ?? defaultPrefs(), shell);
  const engine = new EngineLink();
  const setup = new SetupAsks();
  const update = $state<{ info: UpdateInfo | undefined }>({ info: shell?.update });
  let dialog = $state<"" | "import" | "remote">("");
  let current = $state(sections[0].id);
  let near = $state<Record<string, boolean>>({});
  let query = $state("");
  let main: HTMLElement;
  // The section asked for when it opens, by its id or another name for it
  // (the palette's "keys", a settings row's key, a command's name).
  const aliases: Record<string, string> = {
    keys: "keyboard",
    hotkeys: "keyboard",
    servers: "models",
    connect: "models",
    model: "models",
    permissions: "safety",
    rules: "safety",
    sandbox: "safety",
    trusted: "safety",
    rc: "remote",
    "remote-control": "remote",
    mcp: "extensions",
    plugins: "extensions",
    hooks: "extensions",
    otherskills: "skills",
    memorynotes: "memory",
    memoryauto: "memory",
    machines: "memory",
    theme: "appearance",
    motion: "appearance",
    notifications: "alerts",
    about: "updates",
    update: "updates",
    doctor: "updates",
  };
  const asked = $derived(sectionProp ?? shell?.ui.nav.arg ?? "");
  const section = $derived(aliases[asked] ?? asked);
  let mounted = $state(false);
  $effect(() => {
    const want = section;
    if (mounted && want && sections.some((x) => x.id === want)) void jump(want, false);
  });
  const onclose = () => (oncloseProp ? oncloseProp() : shell?.back());

  setSettings({
    backend,
    engine,
    prefs: store,
    setup,
    get app() {
      return appInfo;
    },
    update,
    get folder() {
      return session?.info.folder || session?.status?.folder || session?.hello?.root || "";
    },
    open: (d) => (dialog = d),
    go: (id) => void jump(id),
  });

  $effect(() => engine.attach(session));

  const results = $derived.by(() => {
    const q = query.trim().toLowerCase();
    if (!q) return [];
    const words = q.split(/\s+/);
    return searchIndex.filter((r) => words.every((w) => r.words.includes(w))).slice(0, 12);
  });

  onMount(() => {
    engine.start();
    const stops = [
      store.listen(),
      backend.on("kd:update", (u) => {
        update.info = u;
      }),
    ];
    backend
      .update(false)
      .then((u) => {
        update.info = u;
      })
      .catch(() => undefined);

    // Sections load when they come within a screen of the view; the nav
    // follows the section at the top.
    const load = new IntersectionObserver(
      (es) => {
        for (const e of es) if (e.isIntersecting) near[(e.target as HTMLElement).dataset.sec!] = true;
      },
      { root: main, rootMargin: "800px 0px" },
    );
    for (const el of main.querySelectorAll<HTMLElement>("section[data-sec]")) {
      load.observe(el);
    }
    mounted = true; // then the section asked for (an effect: it may change while open)
    return () => {
      load.disconnect();
      stops.forEach((f) => f());
      engine.stop();
    };
  });

  let spying = false;
  let jumping = false;
  function spyScroll() {
    if (spying || jumping) return;
    spying = true;
    requestAnimationFrame(() => {
      spying = false;
      if (!main) return; // closed since the scroll
      // the section that fills the view: its head above a line 40% down the page
      const r = main.getBoundingClientRect();
      const line = r.top + Math.max(120, r.height * 0.4);
      let at = sections[0].id;
      for (const el of main.querySelectorAll<HTMLElement>("section[data-sec]")) {
        if (el.getBoundingClientRect().top <= line) at = el.dataset.sec!;
      }
      if (main.scrollTop + main.clientHeight >= main.scrollHeight - 4) at = sections.at(-1)!.id;
      current = at;
    });
  }

  /** Scrolls the page (only the page: never the window around it) to an element; nothing once Settings closed. */
  function scrollTo(el: HTMLElement, center = false) {
    if (!main || !el.isConnected) return;
    const top = el.getBoundingClientRect().top - main.getBoundingClientRect().top + main.scrollTop;
    main.scrollTo({ top: center ? top - main.clientHeight / 2 + el.offsetHeight / 2 : top - 24 });
  }

  async function jump(id: string, focus = true, label?: string) {
    const el = main.querySelector<HTMLElement>(`section[data-sec="${id}"]`);
    if (!el) return;
    // The sections above load first, so the page does not move once there.
    const upTo = sections.slice(0, sections.findIndex((s) => s.id === id) + 1);
    for (const s of upTo) near[s.id] = true;
    current = id;
    jumping = true;
    scrollTo(el);
    await Promise.all(upTo.map((s) => s.load().catch(() => undefined)));
    await tick();
    scrollTo(el);
    requestAnimationFrame(() => (jumping = false));
    if (label) {
      // A search result: the row itself, once the section has loaded.
      setTimeout(() => {
        const want = label.toLowerCase();
        const hit = [...el.querySelectorAll<HTMLElement>(".row-label, .sub-label, .caption, .item-name")].find((n) => n.textContent?.trim().toLowerCase().startsWith(want));
        const row = hit?.closest<HTMLElement>(".row, .sub, .group, .item") ?? hit;
        if (row) scrollTo(row, true);
        (row?.querySelector<HTMLElement>("button, input, [tabindex]") ?? row)?.focus({ preventScroll: true });
      }, 160);
    } else if (focus) {
      el.querySelector<HTMLElement>("h2")?.focus({ preventScroll: true });
    }
  }

  // A form of Settings the user typed in (Add an MCP server, a plugin, a
  // hook, a rule, a memory, skills from a link…) holds work one Esc must
  // not throw away (review ux, should fix 5): typing marks its form, a
  // send unmarks it.
  function typedForm(): HTMLFormElement | undefined {
    const text = (x: Element) =>
      (x instanceof HTMLTextAreaElement || (x instanceof HTMLInputElement && !/^(checkbox|radio|hidden|submit|button|range|color|file)$/.test(x.type))) && x.value.trim() !== "";
    return [...(main?.querySelectorAll<HTMLFormElement>("form[data-typed]") ?? [])].find((f) => [...f.querySelectorAll("input, textarea")].some(text));
  }
  function typed(e: Event) {
    if (!e.isTrusted) return;
    (e.target as HTMLElement).closest?.("form")?.setAttribute("data-typed", "");
    armed = undefined; // typed on after the first Esc: the next one warns again
  }
  function sent(e: Event) {
    (e.target as HTMLElement).removeAttribute?.("data-typed");
  }
  let armed: HTMLFormElement | undefined;

  // Esc closes the window, unless a dialog or a menu takes it first (the
  // shell leaves Settings' Esc to it): with a form typed in, the first Esc
  // leaves the field and says what the next one does, and the next closes.
  function key(e: KeyboardEvent) {
    const busy = engine.dialog || dialog || setup.current || document.querySelector("dialog[open], :popover-open");
    if (e.key !== "Escape" || e.defaultPrevented || e.isComposing || busy) return;
    const form = typedForm();
    if (form && armed !== form) {
      e.preventDefault();
      armed = form;
      if (document.activeElement instanceof HTMLElement && form.contains(document.activeElement)) document.activeElement.blur();
      const what = form.getAttribute("aria-label");
      shell?.toast({ level: "info", title: "What you typed is kept", body: `Save it${what ? ` (${what})` : ""}, or press Esc again to close Settings without it.` });
      return;
    }
    armed = undefined;
    e.preventDefault();
    onclose();
  }
  $effect(() => {
    main?.addEventListener("input", typed, true);
    main?.addEventListener("submit", sent, true);
    return () => {
      main?.removeEventListener("input", typed, true);
      main?.removeEventListener("submit", sent, true);
    };
  });

  // "ext" reads what the session loaded again, so Extensions shows what the reload picked up
  // What changed, as the toast of spec 8i says it ("Reloaded: new skill
  // deploy."): the engine's "Now 1 skill · 2 commands, with …" after it
  // counts only what is not built in, so it would contradict the lists of
  // this page, and it does not fit under the button.
  const reloadWords = (t: string) => t.replace(/\s+Now\b[\s\S]*$/, "");
  const reload = () => engine.command("reload", "reload", "", [], { echo: true, affects: ["mcp", "skills", "hooks", "plugins", "commands", "ext"] });
  const openData = () => backend.openEngineFile({ which: "home" }).catch(() => backend.openPath({ path: appInfo.home, how: "default" }));
</script>

<svelte:window onkeydown={key} />

<div class="kds win" data-testid="settings">
  {#if chrome}
    <header class="bar" style:--wails-draggable="drag">
      <div class="bar-title">
        <Tile size={16} />
        <span>Settings — {appInfo.name || "Kyro Desktop"}</span>
      </div>
      <div class="caps" style:--wails-draggable="no-drag">
        <button type="button" aria-label="Minimise" onclick={() => backend.window("minimise")}>
          <svg width="10" height="10" viewBox="0 0 10 10" aria-hidden="true"><path d="M0 5.5h10" stroke="currentColor" /></svg>
        </button>
        <button type="button" aria-label="Maximise" onclick={() => backend.window("toggle")}>
          <svg width="10" height="10" viewBox="0 0 10 10" aria-hidden="true"><rect x="0.5" y="0.5" width="9" height="9" fill="none" stroke="currentColor" /></svg>
        </button>
        <button type="button" class="x" aria-label="Close settings" onclick={onclose}>
          <svg width="10" height="10" viewBox="0 0 10 10" aria-hidden="true"><path d="M.5.5l9 9M9.5.5l-9 9" stroke="currentColor" /></svg>
        </button>
      </div>
    </header>
  {/if}

  <div class="body">
    <nav aria-label="Settings sections">
      <label class="find">
        <Icon name="search" />
        <span class="sr">Search settings</span>
        <input type="search" placeholder="Search settings" bind:value={query} />
      </label>
      {#if query.trim()}
        <div class="results" role="list" aria-label="Settings found">
          {#each results as r (r.label)}
            <div role="listitem">
              <button type="button" class="hit" onclick={() => jump(r.section, true, r.label)}>
                <span>{r.label}</span>
                <span class="hit-sec">{sections.find((s) => s.id === r.section)?.title}</span>
              </button>
            </div>
          {:else}
            <p class="none">Nothing matches “{query.trim()}”.</p>
          {/each}
        </div>
      {:else}
        {#each sections as s (s.id)}
          <a
            href={"#set-" + s.id}
            class="nav-item"
            aria-current={current === s.id ? "location" : undefined}
            onclick={(e) => {
              e.preventDefault();
              jump(s.id);
            }}>
            {#if current === s.id}<span class="pill" aria-hidden="true"></span>{/if}
            <Icon name={s.icon} />
            <span>{s.title}</span>
            {#if s.id === "updates" && update.info?.available}<span class="upd" role="img" aria-label="Update available"></span>{/if}
          </a>
        {/each}
      {/if}
      <div role="separator" class="nav-sep"></div>
      <button type="button" class="btn ghost nav-btn" disabled={!engine.usable || engine.busy !== ""} onclick={reload}>
        <Icon name="refresh" spin={engine.busy === "reload"} />Reload extensions
      </button>
      <button type="button" class="btn ghost nav-btn" onclick={openData}><Icon name="folder" />Open the data folder</button>
      {#if engine.said.reload}<span class={["saved", "nav-said", engine.said.reload.level]} role="status">{reloadWords(engine.said.reload.text)}</span>{/if}
    </nav>

    {#if !chrome}
      <button type="button" class="btn ghost small close" onclick={onclose} aria-keyshortcuts="Escape" aria-label="Close settings">
        <Icon name="close" size={14} />Close<kbd aria-hidden="true">Esc</kbd>
      </button>
    {/if}
    <main bind:this={main} onscroll={spyScroll}>
      <div class="page">
        {#each sections as s (s.id)}
          <section id={"set-" + s.id} data-sec={s.id} aria-labelledby={"h-" + s.id}>
            <div class="sec-head">
              <h2 id={"h-" + s.id} tabindex="-1">{s.title}</h2>
              <p>{s.line}</p>
            </div>
            {#if near[s.id]}
              {#await s.load()}
                <div class="card" style:min-height="{Math.min(s.est, 400)}px" aria-busy="true"></div>
              {:then mod}
                <mod.default />
              {:catch e}
                <p class="row-note bad">This section did not load: {String(e)}</p>
              {/await}
            {:else}
              <div style:min-height="{s.est}px"></div>
            {/if}
          </section>
        {/each}
      </div>
    </main>
  </div>

  <PromptHost {engine} {backend} />
  <SetupAskDialog {setup} />
  <SkillPick {setup} />
  {#if dialog === "import"}
    {#await import("./dialogs/ImportDialog.svelte") then m}<m.default onclose={() => (dialog = "")} />{/await}
  {:else if dialog === "remote"}
    {#await import("./dialogs/RemoteDialog.svelte") then m}<m.default onclose={() => (dialog = "")} />{/await}
  {/if}
</div>

<style>
  .win {
    position: relative;
    height: 100%;
    min-height: 0;
    display: flex;
    flex-direction: column;
    overflow: clip;
  }
  .bar {
    height: 40px;
    flex: none;
    display: flex;
    align-items: center;
    background: var(--k-chrome);
    border-bottom: 1px solid var(--k-line-soft);
    user-select: none;
  }
  .bar-title {
    flex: 1;
    min-width: 0;
    display: flex;
    align-items: center;
    gap: 10px;
    padding-left: 12px;
    font: 600 12.5px/1 var(--k-font);
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .close {
    position: absolute;
    top: 10px;
    right: 14px;
    z-index: 2;
    background: var(--k-bg);
  }
  .close kbd {
    margin-left: 2px;
    display: inline-flex;
    align-items: center;
  }
  .caps {
    display: flex;
    height: 100%;
  }
  .caps button {
    width: 46px;
    height: 40px;
    border: 0;
    background: transparent;
    color: var(--k-text2);
    display: flex;
    align-items: center;
    justify-content: center;
  }
  .caps button:hover {
    background: var(--k-s3);
    color: var(--k-text);
  }
  .caps .x:hover {
    background: #c42b1c;
    color: #fff;
  }
  .body {
    position: relative;
    flex: 1;
    min-height: 0;
    display: flex;
  }
  nav {
    width: 248px;
    flex: none;
    overflow: auto;
    background: var(--k-s1);
    border-right: 1px solid var(--k-line-soft);
    padding: 16px 12px;
    display: flex;
    flex-direction: column;
    gap: 2px;
  }
  .find {
    display: flex;
    align-items: center;
    gap: 8px;
    height: 32px;
    padding: 0 10px;
    margin-bottom: 12px;
    border-radius: 8px;
    background: var(--k-bg);
    border: 1px solid var(--k-line-soft);
    color: var(--k-text3);
    flex: none;
  }
  .find:focus-within {
    border-color: var(--k-line-strong);
  }
  .find input {
    flex: 1;
    min-width: 0;
    border: 0;
    background: transparent;
    color: var(--k-text);
    font-size: 13px;
    outline: none;
  }
  .nav-item {
    position: relative;
    display: flex;
    align-items: center;
    gap: 10px;
    min-height: 36px;
    padding: 0 10px 0 16px;
    border-radius: 7px;
    color: var(--k-text2);
    text-decoration: none;
    font: 400 13px/18px var(--k-font);
    flex: none;
  }
  .nav-item:hover {
    background: var(--k-s3);
    color: var(--k-text);
  }
  .nav-item[aria-current="location"] {
    background: var(--k-sel);
    color: var(--k-text);
    font-weight: 500;
  }
  .pill {
    position: absolute;
    left: 4px;
    top: 10px;
    width: 3px;
    height: 16px;
    border-radius: 2px;
    background: var(--k-cyan);
  }
  .upd {
    margin-left: auto;
    width: 7px;
    height: 7px;
    border-radius: 50%;
    background: var(--k-cyan);
  }
  .results {
    display: flex;
    flex-direction: column;
    gap: 2px;
  }
  .hit {
    width: 100%;
    display: flex;
    flex-direction: column;
    align-items: flex-start;
    gap: 2px;
    padding: 6px 10px;
    border: 0;
    border-radius: 7px;
    background: transparent;
    color: var(--k-text);
    font-size: 13px;
    text-align: left;
  }
  .hit:hover {
    background: var(--k-s3);
  }
  .hit-sec {
    font-size: 12px;
    color: var(--k-text3);
  }
  .none {
    margin: 4px 10px;
    font-size: 12.5px;
    color: var(--k-text3);
  }
  .nav-sep {
    height: 1px;
    background: var(--k-line-soft);
    margin: 12px 4px;
    flex: none;
  }
  .nav-btn {
    justify-content: flex-start;
    gap: 10px;
  }
  /* What the reload said, under its button's label (the button's padding + icon + gap) */
  .nav-said {
    padding: 2px 10px 0 36px;
    align-items: flex-start;
  }
  main {
    flex: 1;
    min-width: 0;
    overflow: auto;
    padding: 32px clamp(16px, 4vw, 40px) 48px;
    /* the scrollbar: styles/base.css's, its thumb always drawn */
  }
  .page {
    max-width: 760px;
    margin: 0 auto;
    display: flex;
    flex-direction: column;
    gap: 48px;
  }
  section {
    display: flex;
    flex-direction: column;
    gap: 24px;
    scroll-margin-top: 24px;
  }
  .sec-head {
    display: flex;
    flex-direction: column;
    gap: 4px;
  }
  h2 {
    margin: 0;
    font: 600 20px/26px var(--k-display);
    color: var(--k-text);
    outline: none;
  }
  .sec-head p {
    margin: 0;
    font: 400 13px/20px var(--k-font);
    color: var(--k-text2);
  }
  @media (max-width: 760px) {
    .body {
      flex-direction: column;
    }
    nav {
      width: auto;
      max-height: 40%;
      border-right: 0;
      border-bottom: 1px solid var(--k-line-soft);
    }
    /* the nav is on top now: its search box stops short of the Close button over its right end */
    .body:has(> .close) .find {
      margin-right: 112px;
    }
  }
</style>
