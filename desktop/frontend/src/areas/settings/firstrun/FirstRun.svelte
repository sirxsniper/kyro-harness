<script lang="ts">
  // The first run (spec 8k, FirstRun board): a wizard with a stepper. The
  // welcome (the tile and the wordmark opening once), the offer to import
  // from Kyro Code, how the models will be reached; then a project, whose
  // session asks the engine's own first steps (trust the folder, connect a
  // server, sign in to the Kyro console, choose a model, how much to ask),
  // each drawn as the wizard's page. Done: the session is shown.
  import "../styles.css";
  import { onDestroy, onMount } from "svelte";
  import type { AppInfo, Backend, ImportOffer, ImportResult, Item, Project, UpdateInfo } from "../../../lib/contract";
  import { Session, type Sessions } from "../../../lib/session/store.svelte";
  import { getApp } from "../../shell/app.svelte";
  import { claimPrompt } from "../../prompts/held.svelte";
  import { settingsPrompts } from "../engine.svelte";
  import Icon from "../ui/Icon.svelte";
  import Modal from "../ui/Modal.svelte";
  import Tile from "../ui/Tile.svelte";
  import Wordmark from "../ui/Wordmark.svelte";
  import ImportDone from "./ImportDone.svelte";
  import ImportForm from "./ImportForm.svelte";
  import WizardPrompt from "./WizardPrompt.svelte";
  import { steps, stepOf, type StepId } from "./steps";
  import { splitTitle } from "../prompts/text";
  import { updateKind } from "../sections/updates";

  let {
    backend: backendProp,
    app: appProp,
    sessions: sessionsProp,
    ondone: ondoneProp,
    oncancel: oncancelProp,
  }: {
    backend?: Backend;
    app?: AppInfo;
    sessions?: Sessions;
    /** The wizard is over: show this session. */
    ondone?: (session: string) => void;
    /** Leave the wizard without a session (a project opened another way). */
    oncancel?: () => void;
  } = $props();

  const shell = getApp();
  // svelte-ignore state_referenced_locally (given once, when the wizard opens)
  const backend = (backendProp ?? shell?.backend)!;
  // svelte-ignore state_referenced_locally (given once)
  const sessions = (sessionsProp ?? shell?.sessions)!;
  const app = $derived(appProp ?? shell?.info);

  type Page = "welcome" | "project" | "engine";
  let page = $state<Page>("welcome");
  let offer = $state<ImportOffer | undefined>();
  // The app's own update check: the welcome says it is on, and how to turn it off.
  let updates = $state<UpdateInfo | undefined>();
  let imported = $state<ImportResult | undefined>();
  let hideImport = $state(false);
  let choice = $state("");
  let projects = $state<Project[]>([]);
  let folder = $state("");
  let session = $state<Session | undefined>();
  let error = $state("");
  let opening = $state(false);
  let autoPicked = "";
  // Boxes this wizard draws; given back to the docked cards if it closes first.
  const claims = new Map<string, () => void>();
  onDestroy(() => {
    for (const release of claims.values()) release();
    const open = session?.prompt?.id;
    if (open) settingsPrompts.delete(open);
  });
  let main: HTMLElement;

  const prompt = $derived(session?.prompt as Item | undefined);
  const trust = $derived(prompt && stepOf(prompt) === "project" ? prompt : undefined);
  // The Welcome page is the Connect step (Welcome done, as the board has
  // it): the way to connect is chosen there.
  let lastStep = $state<StepId>("project");
  const current = $derived<StepId>(page === "welcome" ? "connect" : page === "project" || !session ? "project" : (stepOf(prompt) ?? lastStep));
  const index = $derived(steps.findIndex((s) => s.id === current));
  /** A step is done once it is behind the user, not by its place alone:
   * the project is opened between the way to connect (chosen on the
   * Welcome page) and the engine's own connect pages. */
  function done(id: StepId, i: number): boolean {
    if (id === current) return false;
    if (id === "welcome") return true;
    if (id === "connect") return page !== "welcome";
    if (id === "project") return page === "engine" && !!session && !trust;
    return i < index;
  }
  const ended = $derived(!!session && (session.info.state === "ended" || !!session.bye));

  onMount(() => {
    backend
      .importOffer()
      .then((o) => (offer = o))
      .catch(() => undefined);
    backend
      .update(false)
      .then((u) => (updates = u))
      .catch(() => undefined);
    projects = shell?.projects ?? [];
    if (!projects.length) backend.projects().then((p) => (projects = p), () => undefined);
  });

  // The session's prompts are this wizard's: claim them from the docked
  // cards, remember the step, take the connect choice made on the welcome.
  $effect(() => {
    const p = prompt;
    if (!p) return;
    if (!claims.has(p.id)) claims.set(p.id, claimPrompt(p.id));
    settingsPrompts.add(p.id);
    const st = stepOf(p);
    if (st && st !== "project") lastStep = st;
    if (reconnecting && p.kind === "picker" && (p.fields as { title?: string }).title === "Servers and keys") {
      const add = ((p.fields as { options?: { id: string; label: string }[] }).options ?? []).find((o) => o.label === "Add a server");
      reconnecting = false;
      if (add) {
        void answer(p, { option_id: add.id });
        return;
      }
    }
    if (p.kind === "picker" && choice && autoPicked !== p.id) {
      const opts = (p.fields as { options?: { id: string; label: string }[] }).options ?? [];
      const isConnect = opts.some((o) => o.label === "A cloud provider") && opts.some((o) => o.label === "Kyro");
      const want = choice === "address" ? opts.at(-1) : opts.find((o) => o.label === choice);
      if (isConnect && want) {
        autoPicked = p.id;
        choice = "";
        void answer(p, { option_id: want.id });
      }
    }
  });

  // "Back" on a page after the ways to connect (a provider's list, an
  // address, a key, the models) goes back to them: the engine ends its
  // connect step there, so it is asked again. Not for the ways themselves.
  let backFrom = $state("");
  $effect(() => {
    const s = session;
    const p = prompt;
    if (p && p.id !== backFrom) backFrom = "";
    if (!backFrom || !s || p || ended || s.status?.state !== "no_model") return;
    backFrom = "";
    connectAgain(s);
  });

  // The ways to connect asked again: the engine's Servers and keys › Add a
  // server (its /connect only lists the servers there are).
  let reconnecting = false;
  function connectAgain(s: Session) {
    reconnecting = true;
    void s.send({ type: "desktop.setting", name: "servers" }).then((ack) => {
      if (ack.status === "refused") {
        reconnecting = false;
        error = ack.message || "Kyro did not open its servers.";
      }
    });
  }

  function waysToConnect(p: Item): boolean {
    const opts = (p.fields as { options?: { label: string }[] }).options ?? [];
    return p.kind === "picker" && opts.some((o) => o.label === "A cloud provider") && opts.some((o) => o.label === "Kyro");
  }

  // Done when the session has a model and nothing more to ask.
  $effect(() => {
    const s = session;
    if (!s || prompt || ended) return;
    const st = s.status;
    if (!st || st.state === "no_model" || st.state === "connecting" || !st.model_name) return;
    const t = setTimeout(() => finish(s.id), 900);
    return () => clearTimeout(t);
  });

  async function answer(p: Item, a: { option_id?: string; action?: string; text?: string; dismiss?: boolean }) {
    error = "";
    const st = stepOf(p);
    if (a.dismiss && (st === "connect" || st === "model") && !waysToConnect(p)) backFrom = p.id;
    try {
      const ack = await session!.send({ type: "answer", request_id: p.id, ...a });
      if (ack.status === "refused") error = ack.message || "Kyro did not take that answer.";
    } catch (e) {
      error = e instanceof Error ? e.message : String(e);
    }
    main?.scrollTo({ top: 0 });
  }

  async function open(f?: string) {
    error = "";
    const dir = f || (await backend.pickFolder({ title: "Open a folder" }).catch(() => ""));
    if (!dir) return;
    opening = true;
    folder = dir;
    try {
      const info = await backend.openSession({ folder: dir });
      let s = sessions.get(info.id);
      if (!s) {
        s = new Session(backend, info);
        sessions.list.push(s);
      }
      session = s;
      page = "engine";
    } catch (e) {
      error = e instanceof Error ? e.message : String(e);
    } finally {
      opening = false;
    }
  }

  function finish(id: string) {
    // What the engine said along these steps (folder trusted, signed in,
    // connected, the mode) was this wizard's pages: the session opens on
    // its empty welcome, which names the model and the mode (spec 8k).
    for (const it of sessions.get(id)?.t.items ?? []) {
      if (!it.parent && (it.kind === "notice" || it.kind === "command_output")) settingsPrompts.add(it.id);
    }
    if (ondoneProp) return ondoneProp(id);
    if (shell) {
      shell.firstRun = false;
      shell.show(id);
      void shell.loadProjects();
    }
  }

  function leave() {
    if (oncancelProp) return oncancelProp();
    if (shell) shell.firstRun = false;
  }

  function notNow() {
    hideImport = true;
    void backend.declineImport().catch(() => undefined);
  }

  const choices = [
    { value: "Kyro", icon: "tile", title: "Kyro", line: "Your Kyro console: sign in with your Kyro account, or an API key" },
    { value: "A cloud provider", icon: "cloud", title: "A cloud provider", line: "OpenAI, Anthropic, Google Gemini, xAI, DeepSeek, Mistral, Qwen, OpenRouter, Groq and more" },
    { value: "An open-source server", icon: "server", title: "An open-source server", line: "llama.cpp, Ollama, LM Studio, vLLM, SGLang, LocalAI, Jan and more, on this computer or another" },
    { value: "address", icon: "globe", title: "Any server by address", line: "An IP and port or an address, and a key if it needs one" },
  ] as const;

  function choiceKey(e: KeyboardEvent) {
    const i = choices.findIndex((c) => c.value === choice);
    const n = e.key === "ArrowDown" || e.key === "ArrowRight" ? Math.min(choices.length - 1, i + 1) : e.key === "ArrowUp" || e.key === "ArrowLeft" ? Math.max(0, i - 1) : -1;
    if (n < 0) return;
    e.preventDefault();
    choice = choices[n].value;
    queueMicrotask(() => (e.currentTarget as HTMLElement | null)?.querySelectorAll<HTMLElement>("button")[n]?.focus());
  }

  const showImport = $derived(!!offer?.available && !hideImport);
  const trustText = $derived.by(() => {
    if (!trust) return undefined;
    const { title, body } = splitTitle((trust.fields as { title?: string }).title ?? "");
    const lines = body.split("\n").map((l) => l.trim());
    const path = lines.shift() ?? "";
    const warn = lines.find((l) => l.startsWith("!"))?.replace(/^!\s*/, "") ?? "";
    const paras = lines.filter((l) => l && !l.startsWith("!"));
    const opts = (trust.fields as { options?: { id: string; label: string }[] }).options ?? [];
    return { title, path, warn, paras, yes: opts.find((o) => /^Yes/i.test(o.label)), no: opts.find((o) => /^No/i.test(o.label)) };
  });
