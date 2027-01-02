# Kyro Desktop: architecture

Kyro Desktop is its own app: the Kyro coding agent for the Windows (later
Linux) desktop. Kyro Code stays the terminal app. Kyro Desktop has its own
name, icon, window titles, installer, executable, Start menu entry, data
folder, sessions, sign-ins and servers, and never presents itself as Kyro
Code. It does everything Kyro Code does because it runs the same engine:
the Go packages of this repository, used as a library.

This document is the decision and the reasons. [CONTRACT.md](CONTRACT.md)
is the frontend/backend API; [PLAN.md](PLAN.md) is who builds what next.

## 1. The decision in ten lines

1. Two programs, one app: `kyro-desktop.exe` (the window: Wails v3, WebView2,
   Svelte 5) and `kyro-desktop-core.exe` (a session core, one process per
   open session).
2. The session core is `cmd/kyro` built with the `desktop` build tag: Kyro
   Code's own start (flags, settings, trust, extensions, the session's log,
   the agent) runs unchanged; only the screen is swapped.
3. Where Kyro Code calls `tui.Run` (the terminal screen), the core calls
   `tui.RunDesktop`: the same model without a screen, watched by the window
   through a view of remote control's mirror (`remote.View`).
4. So the window sees exactly what a Kyro console page sees (items, state
   parts, prompts) and drives the session with the same commands
   (send_message, run_command, set_control, answer, stop...), which run
   through the same functions as the keys: every command, setting, prompt,
   permission check and flow is the terminal's own code.
5. Window and core talk JSON lines on the core's stdin/stdout
   (`internal/desktop/wire`); the core folds changes and sends at most 30
   frames a second; idle, it sends nothing.
6. The window relays frames to the frontend as Wails events without
   re-encoding; the frontend's session store applies them (`reduce.ts`).
7. One core per session gives parallel sessions in many projects, crash
   isolation, and exactly Kyro Code's process model (one session, one
   folder, one set of jobs per process), with no refactor of its globals.
8. The app's identity is one value (`internal/product`): Kyro Code by
   default, unchanged; the desktop build sets Kyro Desktop (name, home
   folder `%APPDATA%\Kyro Desktop`, key store names, User-Agent, no
   self-update), and every user-visible string asks it.
9. The UI process links only light packages (12.6 MB): what it needs of the
   engine outside a session (reading saved conversations, searching and
   naming them, the import from Kyro Code) runs in the core's program, once
   per request (`kyro-desktop-core --desktop-tool`); the engine is in the
   core (40 MB); WebView2 is the system's. Idle CPU is about zero: no
   frames, no ticks while nothing changes and nobody looks.
10. Kyro Code is untouched in behaviour: the seams are a hook variable, a
    second view on the mirror, and a mode flag that only the desktop sets;
    its tests pass, and its build does not even compile the desktop files.

## 2. Why this and not something else

| Option | Verdict |
|---|---|
| Re-implement the app on `internal/agent` (as `cmd/kyro` does for `-p`) | No. The features live in `internal/tui` (37,000 lines: slash commands, settings, connect, sign-in, MCP, rewind, goal, bench, pickers). Re-implementing them would duplicate logic and drift from Kyro Code with every release. |
| Extract a shared "app core" out of `internal/tui` | No, not now. A large refactor of the terminal app's busiest package, with real risk of changing Kyro Code, for no capability the remote-control layer lacks. The remote-control layer already *is* that core's API: it was built so a page can do everything the screen does. |
| Spawn `kyro --rpc` and parse its JSON | No. RPC mode is a small subset (prompt, steer, abort, compact, new, answers): no settings, pickers, connect, sign-in, rewind, MCP management, workflow view. It also runs as Kyro Code (its home, its name). |
| Run the engine inside the window's process | No. The engine is one session per process by design (process-wide job table, browsers, language servers, the registry entry keyed by PID, `os.Chdir`, mirrored flag, terminal globals). One process could hold one session at a time, so switching projects would tear the engine down and parallel sessions would be impossible; a GUI process also has no console, so every console program the engine starts without its own flags (git, MCP servers, hooks, language servers) would flash a window. |
| **One core process per session, the engine's own start in it (chosen)** | The core is literally Kyro Code's composition root with the screen swapped, so behaviour is identical by construction. It is a console program started with `CREATE_NO_WINDOW`: it gets a console that is never shown, exactly like Kyro Code's background sessions (`internal/bg/detach_windows.go`), so nothing flashes. Sessions run in parallel; a crash takes one session, not the app. |

