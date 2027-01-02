<script lang="ts">
  // The composer (design spec 6): the message box and everything around
  // it. Above the card: the box's own line, the activity strip or the
  // compaction bar, the queue strip. The card: the tray, the text with its
  // prompt mark (or the shell, goal or side-question chip), and a row with
  // Attach, Options, the switch chips, the context ring and Send. Under it
  // the hint row. Options, Attach, Context and the history list are
  // popovers (the Popover API, anchored to the composer) whose content
  // loads when first opened. Every action is a command on the session.
  import { onMount, tick, untrack } from "svelte";
  import type { AttachFile, CommandAckEvent, FileRefLike, Mode } from "../../lib/contract";
  import type { Session } from "../../lib/session/store.svelte";
  import Icon from "../../lib/ui/Icon.svelte";
  import Kbd from "../../lib/ui/Kbd.svelte";
  import Ring from "../../lib/ui/Ring.svelte";
  import Toggle from "../../lib/ui/Toggle.svelte";
  import { look } from "../../lib/ui/theme.svelte";
  import { noModelNotice, weekLimited } from "../../lib/ui/format";
  import { thinksNow } from "../../lib/session/live";
  import UltraWave from "../../lib/ui/UltraWave.svelte";
  import { runCommand, type Popover } from "./actions.svelte";
  import { findCommand, matchCommands, mergeCommands, parseSlash, type Match } from "./commands";
  import { draftOf, focusBox, type TrayItem } from "./draft.svelte";
  import { contextFigures, resetsAt, tokens, windowSize } from "./format";
  import { host } from "./host.svelte";
  import { matches as keyIs } from "./keys";
  import { onMac } from "../../lib/ui/keyname";
  import ActivityStrip from "./parts/ActivityStrip.svelte";
  import CompactionBar from "./parts/CompactionBar.svelte";
  import FileRows from "./parts/FileRows.svelte";
  import OptionsButton from "./parts/OptionsButton.svelte";
  import QueueStrip from "./parts/QueueStrip.svelte";
  import SendControls from "./parts/SendControls.svelte";
  import SlashMenu from "./parts/SlashMenu.svelte";
  import Tray from "./parts/Tray.svelte";
  import WorkStrip from "./parts/WorkStrip.svelte";
  import { takeHeld } from "../prompts";
  import { bytesBase64, fuzzy, isLongPaste, isPicture, lineCount, mention, mentionAt, mentionRuns, splitRange, textBase64, type FileRow } from "./text";

  let { session }: { session: Session } = $props();

  const uid = Math.random().toString(36).slice(2, 8);
  const ids = { options: `kdc-options-${uid}`, attach: `kdc-attach-${uid}`, context: `kdc-context-${uid}`, history: `kdc-history-${uid}`, text: `kdc-text-${uid}` };

  let ta = $state<HTMLTextAreaElement>();
  let mirror = $state<HTMLElement>();
  let wrap = $state<HTMLElement>();
  const pops: Partial<Record<Popover, HTMLElement>> = {};
  let open = $state<Popover | undefined>();
  let flyout = $state<"model" | "submodel" | "vision" | undefined>();

  // ---- the session's state, as the composer reads it

  const draft = $derived(draftOf(session.id));
  const st = $derived(session.t.state);
  const status = $derived(st.status);
  // a session that ended works no more, whatever its last status said
  const ended = $derived(session.info.state === "ended" || !!session.bye);
  const working = $derived(status?.state === "working" && !ended);
  const prompt = $derived(session.prompt);
  // a card docks in the box's place (the prompts area says so)
  const docked = $derived(!!prompt && host.docked);
  const caps = $derived(st.capabilities);
  const controls = $derived(st.controls ?? []);
  const control = (name: string) => controls.find((c) => c.name === name);
  const mode = $derived<Mode>((control("mode")?.value as Mode) ?? status?.mode ?? "ask");
  const effortCtl = $derived(control("effort"));
  const effortValue = $derived((effortCtl?.value as string | undefined) ?? status?.reasoning);
  const ultra = $derived(control("ultracode")?.value === true);
  const filtersCtl = $derived(control("filters"));
  const uncensored = $derived(filtersCtl?.value === false);
  const thinkingOff = $derived(effortValue === "off" || effortValue === "none");
  const compaction = $derived(st.live?.compaction);
  const live = $derived(st.live?.working);
  // the engine's working line says "Working" while the model writes: the
  // strip says Writing (or Thinking) with the speed the status part has
  const speed = $derived(/^(thinking|writing)\s+([\d.]+\s*tok\/s)/.exec(status?.activity ?? ""));
  // a thought streaming (also one inside the reply's <think> block, which
  // the engine counts as writing) says Thinking from its first line
  const thinking = $derived(status?.state === "working" && thinksNow(session.t.items));
  const stripText = $derived(
    !live?.text || live.text === "Working" ? (thinking ? "Thinking" : speed ? (speed[1] === "writing" ? "Writing" : "Thinking") : "Working") : live.text,
  );
  const queue = $derived(st.queue ?? []);
  const suggestion = $derived(st.input?.suggestion);
  const goal = $derived(st.desktop?.goal);
  // the target mark: only while the goal is being agreed or worked on, not paused or blocked (6a)
  const goalActive = $derived(goal?.status === "active" || goal?.status === "agreeing");
  const folderName = $derived((status?.folder || session.info.folder || "").split(/[\\/]/).filter(Boolean).pop() ?? "this folder");
  const commandList = $derived(mergeCommands(st.commands));
  const ctx = $derived(contextFigures(status?.context_used ?? 0, status?.context_max ?? 0, status?.compact_at));
  const limited = $derived(weekLimited(status));
  // Why no model is chosen, in the engine's words ("fake has no model
  // "gone-model"; it has: …"): said here, under the box's own line, and
  // not again in the conversation (one message for it).
  const noModelWhy = $derived.by(() => {
    if (status?.state !== "no_model") return "";
    const items = session.t.items;
    for (let i = items.length - 1; i >= 0; i--) {
      const it = items[i];
      if (it.kind === "user_message") break;
      const f = it.fields as { code?: string; tag?: string; text?: string };
      if (it.kind === "notice" && noModelNotice(f)) return /^No model is chosen\b/.test(f.text ?? "") ? "" : (f.text ?? "");
    }
    return "";
  });
  // mentions in the text are drawn as chips: a copy of the text behind the
  // box marks them (only while there is one)
  const runs = $derived(draft.mode === "message" && draft.text.includes("@") ? mentionRuns(draft.text) : undefined);
  const chips = $derived(!!runs?.some((r) => r.at));
  const hasText = $derived(draft.text.trim() !== "" || draft.tray.length > 0);

  // ---- the box's menus (slash, @)

  let menuShut = $state(""); // Esc closed the menu for this text
  let sel = $state(0);
  const slashText = $derived(draft.mode === "message" && draft.text.startsWith("/") && !draft.text.includes("\n") ? draft.text.slice(1) : undefined);
  const slashName = $derived(slashText?.split(/\s/)[0] ?? "");
  const slashArgs = $derived(slashText !== undefined && /\s/.test(slashText));
  const slashMatches = $derived.by((): Match[] => {
    if (slashText === undefined) return [];
    if (slashArgs) {
      const c = findCommand(commandList, slashName);
      return c ? [{ cmd: c, rank: 0, hit: [0, c.name.length] }] : [];
    }
    return matchCommands(commandList, slashName);
  });
  const slashChoices = $derived.by(() => {
    const c = slashArgs ? slashMatches[0]?.cmd : undefined;
    if (!c?.choices?.length) return undefined;
    const typed = slashText!.slice(slashName.length).trim().toLowerCase();
    return c.choices.filter((v) => v.startsWith(typed)).map((v) => ({ value: v, label: `/${c.name} ${v}` }));
  });
  const slashOpen = $derived(slashText !== undefined && menuShut !== draft.text && !prompt && !(slashArgs && !slashMatches.length));

  let caret = $state(0);
  const at = $derived(draft.mode === "message" && !slashOpen ? mentionAt(draft.text, caret) : undefined);
  let fileRows = $state<FileRow[]>([]);
  let fileSel = $state(0);
  let looking = $state(false);
  const mentionOpen = $derived(!!at && menuShut !== draft.text && !prompt && !!caps?.complete?.includes("file"));

  let lookup = 0;
  $effect(() => {
    if (!mentionOpen || !at) return;
    const q = splitRange(at.query).path;
    const n = ++lookup;
    looking = true;
    const t = setTimeout(async () => {
      try {
        const got = await host.backend.complete(session.id, "file", q);
        if (n !== lookup) return;
        fileRows = toRows(got, q);
        fileSel = 0;
      } catch {
        if (n === lookup) fileRows = [];
      } finally {
        if (n === lookup) looking = false;
      }
    }, 60);
    return () => clearTimeout(t);
  });

  function toRows(got: { value: string; detail?: string }[], q: string): FileRow[] {
    return got
      .map((c) => ({ c, f: fuzzy(c.value, q) }))
      .filter((x) => x.f)
      .sort((a, b) => a.f!.score - b.f!.score)
      .slice(0, 50)
      .map(({ c, f }) => ({ path: c.value, hits: f!.hits, detail: c.detail && /^(\d[\d.,]*\s?(B|KB|MB|GB)|image)$/i.test(c.detail) ? c.detail : undefined }));
  }

  $effect(() => {
    void slashName;
    sel = 0;
  });

  // ---- focus

  function focus() {
    if (!ta || ta.disabled) return;
    ta.focus();
    const n = ta.value.length;
    ta.setSelectionRange(n, n);
  }

  onMount(() => {
    if (!document.activeElement || document.activeElement === document.body) focus();
  });

  $effect(() => {
    // the session on screen changed, or the palette wrote into the box
    void session.id;
    void focusBox.n;
    tick().then(focus);
  });

  // A message Kyro hands back to the box (a rewind, a fork from before it)
  // goes in once, before what the box holds; one handed back before the
  // window looked stays out.
  $effect(() => {
    const input = st.input;
    if (!input) return;
    const back = input.back;
    untrack(() => {
      if (draft.backSeen === undefined) draft.backSeen = back?.n ?? 0;
      else if (back && back.n > draft.backSeen) {
        draft.backSeen = back.n;
        draft.text = draft.text.trim() ? back.text + "\n\n" + draft.text : back.text;
        tick().then(focus);
      }
    });
  });

  // ---- the popovers

  // A popover's content stays for its 100 ms close (kd-pop-out): the box
  // fades out with what it showed, never empty.
  let closing = $state<Popover | undefined>();
  function toggleFor(which: Popover, e: Event) {
    const now = (e as ToggleEvent).newState === "open";
    if (now) {
      open = which;
      if (closing === which) closing = undefined;
    } else if (open === which) {
      open = undefined;
      closing = which;
      setTimeout(() => {
        if (closing !== which || open === which) return;
        closing = undefined;
        if (!open) flyout = undefined;
      }, 120);
      if (host.popover === which || (which === "options" && host.popover === "model")) host.popover = "";
      // the focus was in the popover: back to the box
      if (!document.activeElement || document.activeElement === document.body || pops[which]?.contains(document.activeElement)) focus();
    }
  }

  /** Opens a popover (a second time closes it, unless `keep`). */
  function show(which: Popover, role?: "model" | "submodel" | "vision", keep = false) {
    if (prompt || ended) {
      if (host.popover) host.popover = "";
      return;
    }
    flyout = role;
    const el = pops[which];
    if (!el) return;
    if (el.matches(":popover-open")) {
      if (!role && !keep) el.hidePopover();
    } else el.showPopover();
  }

  function closeAll() {
    for (const el of Object.values(pops)) if (el?.matches(":popover-open")) el.hidePopover();
  }

  $effect(() => {
    // the window asked for a popover (the palette, the status bar, a key)
    const want = host.popover;
    if (!want || want === "machine") return;
    const which: Popover = want === "model" ? "options" : (want as Popover);
    if (open === which && !(want === "model" && flyout !== "model")) return;
    // (still asked by then: a closed model flyout's ask ends below)
    queueMicrotask(() => host.popover === want && show(which, want === "model" ? "model" : undefined, true));
  });

  // The model flyout the window asked for (the status bar's model, /model):
  // once it closes (a model picked, Esc), that ask is done and Options goes
  // with it. The ask stayed, so the flyout opened again at once and Options
  // stayed over the conversation whatever was pressed.
  let askedModel = false;
  $effect(() => {
    const f = flyout;
    untrack(() => {
      if (f && host.popover === "model") askedModel = true;
      else if (!f && askedModel) {
        askedModel = false;
        if (host.popover === "model") host.popover = "";
        if (pops.options?.matches(":popover-open")) pops.options.hidePopover();
      }
    });
  });

  // ---- a card docks in the box's place: the popovers close; keys typed
  // as it arrives are the card's to hold (the prompts area), and come back

  $effect(() => {
    if (docked) closeAll();
  });

  // keys a card held for the message come back to it (the prompts area
  // keeps them; it says so with kd:composer-append)
  function takeBackHeld() {
    const t = takeHeld(session.id);
    if (t) draft.text = draft.text + t;
  }
  $effect(() => {
    void session.id;
    if (!docked) untrack(takeBackHeld);
  });
  $effect(() => {
    const onappend = (e: Event) => {
      if ((e as CustomEvent<{ session: string }>).detail?.session === session.id) takeBackHeld();
    };
    window.addEventListener("kd:composer-append", onappend);
    return () => window.removeEventListener("kd:composer-append", onappend);
  });

  // ---- Bypass: the toast once it turns on

  let bypassToast = $state(0);
  let lastMode: Mode | undefined;
  $effect(() => {
    const m = mode;
    if (lastMode && lastMode !== "bypass" && m === "bypass") {
      untrack(() => {
        const n = Math.abs(bypassToast) + 1;
        bypassToast = n;
        setTimeout(() => n === bypassToast && (bypassToast = -n), 4900);
      });
    } else if (m !== "bypass") {
      // Bypass turned off again: its toast goes with it
      untrack(() => bypassToast > 0 && (bypassToast = -bypassToast));
    }
    lastMode = m;
  });

  // each call that ran unasked pulses the BYPASS pill once (the status
  // chips count them: "7 unasked")
  const unasked = $derived(Number(/(\d+)\s+unasked/i.exec((status?.chips ?? []).map((c) => c.text).join(" "))?.[1] ?? 0));
  let pulse = $state(0);
  let lastUnasked = 0;
  $effect(() => {
    const n = unasked;
    if (n > lastUnasked && mode === "bypass") untrack(() => (pulse += 1));
    lastUnasked = n;
  });

  // ---- sending

  function note(text: string, level: "info" | "warn" | "error" = "warn") {
    draft.note = { text, level };
  }

  function withMentions(text: string, tray: TrayItem[]): string {
    const ms = tray.filter((x) => x.kind === "mention").map((x) => mention(x.path, x.range));
    return ms.length ? (text ? text + " " : "") + ms.join(" ") : text;
  }

  function put(back: { text: string; tray: TrayItem[] }) {
    // give the box back what it held, unless something new was written
    if (!draft.text.trim()) draft.text = back.text;
    else if (back.text) draft.text = back.text + "\n" + draft.text;
    draft.tray = [...back.tray, ...draft.tray];
  }

  async function send(how: "now" | "after" | "side" = "now") {
    if (ended) return;
    const text = draft.text.trim();
    const tray = draft.tray;
    draft.note = undefined;

    if (draft.mode === "shell") {
      if (!text) return;
      if (working) return note("Wait for Kyro to finish first.");
      return deliver((draft.keep ? "!!" : "!") + text, [], how);
    }
    if (draft.mode === "goal" || draft.mode === "side" || how === "side") {
      if (!text) return;
      const cmd = findCommand(commandList, draft.mode === "goal" ? "goal" : "btw");
      if (!cmd) return note(draft.mode === "goal" ? "This session has no goals." : "This session cannot take a side question.");
      const mentions = tray.filter((x) => x.kind === "mention");
      const back = { text: draft.text, tray: mentions };
      draft.text = "";
      draft.tray = tray.filter((x) => x.kind !== "mention");
      draft.mode = "message";
      remember(text);
      const ack = await runCommand(session, cmd, withMentions(text, mentions));
      if (ack?.status === "refused") put(back);
      return;
    }

    const slash = tray.length === 0 ? parseSlash(text) : undefined;
    if (slash) {
      let cmd = findCommand(commandList, slash.name);
      if (!cmd && slashOpen && slashMatches[sel]) cmd = slashMatches[sel].cmd;
      if (!cmd) return note(`No command named /${slash.name}.`);
      if (working && cmd.waits) return note("Kyro is working; stop it first (Esc).");
      if (cmd.needsArgs && !slash.args) {
        draft.text = `/${cmd.name} `;
        return;
      }
      draft.text = "";
      remember(text);
      const ack = await runCommand(session, cmd, slash.args);
      if (ack?.status === "refused") put({ text, tray: [] });
      return;
    }

    if (text.startsWith("!") && working) return note("Wait for Kyro to finish first.");
    if (!text && !tray.length) return;
    if (draft.planFirst && !working && !text.startsWith("!")) {
      const plan = findCommand(commandList, "plan");
      if (plan) {
        draft.planFirst = false;
        draft.text = "";
        draft.tray = tray.filter((x) => x.kind !== "mention");
        remember(text);
        const ack = await runCommand(session, plan, withMentions(text, tray));
        if (ack?.status === "refused") put({ text, tray: tray.filter((x) => x.kind === "mention") });
        return;
      }
    }
    return deliver(withMentions(text, tray), tray, how);
  }

  /** Sends a message with the tray items given (a shell command takes none:
   * the tray stays for the next message). */
  async function deliver(text: string, tray: TrayItem[], how: "now" | "after" | "side") {
    const back = { text: draft.text, tray };
    const shell = draft.mode === "shell";
    const keep = draft.keep;
    const undo = () => {
      put(back);
      if (shell) {
        draft.mode = "shell";
        draft.keep = keep;
      }
    };
    const attachments: FileRefLike[] = [];
    const pastes: FileRefLike[] = [];
    const files: Record<string, string> = {};
    for (const it of tray) {
      if (it.kind === "mention") continue;
      (it.kind === "paste" ? pastes : attachments).push(it.file.ref);
      if (it.file.ref.blob && it.file.path) files[it.file.ref.blob] = it.file.path;
    }
    draft.text = "";
    draft.tray = draft.tray.filter((x) => !tray.includes(x));
    draft.walk = -1;
    draft.sending = true;
    // what is sent shows: the conversation goes to its end and follows the reply
    window.dispatchEvent(new CustomEvent("kd:conversation", { detail: { to: "end" } }));
    if (shell) {
      draft.mode = "message";
      draft.keep = false;
    }
    remember(text);
    let ack: CommandAckEvent;
    try {
      ack = await session.send(
        {
          type: "send_message",
          text,
          attachments: attachments.length ? attachments : undefined,
          pastes: pastes.length ? pastes : undefined,
          after_turn: how === "after" || undefined,
        },
        Object.keys(files).length ? files : undefined,
      );
    } catch (e) {
      draft.sending = false;
      undo();
      return note(String((e as Error).message ?? e), "error");
    }
    draft.sending = false;
    if (ack.status === "refused") {
      undo();
      if (ack.what === "no_model") {
        note("No model is chosen. Pick one in Options.");
        show("options", "model");
      } else note(ack.message || "There is nothing to send.");
      return;
    }
    for (const it of tray) if (it.kind === "picture" && it.url) URL.revokeObjectURL(it.url);
    const refused = ack.files?.filter((f) => f.status === "refused");
    if (refused?.length) note(refused.map((f) => f.message || "A file was not attached.").join(" "));
  }

  function remember(text: string) {
    if (!text) return;
    draft.history = [text, ...(draft.history ?? []).filter((h) => h !== text)];
  }

  async function stop() {
    if (!working && !compaction) return;
    stopping = true;
    try {
      const ack = await session.send({ type: "stop" });
      if (ack.text) put({ text: ack.text, tray: [] });
      if (ack.status === "refused") note(ack.message || "Nothing is running.", "info");
    } finally {
      setTimeout(() => (stopping = false), 3000);
    }
  }
  let stopping = $state(false);
  $effect(() => {
    if (!working) stopping = false;
  });

  async function takeBack() {
    if (!caps?.take_back) return;
    const ack = await session.send({ type: "take_back" });
    if (ack.status === "refused") return note(ack.message || "Nothing to take back.", "info");
    if (ack.text) put({ text: ack.text, tray: [] });
    focus();
  }

  let answering = $state(false);
  $effect(() => {
    if (!live?.answer_now) answering = false;
  });
  async function answerNow() {
    if (!live?.answer_now || !caps?.answer_now || answering) return;
    answering = true;
    const ack = await session.send({ type: "answer_now" });
    if (ack.status === "refused") {
      answering = false;
      note(ack.message || "There is no thinking to cut short now.", "info");
    }
  }

  // a mode sent and not shown yet: Shift Tab pressed again goes on from it
  // (twice quickly is Bypass from Ask, not Auto twice). It is kept until the
  // session's state shows it, not only until the command's answer: the
  // state comes after the answer, and a second press in between went on
  // from the mode before (Auto twice, as a loaded run of the E2E did).
  let modeAsked: Mode | undefined;
  let modeAskedAt = 0;
  $effect(() => {
    if (modeAsked !== undefined && mode === modeAsked) modeAsked = undefined;
  });
  async function cycleMode() {
    const ctl = control("mode");
    const order = (ctl?.options?.map((o) => o.value) ?? ["ask", "auto", "bypass"]) as Mode[];
    // one the state never showed is let go after 3 s
    const from = modeAsked !== undefined && Date.now() - modeAskedAt < 3000 ? modeAsked : mode;
    const next = order[(order.indexOf(from) + 1) % order.length];
    modeAsked = next;
    modeAskedAt = Date.now();
    let accepted = false;
    try {
      const ack = await session.send({ type: "set_control", name: "mode", value: next });
      if (ack.status === "refused") note(ack.message || "The mode did not change.");
      else accepted = true;
    } finally {
      if (modeAsked === next && (!accepted || mode === next)) modeAsked = undefined;
    }
  }

  // ---- history (↑ ↓ on the first and last line, Ctrl R)

  async function historyOf(): Promise<string[]> {
    if (draft.history) return draft.history;
    try {
      const got = await host.backend.complete(session.id, "history", "");
      draft.history = got.map((c) => c.value);
    } catch {
      draft.history = [];
    }
    return draft.history;
  }

  async function walk(step: 1 | -1) {
    const h = await historyOf();
    if (!h.length) return;
    if (draft.walk === -1) draft.stash = draft.text;
    // ↑ (1) goes to older messages, ↓ (-1) back towards the draft
    const next = Math.max(-1, Math.min(h.length - 1, draft.walk + step));
    if (next === draft.walk) return;
    draft.walk = next;
    draft.text = next === -1 ? draft.stash : h[next];
    await tick();
    focus();
  }

  // ---- attaching

  function addFile(f: AttachFile, url?: string) {
    if (f.kind === "file") {
      if (f.mention) draft.text = (draft.text ? draft.text.replace(/\s*$/, " ") : "") + f.mention + " ";
      return;
    }
    if (f.kind === "picture") draft.add({ kind: "picture", file: f, url });
    else draft.add({ kind: "file", file: f });
  }

  async function attachPaths(paths: string[]) {
    if (!paths.length) return;
    try {
      const got = await host.backend.attach(paths);
      got.forEach((f) => addFile(f));
    } catch (e) {
      note(String((e as Error).message ?? e), "error");
    }
  }

  async function attachFiles(list: File[]) {
    const max = caps?.attachment_max || 30 * 1024 * 1024;
    for (const f of list) {
      if (f.size > max) {
        note(`${f.name} is ${Math.round(f.size / 1048576)} MB; the most is ${Math.round(max / 1048576)} MB.`);
        continue;
      }
      try {
        const b64 = bytesBase64(new Uint8Array(await f.arrayBuffer()));
        const mime = f.type || "application/octet-stream";
        const got = await host.backend.attachData(f.name || "picture.png", mime, b64);
        // the window serves its thumbnail (preview); else the page's own copy
        addFile(got, isPicture(mime) && !got.preview ? URL.createObjectURL(f) : undefined);
      } catch (e) {
        note(String((e as Error).message ?? e), "error");
      }
    }
  }

  async function addPaste(text: string) {
    draft.pastes += 1;
    const label = `Pasted text ${draft.pastes}`;
    try {
      const got = await host.backend.attachData(`${label.toLowerCase().replace(/ /g, "-")}.txt`, "text/plain; charset=utf-8", textBase64(text));
      draft.add({ kind: "paste", file: got, label, lines: lineCount(text), size: new TextEncoder().encode(text).length });
    } catch (e) {
      note(String((e as Error).message ?? e), "error");
    }
  }

  async function pasteClipboard() {
    try {
      const items = await navigator.clipboard.read();
      for (const it of items) {
        const type = it.types.find((t) => isPicture(t));
        if (type) {
          const blob = await it.getType(type);
          await attachFiles([new File([blob], `picture.${type.split("/")[1]}`, { type })]);
          return;
        }
      }
      const text = await navigator.clipboard.readText();
      if (!text) return note("No picture or text found on the clipboard.", "info");
      if (isLongPaste(text) && caps?.pastes) await addPaste(text);
      else insert(text);
    } catch {
      note("No picture or text found on the clipboard.", "info");
    }
  }

  let capturing = $state(false);
  async function capture() {
    pops.attach?.hidePopover();
    capturing = true;
    try {
      const f = await host.backend.captureScreen();
      if (f.path) addFile(f);
    } catch (e) {
      note(String((e as Error).message ?? e), "error");
    } finally {
      capturing = false;
      focus();
    }
  }

  let editing = $state(false);
  async function openEditor() {
    if (editing) return;
    editing = true;
    try {
      draft.text = await host.backend.editText(draft.text);
    } catch (e) {
      note(String((e as Error).message ?? e), "error");
    } finally {
      editing = false;
      await tick();
      focus();
    }
  }

  function startShell(keep: boolean) {
    draft.mode = "shell";
    draft.keep = keep;
    if (draft.text.startsWith("!")) draft.text = draft.text.replace(/^!!?/, "");
    tick().then(focus);
  }

  function addMention(path: string, range?: string, detail?: string) {
    draft.add({ kind: "mention", path, name: path.replace(/\\/g, "/").split("/").pop() || path, range, detail });
  }

  function insert(s: string) {
    if (!ta) return;
    ta.setRangeText(s, ta.selectionStart, ta.selectionEnd, "end");
    draft.text = ta.value;
    caret = ta.selectionStart;
  }

  // ---- menus: picking

  async function pickSlash(i: number, complete = false) {
    const m = slashMatches[i];
    if (!m) return;
    const c = m.cmd;
    if (complete || c.needsArgs) {
      draft.text = `/${c.name} `;
      await tick();
      focus();
      return;
    }
    if (working && c.waits) return note("Kyro is working; stop it first (Esc).");
    const args = slashArgs ? slashText!.slice(slashName.length).trim() : "";
    draft.text = "";
    remember(`/${c.name}${args ? " " + args : ""}`);
    const ack = await runCommand(session, c, args);
    if (ack?.status === "refused") put({ text: `/${c.name}${args ? " " + args : ""}`, tray: [] });
  }

  function pickFile(i: number) {
    const r = fileRows[i];
    if (!r || !at) return;
    const range = splitRange(at.query).range;
    const token = mention(r.path, range) + " ";
    draft.text = draft.text.slice(0, at.start) + token + draft.text.slice(at.end).replace(/^\s/, "");
    const pos = at.start + token.length;
    tick().then(() => {
      ta?.setSelectionRange(pos, pos);
      caret = pos;
    });
  }

  // ---- keys

  let lastEsc = 0;

  function onkey(e: KeyboardEvent) {
    if (e.isComposing) return;
    const user = host.prefs?.keys;
    const plain = !e.ctrlKey && !e.altKey && !e.metaKey && !e.shiftKey;

    if (slashOpen) {
      if (e.key === "ArrowDown" || e.key === "ArrowUp") {
        e.preventDefault();
        const n = slashMatches.length || 1;
        sel = (sel + (e.key === "ArrowDown" ? 1 : -1) + n) % n;
        return;
      }
      if (e.key === "Tab" && plain && slashMatches.length) {
        e.preventDefault();
        if (slashArgs && slashChoices?.length) draft.text = slashChoices[0].label + " ";
        else void pickSlash(sel, true);
        return;
      }
      if (e.key === "Enter" && plain && !slashArgs && slashMatches.length) {
        e.preventDefault();
        void pickSlash(sel);
        return;
      }
      if (e.key === "Escape") {
        e.preventDefault();
        e.stopPropagation();
        menuShut = draft.text;
        return;
      }
    }
    if (mentionOpen && fileRows.length) {
      if (e.key === "ArrowDown" || e.key === "ArrowUp") {
        e.preventDefault();
        fileSel = (fileSel + (e.key === "ArrowDown" ? 1 : -1) + fileRows.length) % fileRows.length;
        return;
      }
      if ((e.key === "Tab" || e.key === "Enter") && plain) {
        e.preventDefault();
        pickFile(fileSel);
        return;
      }
    }
    if (mentionOpen && e.key === "Escape") {
      e.preventDefault();
      e.stopPropagation();
      menuShut = draft.text;
      return;
    }

    if (e.key === "Enter" && plain) {
      e.preventDefault();
      const i = ta!.selectionStart;
      if (i === ta!.selectionEnd && draft.text[i - 1] === "\\") {
        // "\" then Enter: a new line, as in any terminal
        ta!.setRangeText("\n", i - 1, i, "end");
        draft.text = ta!.value;
        return;
      }
      void send("now");
      return;
    }
    if ((e.key === "Enter" && e.altKey) || (e.ctrlKey && (e.key === "j" || e.key === "J")) || keyIs(e, "newline", user)) {
      if (e.key === "Enter" && e.shiftKey && !e.ctrlKey && !e.altKey) return; // the textarea's own new line
      e.preventDefault();
      insert("\n");
      return;
    }
    if (e.key === "Tab" && plain) {
      if (working && hasText && draft.mode === "message" && caps?.after_turn) {
        e.preventDefault();
        void send("after");
        return;
      }
      if (!draft.text && suggestion && draft.mode === "message") {
        e.preventDefault();
        useSuggestion();
        return;
      }
      return;
    }
    if (e.key === "ArrowRight" && plain && !draft.text && suggestion && draft.mode === "message") {
      e.preventDefault();
      useSuggestion();
      return;
    }
    if (keyIs(e, "mode", user)) {
      e.preventDefault();
      void cycleMode();
      return;
    }
    if (keyIs(e, "takeBack", user)) {
      e.preventDefault();
      void takeBack();
      return;
    }
    if (e.key === "ArrowUp" && plain) {
      if (!draft.text && queue.length && caps?.take_back) {
        e.preventDefault();
        void takeBack();
        return;
      }
      if (!draft.text.slice(0, ta!.selectionStart).includes("\n")) {
        e.preventDefault();
        void walk(1);
      }
      return;
    }
    if (e.key === "ArrowDown" && plain && draft.walk >= 0 && !draft.text.slice(ta!.selectionEnd).includes("\n")) {
      e.preventDefault();
      void walk(-1);
      return;
    }
    if (e.key === "Backspace" && plain && draft.mode !== "message" && ta!.selectionStart === 0 && ta!.selectionEnd === 0) {
      e.preventDefault();
      leaveMode();
      return;
    }
    if (e.key === "Escape") {
      escape(e);
    }
  }

  function leaveMode() {
    draft.mode = "message";
    draft.keep = false;
  }

  function useSuggestion() {
    if (!suggestion) return;
    draft.text = suggestion;
    tick().then(focus);
  }

  /** Esc: a menu closes; a turn or a compaction stops; a typed "/…" clears;
   * twice on an idle box, rewind. Never while a card or popover is open:
   * Esc is theirs then. */
  function escape(e: KeyboardEvent) {
    if (prompt || document.querySelector(":popover-open, dialog[open]")) return;
    if (working || compaction) {
      e.preventDefault();
      void stop();
      return;
    }
    if (draft.text.startsWith("/")) {
      e.preventDefault();
      draft.text = "";
      return;
    }
    if (draft.mode !== "message" && !draft.text) {
      e.preventDefault();
      leaveMode();
      return;
    }
    const now = Date.now();
    if (now - lastEsc < 700 && !draft.text) {
      e.preventDefault();
      lastEsc = 0;
      const rewind = findCommand(commandList, "rewind");
      if (rewind) void runCommand(session, rewind);
      return;
    }
    lastEsc = now;
  }

  function onwindowkey(e: KeyboardEvent) {
    if (e.defaultPrevented || e.isComposing || ended) return;
    const user = host.prefs?.keys;
    const inBox = e.target === ta;
    const elsewhereTyping = !inBox && e.target instanceof HTMLElement && (e.target.isContentEditable || /^(INPUT|TEXTAREA|SELECT)$/.test(e.target.tagName));
    const take = (f: () => void) => {
      e.preventDefault();
      f();
    };
    if (keyIs(e, "options", user)) return take(() => show("options"));
    if (keyIs(e, "attach", user)) return take(() => show("attach"));
    if (keyIs(e, "context", user)) return take(() => show("context"));
    if (keyIs(e, "history", user)) return take(() => show("history"));
    if (keyIs(e, "answerNow", user)) return take(() => void answerNow());
    if (keyIs(e, "editor", user)) return take(() => void openEditor());
    if (keyIs(e, "thinking", user)) return take(() => host.toggleThinking());
    if (e.key === "Escape" && !inBox && !elsewhereTyping) return escape(e);
  }

  // ---- text events

  function oninput() {
    if (!ta) return;
    caret = ta.selectionStart;
    if (draft.walk >= 0 && draft.text !== draft.history?.[draft.walk]) draft.walk = -1;
    if (draft.note && draft.note.level !== "error") draft.note = undefined;
    // "!" at the start of an empty box: the shell; "!!": kept from Kyro
    if (draft.mode === "message" && caps?.shell !== false && /^!{1,2}$/.test(draft.text) && !working) {
      startShell(draft.text === "!!");
      draft.text = "";
    } else if (draft.mode === "shell" && draft.text === "!" && !draft.keep) {
      draft.keep = true;
      draft.text = "";
    }
  }

  async function onpaste(e: ClipboardEvent) {
    const dt = e.clipboardData;
    if (!dt) return;
    const files = [...dt.files];
    if (files.length && caps?.attachments !== false) {
      e.preventDefault();
      await attachFiles(files);
      return;
    }
    const text = dt.getData("text/plain");
    if (text && caps?.pastes && isLongPaste(text) && draft.mode === "message") {
      e.preventDefault();
      await addPaste(text);
    }
  }

  // ---- drop

  let dragging = $state(false);
  let dragDepth = 0;
  let dropBox = $state({ left: 0, top: 0, width: 0, height: 0 });

  function hasFiles(e: DragEvent) {
    return !!e.dataTransfer && [...e.dataTransfer.types].includes("Files");
  }

  function ondragenter(e: DragEvent) {
    if (!hasFiles(e) || ended || prompt) return;
    e.preventDefault();
    dragDepth += 1;
    if (!dragging) {
      // the overlay covers the whole conversation column (design spec 6e),
      // not only the message box's zone: from under the session header
      // (where the conversation starts) to the column's foot
      const main = wrap?.closest("main") ?? wrap?.parentElement;
      const col = main?.getBoundingClientRect();
      const conv = main?.querySelector('[role="log"][aria-label="Conversation"]')?.getBoundingClientRect();
      if (col) {
        const top = conv && conv.top > col.top ? conv.top : col.top;
        dropBox = { left: col.left, top, width: col.width, height: col.bottom - top };
      }
      dragging = true;
    }
  }

  function ondragover(e: DragEvent) {
    if (!dragging) return;
    e.preventDefault();
    if (e.dataTransfer) e.dataTransfer.dropEffect = "copy";
  }

  function ondragleave() {
    if (!dragging) return;
    dragDepth -= 1;
    if (dragDepth <= 0) {
      dragDepth = 0;
      dragging = false;
    }
  }

  async function ondrop(e: DragEvent) {
    if (!dragging) return;
    e.preventDefault();
    dragging = false;
    dragDepth = 0;
    const dt = e.dataTransfer;
    if (!dt) return;
    const folders = [...dt.items].map((i) => i.webkitGetAsEntry?.()).filter((x) => x?.isDirectory);
    if (folders.length) note(`Only files can be attached. Pick files inside ${folders[0]!.name}.`);
    const files = [...dt.files].filter((f) => !folders.some((d) => d!.name === f.name));
    await attachFiles(files);
    focus();
  }

  // ---- what the box says

  // An ended session's box takes nothing: it says so, never "Ask Kyro…" (review ux q02).
  const placeholder = $derived(
    ended
      ? "This session has ended · Open it again to go on"
      : draft.mode === "shell"
      ? `Run a command in ${folderName}`
      : draft.mode === "goal"
        ? "What must be true when Kyro is done?"
        : draft.mode === "side"
          ? "Ask beside the work; nothing is kept"
          : editing
            ? onMac()
              ? "Waiting for your editor; the text comes back when you save and quit it (TextEdit: ⌘S, then ⌘Q)"
              : "Waiting for your editor; the text comes back when you save and close it"
            : capturing
              ? "Choose a part of the screen; it lands in the tray"
            : (suggestion ?? "Ask Kyro to do something · / for commands · @ to attach"),
  );
  const boxLabel = $derived(
    draft.mode === "shell" ? "Message: a command to run" : draft.mode === "goal" ? "Message: the goal" : draft.mode === "side" ? "Message: a side question" : "Message",
  );
  const effortShown = $derived(
    effortValue === undefined || effortValue === "default" ? "default" : (effortCtl?.options?.find((o) => o.value === effortValue)?.value ?? effortValue),
  );
  const flowing = $derived(mode === "bypass" && working && !prompt);
  const attachCount = $derived(draft.tray.length);
  const contextLabel = $derived(
    status?.context_max ? `Context: ${tokens(ctx.used)} of ${windowSize(ctx.max)} used, ${ctx.leftWords}` : "Context: not known yet",
  );
  const resets = $derived(resetsAt(status?.week_resets_at));
  const limitLine = $derived(limited ? `Weekly limit reached${resets ? " · resets " + resets : ""}` : "");