</script>

<div class="kds fr" data-testid="first-run">
  <nav class="stepper" aria-label="Setup steps">
    <h2 class="sr">Steps</h2>
    <ol>
      {#each steps as s, i (s.id)}
        <li class={{ done: done(s.id, i), now: i === index }} aria-current={i === index ? "step" : undefined}>
          {#if done(s.id, i)}
            <span class="mark ok" aria-hidden="true"><Icon name="check" size={14} /></span>{s.label}<span class="sr">, done</span>
          {:else}
            {#if i === index}<span class="pill" aria-hidden="true"></span>{/if}
            <span class="mark" aria-hidden="true">{i + 1}</span>{s.label}
          {/if}
        </li>
      {/each}
    </ol>
    {#if app}<div class="ver num">{app.name} {app.version}{app.coreVersion ? ` · engine ${app.coreVersion}` : ""}</div>{/if}
  </nav>

  <main bind:this={main}>
    <header class="head">
      <span class="ht">Set up Kyro Desktop</span>
      <span class="hs">Step {index + 1} of {steps.length} · {steps[index]?.label}</span>
    </header>
    <div class="content">
      {#if page === "welcome"}
        <section class="welcome" aria-labelledby="kds-fr-h">
          <div class="brand">
            <span class="tile-in"><Tile size={48} /></span>
            <Wordmark width={240} word={28} opening />
          </div>
          <h1 id="kds-fr-h">Welcome to Kyro Desktop.</h1>
          <p class="sub">Connect a model server to start.</p>

          {#if showImport && offer}
            <section class="card import" aria-labelledby="kds-import-t">
              <div class="imp-head">
                <span class={["imp-ic", { done: imported }]} aria-hidden="true"><Icon name={imported ? "check" : "info"} /></span>
                <div>
                  {#if imported}
                    <!-- done: the question is answered; what was copied follows -->
                    <h2 id="kds-import-t">Imported from Kyro Code</h2>
                    <p>Nothing was moved; Kyro Code keeps working.</p>
                  {:else}
                    <h2 id="kds-import-t">Kyro Code is set up on this computer.</h2>
                    <p>Import its servers and your settings? Nothing is moved; Kyro Code keeps working.</p>
                  {/if}
                </div>
              </div>
              {#if imported}
                <ImportDone result={imported} />
              {:else}
                <ImportForm {backend} {offer} onnotnow={notNow} ondone={(r) => (imported = r)} />
              {/if}
            </section>
          {/if}

          <!-- the Connect step: the way is chosen here and taken once the
               project is open (the engine needs the folder first) -->
          <h2 class="h2">Connect a server</h2>
          <div class="choices" role="radiogroup" tabindex="-1" aria-label="Where your models run" onkeydown={choiceKey}>
            {#each choices as c, i (c.value)}
              <button
                type="button"
                role="radio"
                aria-checked={choice === c.value}
                tabindex={choice === c.value || (!choice && i === 0) ? 0 : -1}
                class="choice"
                onclick={() => (choice = choice === c.value ? "" : c.value)}>
                <span class="ci" aria-hidden="true">{#if c.icon === "tile"}<Tile size={22} />{:else}<Icon name={c.icon} size={20} />{/if}</span>
                <span class="ct"><span class="cl">{c.title}</span><span class="cd">{c.line}</span></span>
                <span class="radio" aria-hidden="true"></span>
              </button>
            {/each}
          </div>
          <p class="note">
            <Icon name="info" size={14} />
            <span>Kyro connects once you open a project; a server running on this computer is offered then{imported?.copied.length ? ", and the servers you imported are ready" : ""}.</span>
          </p>
          {#if updates && updateKind(app, updates) === "installed"}
            <p class="note" data-testid="firstrun-updates">
              <Icon name="update" size={14} />
              {#if shell?.prefs.updates === "off"}
                <span>Kyro Desktop asks GitHub for a newer version only when you press Check now in Settings › Updates and about.</span>
              {:else}
                <span>Kyro Desktop asks GitHub for a newer version every two hours. To turn that off: Settings › Updates and about › Off.</span>
              {/if}
            </p>
          {/if}
          <div class="nav">
            <button type="button" class="btn ghost" onclick={leave}>Skip for now</button>
            <button type="button" class="btn primary" onclick={() => (page = "project")}>Continue</button>
          </div>
        </section>
      {:else if page === "project" || !session}
        <section class="proj" aria-labelledby="kds-proj-h">
          <h2 id="kds-proj-h" class="h">Open a project</h2>
          <p class="lead">Kyro works in a folder: it reads it, runs commands there and edits files when you allow it. Your servers and settings are for every project.</p>
          <div>
            <button type="button" class="btn primary large" disabled={opening} onclick={() => open()}>
              <Icon name={opening ? "spinner" : "folder"} spin={opening} />Open a folder…
            </button>
          </div>
          {#if projects.length}
            <h3 class="caption">Recent folders</h3>
            <div class="recent">
              {#each projects.slice(0, 6) as p (p.folder)}
                <button type="button" class="rec" disabled={opening || p.missing} onclick={() => open(p.folder)}>
                  <Icon name="folder" />
                  <span class="rn">{p.name}</span>
                  <span class="rp mono">{p.folder}</span>
                </button>
              {/each}
            </div>
          {/if}
          {#if error}<p class="err" role="alert">{error}</p>{/if}
          <div class="nav">
            <button type="button" class="btn" onclick={() => (page = "welcome")}>Back</button>
          </div>
        </section>
      {:else}
        <section class="eng" aria-live="polite">
          {#if ended}
            <h2 class="h">That folder did not open</h2>
            <p class="lead">{session.bye?.why && session.bye.why !== "quit" ? session.bye.why : "Kyro only works in a folder you trust."}</p>
            <div class="nav">
              <button
                type="button"
                class="btn primary"
                onclick={() => {
                  session = undefined;
                  page = "project";
                }}>Choose another folder</button>
            </div>
          {:else if prompt && !trust}
            {#key prompt.id}
              <WizardPrompt item={prompt} {backend} place={app} onanswer={(a) => answer(prompt, a)} />
            {/key}
          {:else if !trust}
            <div class="wait">
              <Icon name="spinner" spin size={20} />
              <span>
                {#if session.status?.state === "no_model"}Kyro has no model yet.{:else if session.status?.state === "connecting"}Connecting to the server…{:else}Opening {folder.split(/[\\/]/).pop()}…{/if}
              </span>
            </div>
            {#if session.status?.state === "no_model"}
              <div class="nav">
                <button type="button" class="btn primary" onclick={() => session && connectAgain(session)}>Connect a server</button>
              </div>
            {/if}
          {/if}
          {#if error}<p class="err" role="alert">{error}</p>{/if}
        </section>
      {/if}
    </div>
  </main>

  {#if trust && trustText}
    <Modal title={trustText.title} required onclose={() => undefined}>
      <code class="tpath">{trustText.path}</code>
      {#each trustText.paras as p (p)}<p class="dlg-body">{p}</p>{/each}
      {#if trustText.warn}
        <div class="twarn" role="note"><Icon name="warn" size={16} /><span>{trustText.warn}</span></div>
      {/if}
      <p class="dlg-body small">Until you trust it: no instructions, commands, MCP servers, hooks, status line or code intelligence from this folder.</p>
      {#snippet buttons()}
        {#if trustText.no}<button type="button" class="btn" onclick={() => answer(trust, { option_id: trustText.no!.id })}>No, close it</button>{/if}
        {#if trustText.yes}<button type="button" class="btn primary" onclick={() => answer(trust, { option_id: trustText.yes!.id })}>Yes, trust this folder</button>{/if}
      {/snippet}
    </Modal>
  {/if}
</div>

<style>
  .fr {
    height: 100%;
    min-height: 0;
    display: flex;
    overflow: clip;
  }
  .stepper {
    width: 280px;
    flex: none;
    background: var(--k-s1);
    border-right: 1px solid var(--k-line-soft);
    padding: 32px 20px 20px;
    display: flex;
    flex-direction: column;
  }
  ol {
    list-style: none;
    margin: 0;
    padding: 0;
    display: flex;
    flex-direction: column;
    gap: 2px;
  }
  li {
    position: relative;
    display: flex;
    align-items: center;
    gap: 12px;
    min-height: 40px;
    padding: 0 12px;
    border-radius: 8px;
    font: 400 13.5px/18px var(--k-font);
    color: var(--k-text3);
  }
  li.done {
    color: var(--k-text);
  }
  li.now {
    background: var(--k-sel);
    color: var(--k-text);
    font-weight: 600;
  }
  .pill {
    position: absolute;
    left: 2px;
    top: 12px;
    width: 3px;
    height: 16px;
    border-radius: 2px;
    background: var(--k-cyan);
  }
  .mark {
    width: 22px;
    height: 22px;
    flex: none;
    border-radius: 50%;
    border: 1.5px solid var(--k-line-strong);
    display: flex;
    align-items: center;
    justify-content: center;
    font: 600 11px/1 var(--k-font);
  }
  li.now .mark {
    border-color: var(--k-cyan);
    background: var(--k-cyan);
    color: var(--k-on-cyan);
    font-size: 12px;
  }
  .mark.ok {
    border: 0;
    background: var(--k-ok-bg);
    color: var(--k-ok-text);
  }
  .ver {
    margin-top: auto;
    font: 400 12px/16px var(--k-font);
    color: var(--k-text3);
  }
  main {
    flex: 1;
    min-width: 0;
    overflow: auto;
    display: flex;
    flex-direction: column;
  }
  .head {
    display: flex;
    flex-wrap: wrap;
    align-items: baseline;
    gap: 6px 14px;
    padding: 16px clamp(16px, 4vw, 40px) 0;
  }
  .ht {
    font: 600 13px/18px var(--k-font);
  }
  .hs {
    font: 400 12.5px/18px var(--k-font);
    color: var(--k-text3);
  }
  .content {
    width: 100%;
    max-width: 720px;
    margin: 0 auto;
    padding: 32px clamp(16px, 4vw, 40px) 48px;
  }
  section {
    display: flex;
    flex-direction: column;
    gap: 16px;
  }
  .brand {
    display: flex;
    align-items: flex-end;
    gap: 18px;
    flex-wrap: wrap;
  }
  .tile-in {
    animation: kd-tile-in 400ms cubic-bezier(0.2, 0.8, 0.2, 1) 900ms both;
  }
  @keyframes kd-tile-in {
    from {
      opacity: 0;
      transform: scale(0.6);
    }
    to {
      opacity: 1;
      transform: none;
    }
  }
  h1 {
    margin: 12px 0 0;
    font: 600 30px/36px var(--k-display);
    color: var(--k-text);
  }
  .sub {
    margin: -8px 0 8px;
    font: 400 15px/22px var(--k-font);
    color: var(--k-text2);
  }
  .h,
  .h2 {
    margin: 0;
    font: 600 20px/26px var(--k-display);
  }
  /* the board's caption over the ways to connect */
  .h2 {
    margin: 16px 0 -8px;
    font: 600 11px/16px var(--k-font);
    letter-spacing: 0.06em;
    text-transform: uppercase;
    color: var(--k-text3);
  }
  .lead {
    margin: -6px 0 0;
    font: 400 14px/22px var(--k-font);
    color: var(--k-text2);
  }
  .import {
    padding: 16px;
    gap: 12px;
    border-color: var(--k-line);
  }
  .import > * + * {
    border-top: 0;
  }
  .imp-head {
    display: flex;
    gap: 12px;
  }
  .imp-ic {
    color: var(--k-accent);
    margin-top: 2px;
  }
  .imp-ic.done {
    color: var(--k-ok-text);
  }
  .imp-head h2 {
    margin: 0;
    font: 600 15px/22px var(--k-font);
  }
  .imp-head p {
    margin: 2px 0 0;
    font: 400 13px/20px var(--k-font);
    color: var(--k-text2);
  }
  .choices {
    display: flex;
    flex-direction: column;
    gap: 8px;
  }
  .choice {
    display: flex;
    align-items: center;
    gap: 14px;
    min-height: 64px;
    padding: 10px 16px;
    border-radius: 10px;
    border: 1px solid var(--k-line-soft);
    background: var(--k-s2);
    color: var(--k-text);
    text-align: left;
  }
  .choice:hover {
    border-color: var(--k-line);
  }
  .choice[aria-checked="true"] {
    border-color: var(--k-cyan);
    box-shadow: 0 0 0 1px var(--k-cyan);
  }
  .ci {
    width: 40px;
    height: 40px;
    flex: none;
    border-radius: 10px;
    background: var(--k-s3);
    color: var(--k-text2);
    display: flex;
    align-items: center;
    justify-content: center;
  }
  .ct {
    flex: 1;
    min-width: 0;
    display: flex;
    flex-direction: column;
    gap: 2px;
  }
  .cl {
    font: 600 14px/20px var(--k-font);
  }
  .cd {
    font: 400 12.5px/18px var(--k-font);
    color: var(--k-text2);
  }
  .radio {
    width: 16px;
    height: 16px;
    flex: none;
    border-radius: 50%;
    border: 1.5px solid var(--k-line-strong);
    display: flex;
    align-items: center;
    justify-content: center;
  }
  [aria-checked="true"] > .radio {
    border-color: var(--k-cyan);
  }
  [aria-checked="true"] > .radio::after {
    content: "";
    width: 8px;
    height: 8px;
    border-radius: 50%;
    background: var(--k-cyan);
  }
  .note {
    margin: 0;
    display: flex;
    gap: 8px;
    align-items: flex-start;
    font: 400 12.5px/18px var(--k-font);
    color: var(--k-text3);
  }
  .note :global(svg) {
    margin-top: 2px;
    flex: none;
  }
  .nav {
    display: flex;
    justify-content: flex-end;
    gap: 8px;
    margin-top: 8px;
  }
  .recent {
    display: flex;
    flex-direction: column;
    gap: 6px;
  }
  .rec {
    display: grid;
    grid-template-columns: 20px auto minmax(0, 1fr);
    align-items: center;
    gap: 10px;
    min-height: 44px;
    padding: 0 14px;
    border-radius: 10px;
    border: 1px solid var(--k-line-soft);
    background: var(--k-s2);
    color: var(--k-text2);
    text-align: left;
  }
  .rec:hover:not(:disabled) {
    border-color: var(--k-line);
  }
  .rec:disabled {
    opacity: 0.5;
  }
  .rn {
    font: 600 13.5px/18px var(--k-font);
    color: var(--k-text);
  }
  .rp {
    font-size: 12px;
    color: var(--k-text3);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .wait {
    display: flex;
    align-items: center;
    gap: 12px;
    font: 500 15px/22px var(--k-font);
    color: var(--k-text2);
    min-height: 120px;
  }
  .err {
    margin: 0;
    font: 400 13px/20px var(--k-font);
    color: var(--k-bad);
  }
  .tpath {
    align-self: flex-start;
    white-space: pre-wrap;
    overflow-wrap: anywhere;
  }
  .twarn {
    display: flex;
    gap: 10px;
    align-items: flex-start;
    padding: 10px 12px;
    border-radius: 8px;
    background: var(--k-warn-bg);
    color: var(--k-warn-text);
    font: 500 13px/20px var(--k-font);
  }
  .twarn :global(svg) {
    flex: none;
    margin-top: 2px;
  }
  .small {
    font-size: 12.5px;
    line-height: 18px;
  }
  @media (max-width: 760px) {
    .fr {
      flex-direction: column;
    }
    .stepper {
      width: auto;
      padding: 12px 16px;
      border-right: 0;
      border-bottom: 1px solid var(--k-line-soft);
    }
    ol {
      flex-direction: row;
      overflow-x: auto;
    }
    li {
      white-space: nowrap;
    }
    .ver {
      display: none;
    }
  }
</style>