The cost of the chosen design is one extra process per open session (about
40-65 MB private memory idle) and a pipe protocol. Both are small: WebView2
alone takes three times that, idle sessions nobody looks at are ended after
`idleSessionMinutes` (their conversation saved, reopened on a click), and the
protocol is the console's own events, which already exist and are tested.

## 3. Processes

```
 kyro-desktop.exe  (GUI subsystem, single instance per home folder)
 ├─ Wails v3 app: window(s), frameless, own title bar
 ├─ ui.Desktop: the one service the frontend calls (api.Backend)
 ├─ sessions: one coreproc.Core per open session, frames relayed
 ├─ prefs.json, projects.json, notifications, dialogs, updates, import
 ├─ msedgewebview2.exe × 4-6 (browser, GPU, renderer, utility; the system's runtime)
 │     └─ frontend: Svelte 5 app, Sessions store, Backend (real or mock)
 │
 ├─ kyro-desktop-core.exe  -C <folder> [--resume <log>|-c] [--mode …] [--desktop-first <file>]
 │     console subsystem, CREATE_NO_WINDOW | CREATE_NEW_PROCESS_GROUP, hidden console
 │     stdin: commands (wire.In)  stdout: frames (wire.Out)  stderr: logs\desktop\<time>-<id>.log
 │     ├─ cmd/kyro start(): settings, trust, ext (MCP, skills, hooks, plugins), session log, agent
 │     ├─ tui.RunDesktop: the terminal model without a screen, a remote.View on its mirror
 │     ├─ /remote-control still works (console link beside the view)
 │     └─ the session's programs: shells, jobs, git, MCP servers, LSPs, browsers (share the hidden console)
 └─ kyro-desktop-core.exe  (another session, another folder or conversation) …
```

- The window is single instance per home folder (`Paths.InstanceID`): a
  second launch focuses the window and opens the folder it was given;
  `kyro-desktop --quit` closes a running one (every session ends as `/exit`
  ends it). A throwaway home (`KYRO_DESKTOP_HOME`, tests) has its own lock,
  so tests never meet the owner's app.
- A core ends when the window asks (`quit`), when its stdin closes (the
  window went away: it ends as `/exit` does, never left behind), or by force
  10 s after a quit it did not obey.
- Cores are not in a kill-on-close job: a crash of the window lets each core
  see its stdin close and save before it ends.

## 4. Packages and files

