# Kyro Desktop: work plan

The architecture is decided ([ARCHITECTURE.md](ARCHITECTURE.md)) and the
contract written ([CONTRACT.md](CONTRACT.md)). What exists now (branch
`kyro-desktop`, worktree `D:/Projects/kh-wt/desktop`):

- The engine seam: `remote.View`, `tui.RunDesktop`, `product`, the core
  (`cmd/kyro` with `-tags desktop`, `internal/desktop/core`, `wire`).
- The app: `desktop/` (Wails v3 window, `ui.Desktop` with sessions, prefs,
  window place, single instance, blobs, the icon), the contract (Go + TS +
  test), the mock backend, the session store, a first shell.
- Proven: the core answers over its protocol (hello, snapshot, prompts,
  commands with their results, quit); the real window shows a session live
  (trust question, answered from the window, then the connect step), closes
  cleanly with `--quit`, and keeps its place.

Phase 2 (now): two backend agents in parallel, `services` and `harness`.
Phase 3 (after): four or five frontend agents. Phase 4: E2E in the real
window with the fake model server, then live runs on real models.

## Rules for every agent

- Work only in `D:/Projects/kh-wt/desktop` (branch `kyro-desktop`). Commit
  small, plain-words messages, with
  `GIT_AUTHOR_NAME="Daniel Cojocaru" GIT_AUTHOR_EMAIL=daniel.cojocaru@exeo.io GIT_COMMITTER_NAME="Daniel Cojocaru" GIT_COMMITTER_EMAIL=daniel.cojocaru@exeo.io git commit -m "…"`.
  No `Co-Authored-By` or any trailer. Never push.
- Go: `export PATH=/c/Users/xSniper/sdk/go1.27.5/go/bin:$HOME/go/bin:$PATH`
  in every bash call. wails3 is in `~/go/bin`.
- Edit only the files your package owns (below). Need a change in another
  agent's file? Write it in your final report instead; do not edit it.
- Kyro Code must build and behave exactly as before: `go vet ./...` and its
  tests pass at the root. Run Go tests with a throwaway home:
  `KH=$(mktemp -d /d/temp/kd-XXXX); KYRO_HOME=$KH KYRO_DESKTOP_HOME=$KH KYRO_KILL_SCOPE=$KH go test …; rm -rf $KH`.
  Desktop: `cd desktop && go vet ./... && go test ./...`; the tagged core:
  `go vet -tags desktop ./cmd/kyro ./internal/desktop/...`.
- Never touch `C:/Users/xSniper/.kyro` or the real `%APPDATA%\Kyro Desktop`
  or `%LOCALAPPDATA%\Kyro Desktop`: every run of the app or a core sets
  `KYRO_DESKTOP_HOME` to a throwaway folder (and unsets `KYRO_HOME`).
- Ports: never 8080, 8090, 8091, 8092, 8888, 18080; take free ones
  (`net.Listen("tcp", "127.0.0.1:0")`). Stop only processes you started
  (the app with `kyro-desktop.exe --quit` and the same `KYRO_DESKTOP_HOME`;
  a core by closing its stdin).
- Phase 2: no GPU work, no live model calls; fake or scripted model servers
  only. Another build may run on this PC: run long builds and tests in the
  background or with timeouts.
- Build: `pwsh desktop/scripts/build.ps1` (frontend, window, core into
  `desktop/bin`). The window finds the core next to it, or at
  `KYRO_DESKTOP_CORE`.
- Drive the real window: `KYRO_DESKTOP_HOME=<throwaway>`
  `KYRO_DESKTOP_CDP_PORT=<free port>` `kyro-desktop.exe <folder>`, then CDP on
  `127.0.0.1:<port>` (Playwright `chromium.connectOverCDP`). Wails ignores
  `WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS`; this variable is the way, and only
  with a throwaway home.

## (a) Phase 2: backend

### Agent `services`: every backend method and event

Owns (only these; new files inside these folders are its own):