</script>

<svelte:window onkeydown={onwindowkey} {ondragenter} {ondragover} {ondragleave} {ondrop} />

<div class="composer" bind:this={wrap} style="anchor-name: --kdc-{uid}" data-testid="composer">
  {#if !docked}
    {#if bypassToast > 0}
      <!-- above the whole stack, at the card's right edge: never over the
           activity strip's Show thinking and Stop (ComposerStates board 8) -->
      <div class="toastrow">
        {#key bypassToast}
          <div class="bypass-toast kd-bypass-toast" role="status">
            <span class="diamond" aria-hidden="true">◆</span><span><b>Bypass on</b> · this session · tools run unasked</span>
          </div>
        {/key}
      </div>
    {/if}
    {#if draft.note}
      <div class={["note", draft.note.level]} role="status">
        <Icon name={draft.note.level === "error" ? "close" : draft.note.level === "warn" ? "warn" : "info"} size={16} />
        <span>{draft.note.text}</span>
        <button type="button" class="x" aria-label="Close this line" onclick={() => (draft.note = undefined)}><Icon name="close" size={12} /></button>
      </div>
    {:else if status?.state === "no_model"}
      <div class="note warn" role="status">
        <Icon name="warn" size={16} /><span>No model is chosen. Pick one in Options.{#if noModelWhy}<span class="sub">{noModelWhy}</span>{/if}</span>
      </div>
    {:else if limited}
      <div class="note limit" role="status">
        <Icon name="bench" size={16} />
        <span>{limitLine}<span class="sub">The turn that reached 100% was the last; messages wait for the reset.</span></span>
      </div>
    {/if}

    {#if !host.rightPanel}
      <WorkStrip {session} onopen={() => host.open("work")} />
    {/if}

    {#if compaction}
      <CompactionBar c={compaction} startedAt={live?.started_at} onstop={stop} />
    {:else if status?.state === "connecting"}
      <div class="connecting" role="status">
        <Icon name="spinner" size={14} class="kd-spin" />
        <span>Connecting to {status.provider || "the model server"}; your message goes as soon as it answers.</span>
      </div>
    {:else if working}
      <ActivityStrip
        text={stripText}
        speed={speed && (stripText === "Writing" || stripText === "Thinking") ? speed[2] : undefined}
        startedAt={live?.started_at}
        answerNow={!!live?.answer_now && !!caps?.answer_now}
        {answering}
        {stopping}
        showThinking={(host.prefs?.thinking ?? "collapsed") === "collapsed"}
        onthinking={() => host.toggleThinking()}
        onanswer={answerNow}
        onstop={stop} />
    {/if}

    {#if queue.length}
      <QueueStrip {queue} canTakeBack={!!caps?.take_back} ontakeback={takeBack} />
    {/if}

    <div class="cardwrap" style="anchor-name: --kdc-card-{uid}">
      {#if slashOpen}
        <div class="menu-slot">
          <SlashMenu
            id="kdc-slash-{uid}"
            matches={slashMatches}
            selected={sel}
            {working}
            grouped={slashName === ""}
            choices={slashChoices}
            onpick={(i) => pickSlash(i)}
            onhover={(i) => (sel = i)} />
        </div>
      {:else if mentionOpen}
        <div class="menu-slot files kd-pop">
          {#if fileRows.length}
            <FileRows id="kdc-files-{uid}" rows={fileRows} selected={fileSel} label="Project files matching {at?.query}" onpick={pickFile} onhover={(i) => (fileSel = i)} />
          {:else}
            <div class="looking">
              {#if looking}<Icon name="spinner" size={14} class="kd-spin" />Looking for files…{:else}No file matches “{at?.query}”.{/if}
            </div>
          {/if}
          <div class="sep" role="separator"></div>
          <span class="foot">Enter attaches · add #20-45 to attach only those lines · folders: pick files inside</span>
        </div>
      {/if}

      <div class={["frame", { slash: slashOpen, flowing, bypass: mode === "bypass", shut: ended }]}>
        {#if flowing}<span class="flow kd-flow" aria-hidden="true"></span>{/if}
        <div class="card" role="group" aria-label="Message">
          {#if draft.tray.length}
            <Tray
              items={draft.tray}
              onremove={(id) => {
                const it = draft.tray.find((x) => x.id === id);
                if (it?.kind === "picture" && it.url) URL.revokeObjectURL(it.url);
                draft.remove(id);
              }}
              onrange={(id, r) => {
                const it = draft.tray.find((x) => x.id === id);
                if (it && it.kind === "mention") it.range = r || undefined;
              }} />
          {/if}
          <div class="textrow">
            {#if draft.mode === "shell"}
              <span class="lead"
                ><Icon name="terminal" size={16} class="term" /><span class={["modechip", draft.keep ? "kept" : "shell"]}
                  >{draft.keep ? "Shell · not shown to Kyro" : `Shell · in ${folderName}`}<button type="button" aria-label="Leave shell mode" onclick={leaveMode}
                    ><Icon name="close" size={10} /></button
                  ></span
                ></span>
            {:else if draft.mode === "goal"}
              <span class="lead"
                ><span class="modechip goal"><Icon name="target" size={12} />Goal<button type="button" aria-label="Leave goal mode" onclick={leaveMode}><Icon name="close" size={10} /></button></span
                ></span>
            {:else if draft.mode === "side"}
              <span class="lead"
                ><span class="modechip kept">Side question · not kept<button type="button" aria-label="Leave the side question" onclick={leaveMode}><Icon name="close" size={10} /></button></span></span>
            {:else}
              <span class={["mark", { bypass: mode === "bypass" }]} aria-hidden="true">{mode === "bypass" ? "»" : "›"}</span>
            {/if}
            <label class="sr-only" for={ids.text}>{boxLabel}</label>
            <div class="field">
            {#if chips && runs}
              <div class="mirror" aria-hidden="true" bind:this={mirror}>{#each runs as r, i (i)}{#if r.at}<mark>{r.t}</mark>{:else}{r.t}{/if}{/each}{"\n"}</div>
            {/if}
            <textarea
              id={ids.text}
              data-message-box
              bind:this={ta}
              bind:value={draft.text}
              rows="1"
              {placeholder}
              readonly={editing}
              disabled={ended}
              aria-describedby="kdc-hint-{uid}"
              aria-controls={slashOpen ? `kdc-slash-${uid}` : mentionOpen ? `kdc-files-${uid}` : undefined}
              aria-activedescendant={slashOpen && slashMatches.length ? `kdc-slash-${uid}-${sel}` : mentionOpen && fileRows.length ? `kdc-files-${uid}-${fileSel}` : undefined}
              aria-autocomplete={slashOpen || mentionOpen ? "list" : undefined}
              spellcheck="true"
              onkeydown={onkey}
              {oninput}
              {onpaste}
              onclick={() => ta && (caret = ta.selectionStart)}
              onkeyup={() => ta && (caret = ta.selectionStart)}
              onscroll={() => mirror && ta && (mirror.scrollTop = ta.scrollTop)}></textarea>
            </div>
            {#if !draft.text && suggestion && draft.mode === "message" && !editing}
              <button type="button" class="tabhint" title="Use the suggestion" onclick={useSuggestion}><Kbd keys="Tab" />to use it</button>
            {/if}
            {#if draft.mode === "shell"}
              <span class="keep"><span id="kdc-keep-{uid}">Keep it from Kyro</span><Toggle checked={draft.keep} label="Keep it from Kyro" onchange={(v) => (draft.keep = v)} /></span>
            {/if}
          </div>
          <div class="controls">
            <button
              type="button"
              class={["attachbtn", { open: open === "attach" }]}
              popovertarget={ids.attach}
              aria-haspopup="dialog"
              aria-expanded={open === "attach"}
              aria-label={attachCount ? `Attach (${attachCount} attached)` : "Attach"}
              title="Attach (Ctrl U)"
              disabled={ended}>
              <Icon name="attach" size={18} />
              {#if attachCount}<span class="badge tnum" aria-hidden="true">{attachCount}</span>{/if}
            </button>
            <OptionsButton
              target={ids.options}
              open={open === "options"}
              {mode}
              model={status?.model_name || status?.model}
              effort={effortShown}
              goal={goalActive}
              planFirst={draft.planFirst}
              host={status?.host}
              state={status?.state ?? "starting"}
              {pulse} />
            {#if ultra}
              <button
                type="button"
                class="chip ultra"
                aria-label="Ultracode is on. Turn Ultracode off"
                title="Ultracode: extra passes, slower and smarter. Click to turn it off."
                onclick={() => session.send({ type: "set_control", name: "ultracode", value: false })}>
                <span class={["inner", { dim: thinkingOff }]}><UltraWave moving={working && !thinkingOff} />ULTRACODE{#if thinkingOff}<span class="off"> · thinking off</span>{/if}</span>
              </button>
            {/if}
            {#if uncensored}
              <button
                type="button"
                class="chip unc kd-pop"
                aria-label="Filters are off, replies are uncensored. Turn Filters back on"
                title="Filters off: replies are uncensored. Click to turn Filters back on."
                onclick={() => session.send({ type: "set_control", name: "filters", value: true })}>
                <span class="inner"><Icon name="triangle-up" size={10} />UNCENSORED</span>
              </button>
            {/if}
            <span class="grow"></span>
            {#if limited}<span class="waits">sends after {resets || "the reset"}</span>{/if}
            <button
              type="button"
              class={["ctx", { open: open === "context" }]}
              popovertarget={ids.context}
              aria-haspopup="dialog"
              aria-expanded={open === "context"}
              aria-label={contextLabel}
              title="Context (Ctrl I)">
              <Ring used={ctx.used} max={ctx.max} compactAt={status?.compact_at ?? 0} />
              {#if status?.context_max}<span class="figs tnum">{tokens(ctx.used)} / {windowSize(ctx.max)}</span>{/if}
            </button>
            <SendControls
              {uid}
              empty={!hasText || ended || editing}
              {working}
              mode={draft.mode}
              {stopping}
              afterTurn={!!caps?.after_turn}
              onsend={(how) => void send(how)}
              onstop={stop} />
          </div>
        </div>
      </div>
    </div>

    <div class="hints" id="kdc-hint-{uid}">
      {#if ended}
        <span>Nothing typed here is sent: the session has ended</span>
      {:else if slashOpen}
        <span>Enter runs it · Tab completes · Esc closes the list</span>
      {:else if mentionOpen}
        <span>Tab or Enter attaches · Esc closes the list · @"path with spaces" works too</span>
      {:else if draft.mode === "shell"}
        <span>Enter runs it · {draft.keep ? "the command and its output stay out of the conversation" : "Kyro sees the command and its output"}</span>
      {:else if draft.mode === "goal"}
        <span>Enter sets the goal · Kyro agrees the criteria with you first</span>
      {:else if draft.mode === "side"}
        <span>Kyro answers beside the work; nothing is kept</span>
      {:else if compaction}
        <span>Esc stops the compaction and nothing changes · messages you send wait for it</span>
      {:else if working}
        <span><span class={{ now: hasText }}>Enter: at its next step</span>{caps?.after_turn ? " · Tab: after this turn" : ""}{caps?.take_back ? " · Alt ↑ takes back" : ""}</span>
      {:else if draft.tray.some((x) => x.kind === "paste")}
        <span>Enter sends · the paste goes with the message as an attachment</span>
      {:else}
        <span>Enter sends · Shift Enter new line · / commands · @ attach · ! command</span><span class="right">Esc Esc rewinds</span>
      {/if}
    </div>
  {/if}

  <!-- popovers: in the top layer, anchored to the composer; their content loads when first opened -->
  <div
    bind:this={pops.options}
    id={ids.options}
    popover="auto"
    role="dialog"
    aria-label="Options for this session"
    class="pop options kd-popover"
    style="position-anchor: --kdc-card-{uid}; bottom: anchor(--kdc-{uid} top)"
    inert={closing === "options" && open !== "options"}
    aria-hidden={closing === "options" && open !== "options" ? "true" : undefined}
    ontoggle={(e) => toggleFor("options", e)}>
    {#if open === "options" || closing === "options"}
      {#await import("./popovers/OptionsPopover.svelte") then m}
        <m.default
          {session}
          {draft}
          bind:role={flyout}
          onclose={() => pops.options?.hidePopover()}
          onsetgoal={() => {
            draft.mode = "goal";
            pops.options?.hidePopover();
            tick().then(focus);
          }} />
      {/await}
    {/if}
  </div>
  <div
    bind:this={pops.attach}
    id={ids.attach}
    popover="auto"
    role="dialog"
    aria-label="Attach"
    class="pop attach kd-popover kd-thin-scroll"
    style="position-anchor: --kdc-card-{uid}; bottom: anchor(--kdc-{uid} top)"
    inert={closing === "attach" && open !== "attach"}
    aria-hidden={closing === "attach" && open !== "attach" ? "true" : undefined}
    ontoggle={(e) => toggleFor("attach", e)}>
    {#if open === "attach" || closing === "attach"}
      {#await import("./popovers/AttachPopover.svelte") then m}
        <m.default
          {session}
          model={status?.model_name}
          pictureMax={caps?.attachment_max}
          canShell={caps?.shell !== false && !working}
          onclose={() => pops.attach?.hidePopover()}
          onmention={addMention}
          onpaths={attachPaths}
          onclipboard={pasteClipboard}
          onpaste={addPaste}
          onshell={(keep) => {
            pops.attach?.hidePopover();
            startShell(keep);
          }}
          oneditor={() => {
            pops.attach?.hidePopover();
            void openEditor();
          }}
          oncapture={capture} />
      {/await}
    {/if}
  </div>
  <div
    bind:this={pops.context}
    id={ids.context}
    popover="auto"
    role="dialog"
    aria-label="Context"
    class="pop context kd-popover"
    style="position-anchor: --kdc-card-{uid}; bottom: anchor(--kdc-{uid} top)"
    inert={closing === "context" && open !== "context"}
    aria-hidden={closing === "context" && open !== "context" ? "true" : undefined}
    ontoggle={(e) => toggleFor("context", e)}>
    {#if open === "context" || closing === "context"}
      {#await import("./popovers/ContextPopover.svelte") then m}
        <m.default {session} light={look.resolved === "light"} onclose={() => pops.context?.hidePopover()} />
      {/await}
    {/if}
  </div>
  <div
    bind:this={pops.history}
    id={ids.history}
    popover="auto"
    role="dialog"
    aria-label="Messages you sent here"
    class="pop history kd-popover"
    style="position-anchor: --kdc-card-{uid}; bottom: anchor(--kdc-{uid} top)"
    inert={closing === "history" && open !== "history"}
    aria-hidden={closing === "history" && open !== "history" ? "true" : undefined}
    ontoggle={(e) => toggleFor("history", e)}>
    {#if open === "history" || closing === "history"}
      {#await import("./popovers/HistoryPopover.svelte") then m}
        <m.default
          {session}
          folder={folderName}
          onpick={(text: string) => {
            draft.text = text;
            pops.history?.hidePopover();
            tick().then(focus);
          }} />
      {/await}
    {/if}
  </div>
</div>

{#if dragging}
  <div class="drop kd-fade" style="left: {dropBox.left + 8}px; top: {dropBox.top + 8}px; width: {dropBox.width - 16}px; height: {dropBox.height - 16}px" aria-hidden="true">
    <Icon name="attach" size={28} />
    <span class="big">Drop to attach</span>
    <span class="small">Files and pictures · folders: pick files inside</span>
  </div>
{/if}

<style>
  .composer {
    position: relative;
    flex: none;
    padding: 8px 28px 12px;
    display: flex;
    flex-direction: column;
    gap: 6px;
  }
  @media (max-width: 720px) {
    .composer {
      padding: 8px 12px 10px;
    }
  }

  /* the box's own line, and the no model / limit notices */
  .note,
  .connecting {
    width: 100%;
    max-width: 760px;
    margin: 0 auto;
    display: flex;
    align-items: flex-start;
    gap: 8px;
    font: 400 13px/20px var(--font);
    color: var(--text-2);
  }
  .note > :global(svg) {
    margin-top: 2px;
  }
  .note.warn > :global(svg) {
    color: var(--warn);
  }
  .note.error > :global(svg) {
    color: var(--bad);
  }
  .note.info > :global(svg) {
    color: var(--text-2);
  }
  .note.limit > :global(svg) {
    color: var(--light);
  }
  .note > span {
    flex: 1;
    min-width: 0;
  }
  .sub {
    display: block;
    font-size: 12px;
    color: var(--text-3);
  }
  .note .x {
    width: 24px;
    height: 24px;
    border: 0;
    border-radius: 6px;
    background: transparent;
    color: var(--text-3);
    display: inline-flex;
    align-items: center;
    justify-content: center;
  }
  .note .x:hover {
    background: var(--surface-3);
    color: var(--text);
  }
  .connecting {
    align-items: center;
    height: 32px;
    color: var(--text);
    font-weight: 500;
  }
  .connecting > :global(svg) {
    color: var(--cyan);
  }

  /* the card and its frame (the frame's 1 px is the card's border; Bypass
     at work turns it into a flowing ring) */
  .cardwrap {
    position: relative;
    width: 100%;
    max-width: 760px;
    margin: 0 auto;
  }
  .frame {
    position: relative;
    padding: 1px;
    border-radius: var(--r-composer);
    background: var(--line);
    box-shadow: var(--shadow-composer);
    overflow: hidden;
  }
  .frame:has(textarea:focus) {
    background: var(--line-strong);
  }
  .frame.slash,
  .frame.slash:has(textarea:focus) {
    background: var(--cyan);
  }
  .flow {
    position: absolute;
    left: 50%;
    top: 50%;
    width: 200vmax;
    height: 200vmax;
    margin: -100vmax 0 0 -100vmax;
    background: conic-gradient(var(--orange), var(--pink), var(--purple), var(--orange));
  }
  .card {
    position: relative;
    border-radius: calc(var(--r-composer) - 1px);
    background: var(--surface-2);
    display: flex;
    flex-direction: column;
  }
  /* an ended session's box: drawn as one that takes nothing */
  .frame.shut .card {
    background: var(--surface-1);
    opacity: 0.62;
  }
  .frame.shut textarea {
    cursor: not-allowed;
  }
  .textrow {
    display: flex;
    gap: 10px;
    align-items: flex-start;
    padding: 12px 14px 4px;
  }
  .mark {
    font: 600 15px/24px var(--mono);
    color: var(--accent);
    flex: none;
  }
  .mark.bypass {
    color: var(--orange);
  }
  .field {
    flex: 1;
    min-width: 0;
    display: grid;
  }
  .field > * {
    grid-area: 1 / 1;
  }
  .mirror {
    font: 400 14px/24px var(--font);
    white-space: pre-wrap;
    overflow-wrap: break-word;
    color: transparent;
    max-height: 240px;
    overflow: hidden;
    pointer-events: none;
  }
  .mirror mark {
    color: transparent;
    background: var(--code-bg);
    border-radius: var(--r-chip);
    box-shadow: 0 0 0 1px var(--code-line);
  }
  textarea {
    min-width: 0;
    resize: none;
    border: 0;
    outline: 0;
    background: transparent;
    color: var(--text);
    font: 400 14px/24px var(--font);
    padding: 0;
    min-height: 24px;
    max-height: 240px;
    field-sizing: content;
    overflow-y: auto;
  }
  textarea:focus-visible {
    outline: 0;
  }
  textarea[readonly] {
    color: var(--text-3);
  }
  .tabhint {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    height: 24px;
    padding: 0 4px;
    border: 0;
    border-radius: 6px;
    background: transparent;
    font: 400 12px/24px var(--font);
    color: var(--text-3);
    white-space: nowrap;
    flex: none;
  }
  .lead {
    display: inline-flex;
    align-items: center;
    gap: 8px;
    flex: none;
    height: 24px;
  }
  .lead > :global(svg.term) {
    color: var(--ok);
  }
  .modechip {
    display: inline-flex;
    align-items: center;
    gap: 4px;
    height: 22px;
    padding: 0 2px 0 8px;
    border-radius: var(--r-status);
    font: 600 11.5px/22px var(--font);
    white-space: nowrap;
  }
  .modechip.shell {
    background: var(--ok-bg);
    color: var(--ok-text);
  }
  .modechip.kept {
    background: var(--surface-3);
    color: var(--text-2);
  }
  .modechip.goal {
    background: var(--info-bg);
    color: var(--light);
  }
  .modechip button {
    width: 20px;
    height: 20px;
    border: 0;
    padding: 0;
    border-radius: 4px;
    background: transparent;
    color: inherit;
    display: inline-flex;
    align-items: center;
    justify-content: center;
  }
  .keep {
    display: inline-flex;
    align-items: center;
    gap: 8px;
    height: 24px;
    flex: none;
    font: 400 12px/16px var(--font);
    color: var(--text-2);
    white-space: nowrap;
  }

  .controls {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 6px;
    padding: 4px 8px 8px;
  }
  .grow {
    flex: 1;
  }
  .attachbtn {
    position: relative;
    width: 32px;
    height: 32px;
    border-radius: var(--r-btn);
    border: 0;
    padding: 0;
    background: transparent;
    color: var(--text-2);
    display: inline-flex;
    align-items: center;
    justify-content: center;
    flex: none;
  }
  .attachbtn:hover,
  .attachbtn.open {
    background: var(--surface-3);
    color: var(--text);
  }
  .badge {
    position: absolute;
    top: 2px;
    right: 0;
    height: 16px;
    min-width: 16px;
    padding: 0 4px;
    border-radius: 8px;
    background: var(--cyan);
    color: var(--on-cyan);
    font: 700 10px/16px var(--font);
    text-align: center;
  }
  .chip {
    height: 28px;
    padding: 0;
    border: 0;
    background: transparent;
    display: inline-flex;
    align-items: center;
    flex: none;
  }
  .chip .inner {
    display: inline-flex;
    align-items: center;
    gap: 5px;
    height: 20px;
    padding: 0 7px;
    border-radius: var(--r-status);
    font: 600 11px/20px var(--font);
    letter-spacing: 0.02em;
    white-space: nowrap;
  }
  .ultra .inner {
    background: var(--ultra-bg);
    color: var(--purple);
  }
  .ultra .inner.dim {
    opacity: 0.6;
  }
  .off {
    font-weight: 500;
  }
  .unc .inner {
    background: var(--warn-bg);
    color: var(--warn-text);
  }
  .chip:hover .inner {
    filter: brightness(1.15);
  }
  .waits {
    font: 400 12px/16px var(--font);
    color: var(--text-3);
    white-space: nowrap;
  }
  .ctx {
    height: 32px;
    display: inline-flex;
    align-items: center;
    gap: 8px;
    padding: 0 10px 0 6px;
    border: 0;
    border-radius: var(--r-btn);
    background: transparent;
    color: var(--text-2);
    font: 500 12px/1 var(--font);
    flex: none;
  }
  .ctx:hover,
  .ctx.open {
    background: var(--surface-3);
  }
  @media (max-width: 980px) {
    .figs {
      display: none;
    }
  }

  .hints {
    width: 100%;
    max-width: 760px;
    margin: 0 auto;
    display: flex;
    flex-wrap: wrap;
    gap: 4px 14px;
    font: 400 12px/18px var(--font);
    color: var(--text-3);
  }
  .hints .right {
    margin-left: auto;
  }
  .hints .now {
    color: var(--text);
  }

  /* the slash and @ lists, above the card */
  .menu-slot {
    position: absolute;
    left: 0;
    right: 0;
    bottom: calc(100% + 6px);
    z-index: 20;
  }
  .menu-slot.files {
    right: auto;
    left: 40px;
    width: min(420px, calc(100% - 40px));
    background: var(--surface-2);
    border: 1px solid var(--line);
    border-radius: var(--r-pop);
    box-shadow: var(--shadow-pop);
    padding: 6px;
    display: flex;
    flex-direction: column;
    gap: 1px;
  }
  .looking {
    display: flex;
    align-items: center;
    gap: 8px;
    padding: 6px 10px;
    color: var(--text-2);
  }
  .sep {
    height: 1px;
    background: var(--line-soft);
    margin: 5px 4px;
  }
  .foot {
    padding: 0 10px 4px;
    font: 400 12px/16px var(--font);
    color: var(--text-3);
  }

  /* Bypass turned on: a toast above the composer's whole stack (the
     strips, the card), right-aligned with the card; it floats, so the
     conversation does not move for it. Shown as it is when nothing moves. */
  .toastrow {
    position: absolute;
    left: 28px;
    right: 28px;
    bottom: 100%;
    display: flex;
    justify-content: flex-end;
    max-width: 760px;
    margin: 0 auto;
    padding-bottom: 2px;
    pointer-events: none;
  }
  @media (max-width: 720px) {
    .toastrow {
      left: 12px;
      right: 12px;
    }
  }
  .bypass-toast {
    display: inline-flex;
    align-items: center;
    gap: 8px;
    height: 32px;
    padding: 0 12px;
    border-radius: 10px;
    background: var(--ultra-bg);
    border: 1px solid var(--line);
    box-shadow: var(--shadow-toast);
    font: 400 12.5px/1 var(--font);
    color: var(--text);
    white-space: nowrap;
  }
  .bypass-toast b {
    background: var(--bypass-grad);
    -webkit-background-clip: text;
    background-clip: text;
    color: transparent;
  }
  .diamond {
    color: var(--orange);
  }

  /* the popovers (Popover API): above the composer's whole stack (its
     style: bottom on the composer's top), their sides on the message card's
     (the default anchor), wherever the card sits in a wider column */
  .pop {
    position: fixed;
    inset: auto;
    margin: 0;
    bottom: anchor(top);
    left: anchor(left);
    max-height: calc(100vh - 160px);
    overflow: visible;
    padding: 0;
    border: 1px solid var(--line);
    border-radius: var(--r-pop);
    background: var(--surface-2);
    box-shadow: var(--shadow-pop);
    color: var(--text);
  }
  .pop.options {
    width: min(720px, anchor-size(width));
  }
  .pop.attach {
    width: min(380px, anchor-size(width));
    padding: 8px;
    overflow-y: auto;
  }
  .pop.context {
    left: auto;
    right: anchor(right);
    width: min(460px, anchor-size(width));
    overflow-y: auto;
  }
  .pop.history {
    width: min(440px, anchor-size(width));
    padding: 8px;
  }

  /* files dragged over the window */
  .drop {
    position: fixed;
    z-index: 50;
    border: 2px dashed var(--cyan);
    border-radius: 16px;
    /* the conversation dims under it, so its words never print over the overlay's */
    background: color-mix(in srgb, var(--cyan) 6%, color-mix(in srgb, var(--bg) 90%, transparent));
    display: flex;
    flex-direction: column;
    align-items: center;
    justify-content: center;
    gap: 8px;
    pointer-events: none;
    color: var(--cyan);
  }
  .drop .big {
    font: 600 16px/22px var(--font);
    color: var(--text);
  }
  .drop .small {
    font: 400 13px/18px var(--font);
    color: var(--text-2);
  }
</style>