| Where | What | Kyro Code affected? |
|---|---|---|
| `internal/product` | The app's identity: `KyroCode` (default) and `KyroDesktop`; `Home()` | Only the default, identical values |
| `internal/config/config.go` | `Dir()` asks `product.Home()` | Same result for Kyro Code |
| `internal/remote/mirror.go`, `view.go` | The mirror's change queue works for the console link plus any number of views; a view's command results go to that view alone | No views in Kyro Code: the same ops, same order (its tests pass) |
| `internal/tui/desktop.go` | `RunDesktop`, `DesktopLink` (View, Command, Complete, Focus, Quit), the `Desktop` option, alerts to the window | Only with `Options.Desktop`, which only the core sets |
| `internal/tui/*` small edits | `rcOn()` = anything watches (link or view); `rcLinked()` = the console link, used where only remote control is meant (its command, chip, registry record, recording); `View`/`signals`/intro/reflow skip work in desktop mode; `alert` goes to the window | `rcOn() == rcLinked()` without a view: identical |
| `internal/desktop/wire` | The window/core protocol's frame types | Not used |
| `internal/desktop/core` | The core's side: hello (with its conversation), the pump (≤ 30 frames/s, 2 a second while the window does not show the session; blobs written once), the reader (commands, focus, quit, local files), the `open` frame for `/worktree new`, the `edit` frame (`/instructions` "Open in your editor": the window opens the file in the user's editor) | Not used |
| `internal/desktop/tool` | The engine's work for the window outside a session (`--desktop-tool`: conversations, search, rename, turns, import_offer, import; and in `cmd/kyro/desktop_setup.go` the CLI's own code for plugin, mcp, doctor, ports and engine_file, answering `ask` when the terminal would ask) | Not used |
| `internal/desktop/home` | What the window reads of the home folder without the engine: a project's sessions folder (the engine's slug, a test keeps them equal), the trusted list | Not used |
| `internal/tui/desktop_state.go` | The `desktop` state part and the `desktop.*` commands | Only with `m.desk` (the core) |
| `cmd/kyro/main.go` | `var runScreen = tui.Run`, called where `tui.Run` was | Same call |
| `cmd/kyro/desktop.go` (`//go:build desktop`) | Sets `product.KyroDesktop`, keeps the protocol's stdin/stdout, sends stray stdout to stderr, reads the first message from a file, sets `runScreen` | Not compiled without the tag |
| `desktop/` (own Go module) | The app: `main.go`, `internal/ui` (service, sessions, prefs, assets), `internal/coreproc`, `internal/api` (contract), `frontend/`, `build/` (icon, manifests, version info), `scripts/build.ps1` | Its own `go.mod`: Kyro Code's `go.mod` is untouched |

`desktop/go.mod` is a nested module (`github.com/sirxsniper/kyro-harness/desktop`)
that requires this repository's module through `replace ../`, and repeats its
`bubbletea => ../third_party/bubbletea` replacement (a dependency's replace
directives do not count). Wails and its dependencies are therefore never in
Kyro Code's module graph: Kyro Code's binary is byte-for-byte what it was.
`go vet ./...` and `go test ./...` at the root do not enter `desktop/`; the
desktop has its own (`cd desktop && go test ./...`), and the tagged core is
vetted with `go vet -tags desktop ./cmd/kyro ./internal/desktop/...`.

## 5. Data flow

### Start

1. `kyro-desktop.exe` starts: `ui.NewPaths` sets `product.KyroDesktop` and
   works out the home folder; the single-instance lock is taken; the window
   opens where it was (prefs.json), frameless, painted in the theme's
   background so it never flashes white.
2. The frontend calls `Boot()`: app info, prefs, projects, sessions already
   open, a folder to open.