- Engine identity: `internal/product/**`; the identity sweep in
  `internal/config/{config.go,keys.go,keys_windows.go,keys_other.go,hold.go}`,
  `internal/provider/useragent.go`, `internal/signin/**` (device name, the
  client's label), `internal/agent/prompt.go` (+ `customagents.go`,
  `agent.go` only for the home folder's name in text), `internal/commands/commands.go`
  (same), `internal/bg/**`, `internal/permission/{checkrule.go,commands.go,paths.go,shell.go}`
  (names and the home folder only), `internal/mcpauth/flow.go`,
  `internal/ext/{proc_unix.go,proc_windows.go,signin.go}`,
  `internal/tools/{shell.go,leave.go,restore.go}` (words only),
  `internal/bench/speed.go`, `internal/session/{lock.go,remote.go}` (words
  only), `internal/flock/flock.go`, `internal/worktree/worktree.go` (words
  only), `internal/remote/{proto.go,link.go,view.go}`.
- Engine, desktop mode: `internal/tui/desktop*.go` (new files for the
  desktop's commands, state part and window hooks), and the small hook edits
  these need in `internal/tui/{remote.go,remote_input.go,remote_state.go,remote_items.go,remote_prompts.go,settings.go,notify.go,title.go,sidebar.go,model.go,headless.go,updates.go,signin.go,mcpsignin.go,ext.go,plugins.go,fullscreen.go,header.go,onboard.go,mcp.go,remote_models.go,worktree.go}`
  (words via `product`, hooks guarded by `m.desk != nil` / `m.o.Desktop`).
- `internal/desktop/**`, `cmd/kyro/desktop.go`, and in `cmd/kyro/main.go`
  only new hook variables (the CLI's own words stay Kyro Code's).
- The app: `desktop/main.go`, `desktop/internal/ui/**`,
  `desktop/internal/coreproc/**`, `desktop/internal/api/**`, `desktop/go.mod`,
  `desktop/go.sum`.
- The contract's frontend side during phase 2:
  `desktop/frontend/src/lib/contract/**`, `desktop/frontend/src/lib/backend/{wails.ts,index.ts,mock/core.ts,mock/index.ts,mock/scenarios/{commands.ts,conversation.ts,index.ts}}`,
  `desktop/frontend/src/lib/session/**`.
- `docs/desktop/CONTRACT.md` (keep it true), `docs/desktop/ARCHITECTURE.md`
  (sections it changes).

Work, in this order (each its own commits, each with tests):

- **S1 Identity sweep.** `product.Identity` grows what is needed (key store
  naming `Kyro Desktop/<name>` per the design spec with Kyro Code's
  `kyro-harness:<name>` unchanged; the credential store used for the
  Desktop's real home; User-Agent `kyro-desktop/<v> (<system>)` computed
  when used, not at package init; device name `<computer>, Kyro Desktop on
  Windows 11`; registry identity: `bg.Identify` accepts the core build for
  the Desktop's registry, and Kyro Code's never takes a desktop-tagged
  binary for Kyro Code). Every user-visible "Kyro Code" in the engine asks
  `product.Name()`; words naming the CLI (`kyro login`, `kyro --rc`, `kyro
  -c`) or terminal keys ask `product.Terminal()` and get desktop words
  ("Settings › Servers", "Open it again", the window's keys). The system
  prompt's first line and home folder name come from the identity. Tests:
  with `product.KyroCode` every string is character for character what it
  was (golden tests on the prompt and a sample of messages); with
  `product.KyroDesktop` none says Kyro Code (a test greps the core's
  strings).
- **S2 Projects, conversations, files.** `projects.go` (projects.json in
  `Paths.Own`, pinned, lastOpened, missing, trusted from the engine's list,
  git branch read cheaply, recent conversations; a session opening adds its
  folder; `kd:projects` on change), conversations with a cache by file size
  and mtime (session.List reads whole files: never block Boot on it),
  rename and delete through the engine's own code (export small helpers in
  `internal/session` if needed, owned here), search; `attach.go` (sha256,
  copy into the blob cache for previews, picture/text/file kinds, size
  limits as the engine's `attachable`), `AttachData` (into `Paths.Attach`);
  portable mode in `paths.go` (a `portable` file next to the exe makes the
  home `<exe dir>\Kyro Desktop Data`).
- **S3 First run and import.** `ImportOffer`/`Import`/`DeclineImport`:
  read Kyro Code's `~/.kyro` (settings.json servers, keys from its store
  through `product.KyroCode`'s naming, Kyro sign-ins from its signin store,
  KYRO.md, commands, skills, agents, guides, plugins, MCP servers, memory),
  write into the Desktop's home through the engine's own save paths. Never
  write under `~/.kyro` (a test makes a fake ~/.kyro in a throwaway folder
  and checks it is byte for byte unchanged after an import).
- **S4 The system.** `OpenPath` (editor detection: prefs.editor, VS Code,
  Cursor, Zed, Notepad++, the default app; reveal in Explorer; never run a
  file), `PickFiles`, `PickSave`, `EditText` (Notepad on Windows, waits for
  it to close), notifications from `kd:alert` (Wails' notifications service
  or the shell's notify icon, as Kyro Desktop, click → `kd:open`), per
  `prefs.notify` and the window's focus; the window title and taskbar
  progress from each session's `desktop.title` and `status.state`
  (`Working · <session> — Kyro Desktop`, …, design spec 1);
  `closeWhileWorking` (ask: the frontend asks; background: hide the window,
  tray icon with Show / Quit; stop); `Window("new")` (another window, same
  sessions); idle sessions ended after `idleSessionMinutes` unseen and idle.
- **S5 Updates.** Kyro Desktop's own releases on GitHub
  (`sirxsniper/kyro-harness`, tags `desktop-v*`, assets
  `KyroDesktop-Setup-x64.exe`, `KyroDesktop-x64.exe`), checked at
  start and every 6 h, `kd:update`, download with progress, verify size and
  SHA-256 from the release's checksums file, run the per-user installer
  silently after the sessions end, restart. Off for dev versions and
  isolated homes.
- **S6 The core's desktop side.** In `internal/tui/desktop_*.go`: the
  `desktop` state part (remote, git, changed, pictures, goal, title, tip);
  `desktop.changes`, `desktop.pictures`, `desktop.copy`, `desktop.settings`,
  `desktop.setting` (factor `cmdConfig`'s rows into a function both use, the
  terminal's picker unchanged), `desktop.context`; the desktop view may run
  `/remote-control` and `/worktree` (the page's refusal list stays for the
  console); `/worktree` and anything that would restart into another folder
  sends a frame the window turns into a new session; focus-based pump rate
  in `internal/desktop/core` (33 ms looked at, 500 ms not); in desktop mode
  the 250 ms state timer, hardware sampling and model list refresh run only
  while the session is looked at or working; the first message waits for
  trust and connection (it already goes through `FirstMessage`).
- **S7 Sessions, robust.** A core that crashes: `kd:session` ended with
  why/code and its log's last lines; quit and close with the busy check
  (already) and a 10 s grace; `Boot` with `open` from the command line and
  from a second instance; the core's stderr log kept 7 days; the blob cache
  trimmed (older than 14 days, not named by a live session); `Complete`
  timeouts; the window's own log (`logs\desktop\desktop.log`, warnings and
  errors, no message text, no keys).

Status (services, 2026-12-26): S1-S7 built, each with tests (see the
Requests and notes at the end).

Done when: every `api.Backend` method works against a real core (S2-S7),
`TestContractMatchesTypeScript` passes, the mock answers the same shapes,
Kyro Code's tests pass at the root, and `go vet` passes in all three ways.

### Agent `harness`: the fake model server and the tests that drive the real app

Owns (only these):

- `desktop/test/**` (Go packages of the desktop module: `fakemodel/`,
  `coretest/`, helpers; no `go.mod` of their own).
- `desktop/e2e/**` (its own `package.json` with Playwright; it never edits
  the frontend's `package.json`), `desktop/scripts/{e2e.ps1,measure.ps1,package.ps1,fakemodel.ps1}`,
  `desktop/build/installer/**`, `docs/desktop/TESTING.md`.

Work:

- **H1 Fake model server** (`desktop/test/fakemodel`, also a command
  `desktop/test/fakemodel/cmd/fakemodel` with `-addr 127.0.0.1:0 -script
  <file>` printing its address): OpenAI-compatible
  (`/v1/models`, `/v1/chat/completions` streaming SSE and not, tool calls
  streamed in pieces, `reasoning_content` deltas, usage, errors 400/413/429/500,
  slow first token, drops mid-stream), Anthropic Messages (`/v1/messages`
  streaming with thinking and tool_use blocks), model capability profiles
  (tools or not, vision or not, reasoning or not, context size), and
  scripts: JSON files that say, for a user message matching a pattern, what
  to stream (reasoning, text, tool calls with arguments, waits, errors) and
  what to expect back (the tool results the engine sends). It records every
  request for assertions. It never listens on a reserved port.
- **H2 Core tests** (`desktop/test/coretest`, Go): build the core
  (`go build -tags desktop ./cmd/kyro` into a temp dir once per run), start
  it with a throwaway home whose settings.json points at the fake server
  (written as the engine writes it; keys in that home's keys.json, never the
  real store), talk the wire protocol directly: trust, connect, a turn with
  streaming (assert the folding: few appends), a tool call needing
  permission (answer once/always/no), Bypass with the always-ask guards,
  `/settings` → `desktop.settings` → `desktop.setting`, `/model` picker,
  rewind, /new, /resume, stop mid-turn, take_back, queue (told/after_turn),
  compaction (fake big usage), models without tools, without vision (a
  picture sent → the vision model path), without reasoning, refusals, the
  weekly limit notice, a crash (kill the fake server mid-stream). These run
  in seconds, without a window.
- **H3 E2E in the real window** (`desktop/e2e`, Playwright
  `connectOverCDP`): `scripts/e2e.ps1` builds, starts the fake server, a
  throwaway home and project, the app with `KYRO_DESKTOP_CDP_PORT`, runs the
  specs, quits with `--quit`, deletes the throwaway folders. Specs follow
  the user's paths: first run (welcome, import offer from a fake ~/.kyro,
  trust, connect to the fake server, choose a model), a conversation with
  streaming, tools, a permission card, the changes view, pictures, settings
  page round trip, two sessions in two projects at once, close while
  working (ask), reopen a conversation, window place kept after a restart,
  single instance (a second launch with a folder opens it). Phase 3 frontend
  agents add specs in `desktop/e2e/specs/<area>/` (their own folders).
  Screenshots on failure into the run's throwaway folder.
- **H4 Packaging** (`desktop/build/installer/`, `scripts/package.ps1`): a
  per-user installer "Kyro Desktop Setup" (NSIS, installed with
  `winget install NSIS.NSIS` if missing, or the portable NSIS zip; no admin:
  `RequestExecutionLevel user`, `%LOCALAPPDATA%\Programs\Kyro Desktop`,
  Start menu "Kyro Desktop", uninstaller in HKCU, Explorer folder menu
  "Open in Kyro Desktop" under `HKCU\Software\Classes\Directory\shell` and
  `Directory\Background\shell`, silent mode `/S` for updates, closes a
  running Kyro Desktop with `--quit` first, never touches the data folder on
  uninstall unless asked); the portable exe (the window built with
  `-tags portable` embedding the core, extracting it once to
  `<exe dir>\Kyro Desktop Data\bin\core-<version>.exe`, home beside it;
  needs a hook in `desktop/internal/ui/paths.go`: ask `services` for it);
  checksums file; sizes reported.
- **TESTING.md**: how to run each layer, the throwaway-home rule, ports.

Done when: `scripts/e2e.ps1` runs green from a clean checkout, H2 covers
the flows above, `scripts/measure.ps1` prints the budget table (d), and
`scripts/package.ps1` makes both packages.

## (b) Phase 3: frontend

Built against the mock first (`npm run mock`, Edge or Chrome), then in the
real window. The design: `scratchpad/kcdesk-work/spec-1.md` … `spec-5.md`
and the artboards (`kcdesk/project/*.dc.html`); the app is **Kyro Desktop**
wherever they still say Kyro Code. Every agent reads CONTRACT.md first;
`src/lib/contract/**` and `src/lib/session/**` are read-only in phase 3
(contract changes go to the lead with both sides and the mock).

| Agent | Owns | Builds |
|---|---|---|
| **F1 Shell, conversation, motion** | `src/App.svelte`, `src/main.ts`, `src/app.css`, `src/lib/ui/**` (the spec's component recipes: buttons, chips, segmented, toggle, select, input, popover, tooltip, modal, toast, tabs, cards, section headers, progress), `src/lib/icons/**`, `src/lib/theme/**`, `src/lib/motion/**`, `src/lib/markdown/**`, `src/components/shell/**` (title bar with window controls, rail with projects and sessions, session header, status bar, layout and dividers, responsive rules), `src/components/conversation/**` (every item kind of CONTRACT 5.3, thinking folds, tool rows, diffs, code blocks, pictures, turn footer, windowed list, find bar highlight), `mock/scenarios/shell.ts`, `frontend/package.json`, `vite.config.ts`, `index.html`, `tsconfig.json`, `svelte.config.js` | The window as the spec draws it. Lands `src/lib/ui` and icons in its first commit, so others use them. The mock moves to a dynamic import so production builds never carry it. Markdown without raw HTML (a small library: `marked` or `micromark`, plus `highlight.js` core with a few languages, lazy) |
| **F2 Composer, popovers, prompts** | `src/components/composer/**` (the composer, options popover, model flyout, attach popover, inline `/` and `@` menus, modes, activity strip, queue strip, context popover and ring, history popover), `src/components/prompts/**` (docked cards: permission, every-time guards, questions, plan approval, goal criteria, checks change, stop workflow, field, picker as card or popover), `src/lib/keys/**` (the key map, `prefs.keys`, conflicts), `mock/scenarios/composer.ts` | Messages while Kyro works (Enter told, Tab after the turn, Alt ↑ take back), `!`/`!!`, `/name` → `run_command`, attachments and pastes, `editText`, answer now, Shift Tab mode, every prompt's answers (CONTRACT 5.4) |
| **F3 Right panel, work, changes, pictures, sessions** | `src/components/panel/**` (Work, Changes, Pictures tabs; running jobs and agents; session figures; changed files; git), `src/components/work/**` (the work view: workflow phases, agents with their steps and reports, jobs with output, bench), `src/components/changes/**` (`desktop.changes`: turn, earlier, session, uncommitted; file diffs), `src/components/pictures/**`, `src/components/sessions/**` (the sessions view: all conversations, search, rename, delete, open), `src/components/output/**` (the output viewer), `mock/scenarios/panel.ts` | Stop a job or agent (`stop` with target), open files in the editor, reveal |
| **F4 Settings, first run, connect, remote, notifications** | `src/components/settings/**` (the Settings window: the engine's rows via `desktop.settings`/`desktop.setting` and its pickers and fields as dialogs; the window's own prefs: appearance, keys table, notifications, close behaviour, editor; servers and sign-in; MCP, plugins, skills, hooks; about and updates), `src/components/firstrun/**` (welcome, open a folder, the import offer), `src/components/dialogs/**` (the spec's dialogs: quit while working, close session, delete conversation…), `src/components/toasts/**` (in-app alerts from `kd:alert`), `src/components/remote/**` (remote control's address, QR code, viewers from `desktop.remote`), `mock/scenarios/settings.ts` | The engine's first-run prompts (trust, connect, sign-in device code, model) drawn as the spec's first-run pages |
| **F5 Palette, help, find** | `src/components/palette/**` (`Ctrl K` / `Ctrl Shift P`: commands from the `commands` part, sessions, projects, settings rows, actions), `src/components/help/**` (`Ctrl /`), `src/components/find/**` (`Ctrl F` in the conversation), `mock/scenarios/palette.ts` | Fuzzy search, keyboard only, recent first |

Each agent owns its Playwright specs (`desktop/e2e/specs/<area>/`) and its
unit tests beside its components (`*.test.ts`). F1 owns
`src/components/shell/Layout*` that mounts the others' top components at
places the spec names; the others export one top component each from their
folder's `index.ts` with the props CONTRACT and the store give.

## (c) Test plan

| Layer | What | Where | Run |
|---|---|---|---|
| Engine unit | Kyro Code unchanged (the whole suite), `remote` views, `product`, `tui` desktop mode, identity golden tests | root packages | `go test ./...` at the root (throwaway home) |
| Desktop unit | contract matches TS, prefs, paths, sessions bookkeeping with a fake core, projects cache, import (fake ~/.kyro unchanged), attach, updates (fake release server) | `desktop/internal/**` | `cd desktop && go test ./...` |
| Core protocol | the core against the fake model server, every flow of H2 | `desktop/test/coretest` | `go test ./test/coretest/...` (builds the core once) |
| Frontend unit | reducer, store, key map, formatting, each component with the mock (`speed: 0`) | `frontend/src/**/*.test.ts` | `npm test` (vitest) |
| Frontend in a browser | every screen against the mock, light and dark, 880 px to 2560 px wide, reduced motion, keyboard only, contrast; screenshots compared by eye per area | `desktop/e2e/specs/<area>/mock-*.spec.ts`, Playwright with the installed Edge (`channel: "msedge"`, no browser download) against `npm run mock` | `npx playwright test --project=mock` |
| E2E, real window | the user's paths in the real WebView2 window, the real core, the fake model server (H3) | `desktop/e2e/specs/**/app-*.spec.ts` | `pwsh desktop/scripts/e2e.ps1` |
| Live | real models: a Kyro console model (Flash-Next or the loaded one), a cloud provider, a local server; one with vision, one without; one without tools; reasoning on and off; long streaming; a workflow; the owner's sign-in through the import | the owner's machine, announced first (it loads models) | by hand from a checklist in TESTING.md, then the owner |

Every flow in the inventories gets at least one test at the lowest layer
that can see it: engine behaviour in H2 (it is Kyro Code's own code, so a
desktop test checks the window gets it, not that it works), drawing in the
browser specs, the joins in E2E.

## (d) Resource measurement

`desktop/scripts/measure.ps1` (H4's sibling, owned by `harness`):

1. Build (production), make a throwaway home and project, start the fake
   model server.
2. Start the app with a folder; record the time to the window's first paint
   (CDP: the page's `performance.timeOrigin` against the process start; and
   `Performance.getMetrics` FirstMeaningfulPaint) and to the core's hello
   (`kd:session` ready, timestamped in the page).
3. Idle 60 s with the window in front, then 60 s minimised: per process
   (kyro-desktop, each kyro-desktop-core, msedgewebview2 filtered by the
   throwaway WebView2 data folder in its command line) sample private bytes,
   working set and CPU time every second (`Get-Process`), report the mean and
   the CPU % of one core.
4. Streaming: the fake server streams 20,000 tokens at 1,000 tok/s; record
   CPU per process, frames per second received (a counter in the page through
   CDP), the page's script and layout time per frame (CDP `Performance`
   metrics before and after, divided by frames).
5. Three sessions in three projects open, two idle unseen: the extra memory
   per session; then after `idleSessionMinutes` (set to 1 in the test home)
   the unseen idle ones end.
6. Sizes: both executables, the installer, the portable exe, the frontend's
   gzip size.
7. Print the table of ARCHITECTURE.md section 9 with measured, target and
   pass/fail; write it as JSON into the run folder.

## (e) Packaging

- **Installer** "Kyro Desktop Setup <v>.exe" (NSIS, LZMA solid): per-user
  (no admin, `RequestExecutionLevel user`), installs `kyro-desktop.exe` and
  `kyro-desktop-core.exe` into `%LOCALAPPDATA%\Programs\Kyro Desktop`, a
  Start menu entry "Kyro Desktop" (AppUserModelID `KyroDesktop`, so
  notifications and the taskbar group as the app), an uninstall entry under
  `HKCU\Software\Microsoft\Windows\CurrentVersion\Uninstall\KyroDesktop`,
  the Explorer folder menu "Open in Kyro Desktop", optional desktop
  shortcut. `/S` installs silently (updates). It asks a running Kyro Desktop
  to quit (`--quit`) before replacing files. Uninstall keeps
  `%APPDATA%\Kyro Desktop` unless the box "Also delete my sessions and
  settings" is ticked. WebView2: present on Windows 11; on Windows 10 the
  installer runs Microsoft's Evergreen bootstrapper when missing.
- **Portable** "KyroDesktop-x64.exe": one file, the window with the
  core embedded, extracted once next to it into `Kyro Desktop Data\bin\`;
  its home is `Kyro Desktop Data` beside the exe; nothing written elsewhere
  but WebView2's data, which also goes there.
- **Releases**: tag `desktop-v<v>`; assets: the installer, the portable exe,
  `checksums.txt` (SHA-256); release notes in plain words. Kyro Code's
  releases (`v*`) are untouched.
- Signing: not yet (no certificate); SmartScreen will warn on first runs.

## Requests and notes (from services)

- **Frontend (all):** `window(action)`, `pickFolder`, `pickFiles` and
  `pickSave` act on the calling window (Wails passes it; nothing changes in
  the TS call). `kd:window` with `closing: true` and `working` asks "Quit
  anyway?" (then `quit(true)`, or `window("hide")` to keep working with a
  tray icon). `kd:open {session, from}` shows a session the backend started
  (`/worktree new`); `kd:session` `changed` carries a new conversation.
- **F2 (composer):** add `/remote-control` (`/rc`) and `/worktree` to the `/`
  menu yourselves (the shared `commands` part leaves them out); `/copy` is
  `desktop.copy` + `clipboardWrite`. Attach results: `ref` for pictures and
  texts (send it in `attachments`, or `pastes` for a long paste, and pass
  `files: {[ref.blob]: path}` to `command`), `mention` for anything else
  (put it in the text).
- **F3 (panel):** pictures are `desktop.pictures[].sha` (not `blob`):
  `/kd/blob/<sha>`. `desktop.changes` diffs are the numbered form
  (`diff_format: "numbered"`), the same as tool rows; word highlights come
  from pairing a `-` line with the `+` after it. `earlier` takes
  `value.turn` = an index of `result.turns`.
- **F4 (settings, first run):** `desktop.settings` rows carry `desktop:
  hidden` (do not show) or `own` (show the window's own pref instead).
  `importOffer().servers[].signedIn` means "sign in again in Kyro Desktop":
  sign-ins are never copied (a shared refresh token would sign Kyro Code
  out). `available` is false once declined, but the lists are filled for
  Settings › General.
- **harness (H4):** the portable build is `go build -tags portable` in
  `desktop/` after the core is in `desktop/bin/kyro-desktop-core.exe`
  (`desktop/portable.go` embeds it; `ui.ExtractCore`, `ui.ForcePortable`);
  its home is `Kyro Desktop Data` beside the exe. Updates look for
  `KyroDesktop-Setup-x64.exe` (or the first builds' `KyroDesktop-Setup-<v>.exe`)
  and `checksums.txt` (`<sha256>  <name>` lines)
  in releases tagged `desktop-v<v>`, and run the installer with `/S`.
- **harness (H3):** notifications are off with a throwaway home unless
  `KYRO_DESKTOP_NOTIFY=1` (they register the app with Windows). Any test
  that runs the app must set `KYRO_HOME` to a fake Kyro Code folder too:
  `importOffer` reads Kyro Code's folder (read only).
- **Owner (console side):** the console still sees the desktop's sign-in
  under Kyro Code's OAuth client id until it registers a `kyro-desktop`
  one; the device name already says "Kyro Desktop on Windows 11".

## Requests and notes (from harness)

Found by the core tests and the E2E specs (docs/desktop/TESTING.md); each
has a test that marks it (`test.fail` in the E2E, `KnownIssue` in the core
tests: they fail with `KD_STRICT=1`, and the E2E marker turns red when
fixed, so it is removed then).

- **Fixed in review:** **services, the window (bug):** `ui.Desktop.take` decodes each event into
  `api.Event`, whose `Status` is a string (command_ack's). A `state` event
  that carries the `status` part (an object) fails to decode and is
  skipped, so the window never learns a session works or waits:
  `Quit(false)` quits while Kyro works, `CloseSession(id, false)` closes a
  working session, the window title and taskbar from `status.state`, and
  the idle sessions' ending all go without it. Decode the type first (or a
  struct with only the fields `take` needs). Spec: joins › "quitting while
  Kyro works is refused until forced".
- **Fixed in review (the window passes `--resume=<file id>`):** **services, the window (bug):** `OpenSession({conversation: <path>})`
  passes the log's path to the core's `--resume`, which matches ids, names
  and titles only ("No conversation here matches …", the core ends with
  code 1). Pass `session.FileID(path)` (or make `--resume` take a path).
  Spec: joins › "a conversation closed and opened again has its history".
- **Fixed in review:** **services, the window:** `Window("restore")` only un-maximises; a
  minimised window stays minimised. The tests bring it back by starting the
  app again (the single instance restores it).
- **Done in review: `KYRO_NO_LOCAL_SCAN=1` makes `provider.DetectLocal` find nothing.** **services or the engine:** a core with no server at all probes
  localhost's model ports (8080, 11434, 1234 …: `provider.DetectLocal`).
  Please honour a variable (e.g. `KYRO_NO_LOCAL_SCAN=1`) so the first-run
  E2E (no settings, the connect step) can run without touching 8080; until
  then the tests always start with the fake server set up and reach the
  connect step through `/connect`.
- **Engine (Kyro Code's code, for its owner):** a model that streams its
  reasoning inside the content (`<think>` … `</think>`) shows the tags and
  the reasoning in the reply item; only the history is split. An
  OpenAI-compatible reply that finishes with `refusal` gives an empty
  warning line and keeps the declined text (`Refusal` is set only for
  Anthropic). Core tests: `TestModelKinds`, `TestRefusalWeeklyLimitAndErrors`.
- **The budget (measure.ps1, full run, scaffold UI, 2026-12-26 04:00):**
  pass: warm paint 413 ms, session ready 488 ms after launch, idle memory
  289 MB (window 57, core 65, WebView2 168), each more session 55 MB, a
  session ready 204 ms after OpenSession, streaming 30 frames/s with the
  page's script + layout 2.1 ms a frame, the installer 21.2 MB, the frontend
  38 KB gzip. Over: idle CPU in front 0.96 % of a core (target < 0.5; core
  0.47, WebView2 0.44), minimised 4.25 % (< 0.2; WebView2 4.01, core 0.23:
  the page keeps working while minimised), streaming at 1,000 tok/s 27.8 %
  (< 10; WebView2 21.5, core 4.8, window 1.5), unseen idle sessions not
  ended after `idleSessionMinutes: 1` (3 before, 3 after: likely the state
  bug above), kyro-desktop.exe 12.6 MB (10.5), the core 40.01 MB (40).
- **Frontend agents:** the E2E library finds the message box by role and
  name (`getByRole("textbox", { name: /message/i })`, or
  `[data-testid=composer] textarea`): keep an accessible name with
  "message" on it. Put each area's specs in `desktop/e2e/specs/<area>/`
  (`app-*.spec.ts` real window, `mock-*.spec.ts` mock in Edge); the
  `launch` fixture and the `App` class are in `desktop/e2e/lib`.