3. `OpenSession({folder, conversation})` starts a core: `-C <folder>`,
   `--resume <path|id>` or `-c`, `--mode`, `--model`, `--effort`, `-w`,
   `--host`, `--sandbox`, the first message in a file. The core's start is
   Kyro Code's; its first frame is `hello`; then a `snapshot` with the
   transcript (a reopened conversation's history) and every state part; then
   the trust question, the connect step or the model picker as prompt items,
   exactly when the terminal would show them.

### Engine to screen

```
agent.Event ─► tui.Bridge ─► model (one loop) ─► rcEvent / rcState / rcWatchPrompts
   ─► remote.Mirror (items, state parts) ─► View queue (folds while waiting)
   ─► core pump: Take() at most every 33 ms ─► {"t":"events","events":[…]} on stdout
   ─► coreproc reader ─► ui.Desktop.frame (state, waited results, alerts)
   ─► Wails event "kd:frame" {session, frame} (raw JSON, not re-encoded)
   ─► frontend Sessions.take ─► reduce.apply ─► Svelte runes ─► the components
```

### Screen to engine

```
component ─► Session.send({type, …}) ─► Backend.command (Wails call)
   ─► ui.Desktop.Command ─► {"t":"cmd","cmd":{…},"files":{blob: path}} on stdin
   ─► core reader ─► DesktopLink.Command: View.Sent(id), bridge ◄ rcCmdMsg
   ─► model.rcCommand ─► the same functions as the keys (deliver, slash, setMode,
      answerPerm, answerAsk, picker onPick, stop, takeBack, answerNow)
   ─► Mirror.Ack routed to this view ─► command_ack event ─► Session.send resolves
```

`complete` (the @ list, the message history) is answered at once, off the
session's loop (`rcComplete` is made for that); `Backend.complete` waits for
its result.

### Files

Pictures and long texts in items are blobs (`{"blob": "<sha256>", "name",
"preview", "lines"}`). The core writes each once to `<home>\cache\blobs\<sha>`
as it sends the event that names it; the window serves them at
`/kd/blob/<sha>` (sniffed type, `nosniff`, HTML served as text). Files the
user attaches are local already: the window passes their paths with the
command (`files`), never copies them through the pipe.

## 6. How each feature area reaches the window

| Area (inventory) | How |
|---|---|
| Conversation: messages, replies, thinking, tool calls, diffs, notices, guidance, turn end with checks and changed files (U03, F07-F09) | Items: `user_message`, `assistant_message` (streamed by `item_append`), `reasoning`, `tool_call` (writing → running → done/error/denied/stopped, danger flags, unasked, diff, images), `notice`, `guide`, `turn_end`, `command_output`, `document`, `history`, `compacted` |
| Prompts: permission (B01), every-time guards, questions (B02), plan approval (B03), goal criteria (B04), checks change (B05), stop workflow (B06), trust (B07), first mode (B08), connect (B09-B10), sign-in (B11-B12), model pickers (B13-B15), replace goal (B16), rewind/fork (B17-B18), resume/rename/delete (B19), memory (B20), instructions (B21), MCP (B22), worktree (B23), remove server (B25), bench (B26), diff scope (B27), search (B28), settings sub-pickers (B29) | Prompt items `permission`, `question` (+ its `document`), `field`, `picker` (options, groups, actions = the picker's keys), answered with `answer`; `resolved` records who answered. These are the engine's own boxes, so their options and meanings are exactly the terminal's |
| Slash commands (C01-C47), skills, your commands | State part `commands` (name, description, group, aliases, choices, refused while working) and `run_command`. The composer turns a typed `/name args` into `run_command`; `send_message` never runs a command (it does run `!command` and `!!command`) |
| Model, mode, effort, Ultracode, Filter, subagents, subagent model, vision model (C38-C44, S01-S08) | State part `controls` and `set_control`, through the setters the pickers call (a model not loaded asks first, nothing loads without that answer) |
| Settings (S01-S35) | `/settings` is the engine's picker; the Settings window gets its rows structured (`desktop.settings`, built in S6) and opens a row's own picker or field (`desktop.setting`): the same code changes the same file. The terminal-only rows (screen layout, colours, background, status line's terminal parts) are hidden; the window's own (theme, palette, motion, font size, density, keys, notifications, close behaviour) are prefs |
| Skills from links, on and off; memory between conversations, its machines and switches (Settings › Skills, Memory) | The backend's `Skill`, `SkillList` and `Memory` (CONTRACT.md 4b), the core's program once per request, no session needed (below); a chat's own `skill install` and `memory` tool calls are tool items and prompts as any other; a session's loaded list is `desktop.extensions` |
| Sessions: new, resume, fork, rewind (+ note), undo, redo, name, export, search (C09-C24) | Commands and their pickers, inside the core. The rail and the sessions view list conversations from disk (`Projects`, `Conversations`); opening one starts a core with `--resume` or switches the running core with `/resume` |
| Background jobs and agents, workflow, task list, goal (F02-F06, F10, U09-U10) | Items with `view: "work"` (`agent`, `job`), `workflow`, `workflow_phase`, `todo`, `goal`; state parts `panels`, `live`, and `desktop.goal`; stopping one: `stop` with a target |
| Compaction, context, weekly allowance (F13, F29) | `status` (context used/max/compact_at, cache, week figures), `live.compaction`, `/compact`, `desktop.context` |
| Talk while it works (F11, I02) | `send_message` while working is told at the next step, `after_turn` keeps it for after the turn, `take_back` returns unread text; state part `queue` |
| Answer now, console model loading (K22, B14, F27) | `answer_now` (capability flag), the load prompt, `live.working.text` progress |
| Remote control to the console (C21, F22) | `/remote-control` runs in the core (its console link beside the view); its address, viewers and state come in `desktop.remote` (S6) |
| Alerts (F32, AL1-AL5) | The engine decides when (its rules: not while you look, not right after a key, at most every 15 s); the core sends an `alert` frame; the window shows its own notification as Kyro Desktop (S4) |
| Window title and taskbar (F33, AL7-AL8) | `desktop.title` (idle, working + phase, needs you, done) and `status.state`; the window sets its title and taskbar progress (S4) |
| Header machine figures (U01) | `status.machine`, sampled only by the session the user looks at (`focus`) |
| Worktrees (F21, C29) | `OpenSession({worktree})` = `kyro -w`; `/worktree` inside a session is handled by the window opening the new core (S6) |
| Host mode, sandbox (C17, S34) | `OpenSession({host, sandbox})` = `--host`, `--sandbox`; `/host` inside a session |
| Bench (C30, F12) | `/bench` and its items; it runs beside the conversation in the core |
| Copy, write in your editor, files (C18, K-keys, G) | `desktop.copy`, `EditText`, `Attach`, `AttachData`, `@` completion, `OpenPath` |
| Updates (F25) | The window's own (S5): Kyro Desktop's releases, never Kyro Code's updater (`product.Updates` is false in the core) |
| First run (F35) | The engine's own steps (trust, connect, model, first mode) as prompts, plus the window's welcome and the Kyro Code import offer (`ImportOffer`, read-only) |

### Skills and memory, shared with Kyro Code

Settings › Skills and Settings › Memory need no session: each request is
the core's program run once (`--desktop-tool skill` / `memory`,
`cmd/kyro/desktop_setup.go`), with the command line's own code (the import
engine `internal/skillimport`, the memory store `internal/memory`). The
window always names the folder (the project, else its own home), as that
program has no working folder of its own.

- **Imports.** A skill from a link is a bundle in the plugins folder
  `config.ImportsDir`: Kyro Code's (`~/.kyro/plugins`) when Kyro Desktop
  shares with it, its own otherwise. Kyro Desktop's switches
  (`skills_disabled`, `plugins_disabled`, `plugin_programs_on` with
  `plugin_programs_runs`, what each yes was for) stay its own: its programs
  switch never rewrites a shared bundle's `plugin.json` (Kyro Code's), and
  an update by either app that changes what runs takes both apps' yes away
  (the record's `runs`). A shared skill Kyro Code has off says so ("off in
  Kyro Code", read from Kyro Code's settings, never written). A bundle row's
  requests name its copy (`scope`: user, Kyro Desktop's own folder; shared,
  Kyro Code's; project), so Remove, Update and Go back act on the row the
  user chose, and Remove's inline confirm shows the engine's own question
  (the folder deleted, and for a shared one that Kyro Code loses it too). A
  skill of Kyro Code's own imported from Found goes into Kyro Desktop's own
  folder. A change applies to new conversations; an idle open session
  reloads it at once, a working one once its turn is over.
- **Questions.** `skill add`, `update`, `remove`, `rollback`,
  `programs_on` and `link` ask before they write. Each question has an id
  (what it shows and what its yes would do); the window answers by sending
  the request again with the ids answered in order (`asked`) and a pick
  list's (`picksFor`), so a source that changed between the question and
  the yes is asked again (CONTRACT.md 4b). A pick list says what it is for
  by its yes (Install, Update) and carries the engine's head above its rows
  (where they are from with the commit; an update's changes): a pick of
  skills that only add instructions is the install question itself, one
  with programs is asked again with what they run.
- **Memory.** One store (`config.MemoryRoot`): `user/` (yours, every
  project, both apps), `<project-slug>/` (a project's), `hosts/` (the
  machines Kyro worked on, with what it ran). Kyro Desktop uses Kyro Code's
  (`~/.kyro/memory`) when sharing (`share_with_kyro_code`, on by default)
  and Kyro Code's home is there; never when it runs on a portable or test
  home with `KYRO_DESKTOP_HOME` and no `KYRO_HOME`. The first start of 0.1.3
  merges Kyro Desktop's own notes into the shared store once. Memory is not
  in the system prompt (one fixed paragraph says how to use the `memory`
  tool), so the section's changes need no reload; each session's core takes
  its memory folder once, as it starts.
- **First run.** The import offer says `memory_shared` when it is the same
  memory, and counts Kyro Code's imports apart (`plugins_shared`): neither
  is copied, and the form says so.

## 7. Threading

- **Core.** The bubbletea loop owns the model, as in Kyro Code. The agent's
  goroutines reach it through the bridge's ordered queue. The pump goroutine
  takes the view's changes under the mirror's mutex; the reader goroutine
  puts commands into the bridge queue; `Complete` runs off the loop. Nothing
  else touches the model.
- **Window.** Wails owns the UI thread. One reader goroutine per core turns
  lines into events (`app.Event.Emit` is safe from any goroutine). The
  service's state is under one mutex; prefs are written 400 ms after the last
  change. No method blocks on a core except `Complete` (3 s at most).
- **Frontend.** One JS thread. A frame's events are applied together, so
  Svelte renders once per frame; at most 30 frames a second per session; only
  the shown session's components exist.

## 8. Streaming without weight

- The mirror folds while the window has not taken: appends to one field of
  one item become one growing op; updates of one item merge. A reply streamed
  in thousands of pieces reaches the window as a few appends.
- The pump sends at most one frame every 33 ms per session (`Options.Every`);
  nothing changes, nothing is sent. S6 slows a session nobody looks at to one
  frame every 500 ms (it says `focus false`).
- The window does not decode frames beyond a cheap look for `state`,
  `command_ack` and `alert`; the frontend gets the raw JSON.
- The frontend's store mutates in place (Svelte 5 `$state` proxies), renders
  per frame, and the conversation list is windowed for long sessions (F1).
- While a reply's words stream in, the looping decorations (spinners,
  shimmer, the wordmark's band, the tile's light, Bypass's ring) rest
  (`:root[data-flowing]`, lib/ui/flowing.ts) and move again 400 ms after the
  words stop. A running loop keeps WebView2's compositor drawing at the
  screen's rate whatever its steps: on a 240 Hz screen 240 draws and 60
  presents a second while a reply streamed, against 31 of each with them
  resting.
- Hardware figures, the 250 ms state timer and the model list refresh only
  run while the window watches and (for the first two) while the session is
  shown or working (S6).

## 9. Resource budget

Measured on the scaffold (one session, idle, no model; Windows 11, 2026-12-26):

| Process | Private MB | Working set MB | CPU in 10 s |
|---|---|---|---|
| kyro-desktop.exe | 54 | 33 | 0 ms |
| kyro-desktop-core.exe | 66 | 41 | 16 ms |
| msedgewebview2.exe × 6 | 181 | 327 | 32 ms |
| **Total** | **301** | **400** | **48 ms (0.5 % of one core)** |

Targets the next phases keep (PLAN.md, d, says how they are measured):

| Budget | Target |
|---|---|
| Idle CPU, window in the background, sessions idle | < 0.2 % of one core in total |
| Idle CPU, window in front, one idle session | < 0.5 % of one core |
| Streaming a reply at 1,000 tok/s | < 10 % of one core in total; ≤ 30 frames/s; < 8 ms script+render per frame |
| Private memory, one idle session | ≤ 320 MB in total (window ≤ 60, core ≤ 80, WebView2 ≤ 200) |
| Each more idle session | ≤ 80 MB; ended after `idleSessionMinutes` (30) unseen and idle |
| Download | window 10.5 MB + core 40 MB; installer ≤ 22 MB (LZMA) |
| Start | window painted ≤ 600 ms from launch (warm), first session's hello ≤ 300 ms after OpenSession |
| Frontend bundle | ≤ 250 KB gzip for the first screen; the mock never in production builds (dynamic import, F1) |

## 10. Identity and data folder

`product.KyroDesktop` (set by the core's tag file and by the window's
`ui.NewPaths`):

| Thing | Kyro Code (unchanged) | Kyro Desktop |
|---|---|---|
| Name in every user-visible string | Kyro Code | Kyro Desktop |
| The model's first line | "You are Kyro, a coding agent in the user's terminal" | "… in the Kyro Desktop app on the user's computer" |
| Home folder | `~/.kyro` (`$KYRO_HOME`) | `%APPDATA%\Kyro Desktop` (`$KYRO_DESKTOP_HOME`); Linux later `~/.config/kyro-desktop` |
| Keys (servers' API keys, the optional Exa key web search falls back to) and MCP sign-ins | Credential Manager `kyro-harness:<name>` (for `~/.kyro`; keys.json for another `KYRO_HOME`) | Credential Manager `Kyro Desktop/<name>` for `%APPDATA%\Kyro Desktop` (keys.json for another `KYRO_DESKTOP_HOME`, the portable app's `Kyro Desktop Data` among them); Keychain/Secret Service `kyro-desktop` |
| Kyro account sign-ins | `~/.kyro/signin/<server>.json` | `<home>\signin\<server>.json`; never in the key store. Kyro sets no permissions on Windows: the file is as private as its folder (only the installed app's is in the user's profile) |
| User-Agent | `kyro-harness/<v> (Windows)` | `kyro-desktop/<v> (Windows)` (made again when the core sets the app) |
| Device name on the console | `<computer>, Windows 11` | `<computer>, Kyro Desktop on Windows 11` |
| The model's first line | in the user's terminal; `~/.kyro/…` | in the Kyro Desktop app on the user's computer; the home's real path |
| Words to the user | as they are | `product.Say`: Kyro Code → Kyro Desktop, `kyro login` → the `/connect` sign-in, on every notice, refusal and picker the window shows |
| `kyro --kill`, `kyro ps` | its own processes | a desktop-tagged core is never taken for Kyro Code (its build's `-tags`), nor the other way round |
| Updates | Kyro Code's releases | the window's own (S5); the core never updates itself |
| Process registry (`kyro ps`) | `~/.kyro/run` | the Desktop home's `run`, so `kyro --kill` never touches Kyro Desktop and the other way round |

Inside the home folder the engine keeps what Kyro Code keeps in `~/.kyro`
(settings.json, KYRO.md "your instructions", sessions, snapshots, memory,
commands, skills, agents, guides, plugins, logs, tmp, the Kyro account
sign-ins in `signin\`, and `keys.json` where the key store is not used).
The window's own files are under `desktop\` (prefs.json with its key
bindings, projects.json) and
`logs\desktop\`, the blob cache under `cache\blobs\`, files handed to a
session under `tmp\desktop-attach\`. WebView2's data is machine-local, in
`%LOCALAPPDATA%\Kyro Desktop\WebView2`. Project files (KYRO.md, AGENTS.md,
`.kyro/…`) are the project's and are shared with Kyro Code, unchanged.

The window's key bindings live in prefs.json, not in the home's
`keybindings.json`: that file is the engine's (the terminal's keys), which
the core reads; the design spec's "Import from Kyro Code" copies the
matching actions.

The first run may offer to copy Kyro Code's servers, keys and files
(`ImportOffer`, `Import`): offered, never silent, and ~/.kyro is only
read. Kyro account sign-ins are not copied (a refresh token shared by two
apps would sign one out): Kyro Desktop signs in on its own. Open item for the owner (console side, out of this repository): the
console's OAuth client id stays `kyro-harness`, so the console lists the
device's sign-in under Kyro Code's client until it registers a
`kyro-desktop` client; the remote-control chat list says "Kyro Code" too.

### What says Kyro Code inside the engine (S1, done)

The strings a desktop session can show ask `product.Name()` (onboard,
remote control, remote models, MCP, worktree, header, permission rules,
MCP sign-in pages, the shell's stop line, bg) and every notice, refusal,
picker title and note goes through `product.Say`, which for Kyro Code
returns the text unchanged (tests pin it) and for Kyro Desktop names
Kyro Desktop and the window's sign-in. Left as they are: the CLI's own
words (`cmd/kyro`: `kyro ps`, `kyro --kill`, help; never run in a core),
headless background sessions (`kyro --rc`, Kyro Code only), the bench's
marker for Kyro Code's own start screen, and one model-facing line in
`internal/agent/answerschema.go` (not this package's file).

## 11. Security

- The frontend draws untrusted text (model output, tool output, file
  contents): Markdown is rendered without raw HTML, links open only through
  `OpenExternal` (http, https, mailto), and the page has a strict CSP
  (`index.html`).
- Every bound method checks its input; a session id must be a running one;
  `OpenPath` opens files, never runs them (S4 keeps it that way).
- Blobs are served by SHA-256 only, `nosniff`, HTML as text.
- WebView2's debugging port opens only with a throwaway home and
  `KYRO_DESKTOP_CDP_PORT` (tests); the installed app never opens one, and
  Wails blocks WebView2's environment overrides.
- Cores get the environment the window started with (before Wails blanked
  WebView2's variables), as a terminal would give it.
- The engine's own permission checks decide every tool call; the window only
  shows the prompts and sends the user's answers, exactly as the console's
  page does.

## 12. Out of scope, and why

| Kyro Code has | Kyro Desktop | Why |
|---|---|---|
| `/terminal-setup`, Shift+Enter in terminals, colours and background detection, classic layout (screen layout), sixel/kitty pictures, terminal title escapes and OSC progress, the cell-drawn logo | Not offered | Terminal mechanics. The window has real keys, pictures, title, taskbar progress and its own motion (design spec 9) |
| `/hotkeys` and `keybindings.json` | The window's own key table (Settings › Keys), import from Kyro Code | Different actions and keys |
| `/exit`, `/quit` | Close session, close window, Quit | Window actions |
| `/copy` | Copy buttons and `desktop.copy` | The clipboard is the window's |
| CLI subcommands: `update`, `uninstall`, `setup`, `doctor`, `version`, `ps`, `logs`, `stop`, `--kill`, `bg`, `wait`, `sessions`, `diff`, `plugin`, `mcp`, `login`, `logout`, `worktree` | Their functions where they matter in a window: sessions view, MCP servers and plugins in Settings, the changes view, sign-in in Settings › Servers, background tasks as sessions | Programs and scripts use Kyro Code; the window covers the interactive uses |
| `kyro -p`, `--output`, `--rpc`, `--rc` from a shell | Not offered | Headless modes for programs: that is Kyro Code's job |
| The worktree question in the terminal after the screen closes | A dialog in the window (S6) | No terminal after the session |
| Kyro Code's self-updater | Kyro Desktop's own updater | Its own releases |
| Linux builds | Later | The design is the same (WebKitGTK; the core needs no hidden console there). macOS is built, signed ad hoc, by `macos-build.yml` (MACOS.md) |
