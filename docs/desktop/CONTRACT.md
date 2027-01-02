# Kyro Desktop: the frontend/backend contract

Every method the frontend calls and every event it receives, by feature
area. The types are code, kept identical on both sides:

- Go: `desktop/internal/api/*.go` (`api.Backend`, payload structs)
- TypeScript: `desktop/frontend/src/lib/contract/*.ts` (`Backend`, payload
  interfaces, the session protocol)
- `TestContractMatchesTypeScript` and `TestEventNamesMatchTypeScript`
  (`desktop/internal/api/contract_test.go`) fail when the method or event
  lists differ.

Two implementations of `Backend` exist: the real one
(`frontend/src/lib/backend/wails.ts`, calling the Go service
`ui.Desktop`) and the mock (`frontend/src/lib/backend/mock/`), which answers
with scripted data in a plain browser. The app picks the mock outside the
window, with `npm run mock`, or with `?mock` in the address, except in a
production build, which never carries it (its import is dropped at build
time: no chunk of it is made).

Changing the contract: change the Go type, the TS type, the mock and this
file together, in one commit. During the backend phase the services agent
owns these files; during the frontend phase they are read-only (PLAN.md).

## 0. Conventions

- **Calls.** Each Go method `X` of `api.Backend` is the TS method `x`
  (first letter lower-case), called as
  `github.com/sirxsniper/kyro-harness/desktop/internal/ui.Desktop.X` through
  `@wailsio/runtime`'s `Call.ByName`. Arguments and results are JSON. A Go
  error rejects the promise with its message (plain words, shown to the user
  as they are).
- **Events.** Wails events, app-wide (every window gets them): `kd:frame`,
  `kd:session`, `kd:alert`, `kd:projects`, `kd:prefs`, `kd:window`,
  `kd:update`, `kd:open`. `Backend.on(name, f)` returns the unsubscribe.
- **Times** are Unix milliseconds; **sizes** bytes; **paths** absolute,
  as the system writes them (backslashes on Windows) unless a field says
  "relative to the session's folder".
- **Ids.** Sessions: `s1`, `s2`… (the window's, never reused while it runs).
  Commands: `d<mark>.1`, `d<mark>.2`… (`newCommandId()`: the window's random mark and a number, unique across windows, since every window gets every frame; a command without an id is refused). Items and
  prompts: the engine's (`u3`, `a12`, `t.call_abc`, `p7`, `run2`, `job3`).
- **Unknown fields** in items and state parts may appear: keep them, ignore
  them.

## 1. App and window

| Method | Does |
|---|---|
| `boot(): BootInfo` | The first call. `app` (name, version, coreVersion, platform, home, dev, isolated, portable), `prefs`, `window`, `projects`, `sessions` already open (after a page reload), `firstRun` (no project ever opened: show the welcome), `open` (a folder or session to show at once: the app was started with a folder, a notification was clicked) |
| `setPrefs(patch): Prefs` | Changes the window's own settings (only the fields given); returns all; `kd:prefs` tells the other windows |
| `window(action): WindowInfo` | Acts on the window it is called from (Wails gives the Go side the caller's window): `minimise`, `maximise`, `restore`, `toggle`, `close` (as the close button: another window just closes; the last one quits, or while sessions work does what `prefs.closeWhileWorking` says: `ask` sends `kd:window` with `closing: true` and `working`, `background` hides the windows with a tray icon (Show, Quit), `stop` quits), `hide` (keep working in the background: the tray icon), `fullscreen`, `new` (another window, `Ctrl Shift N`, same sessions: every event goes to every window), `devtools` (development builds) |
| `quit(force): QuitResult` | Closes the app; every session ends as `/exit` ends it. Without `force` it does nothing while a session works or waits, and returns those sessions: ask "Quit anyway? Kyro is working in …", then `quit(true)` |
| `openExternal(url)` | http, https, mailto only, in the default browser |
| `openPath({path, how, line?, root?})` | `default` (its app; a program or script is never run: it is shown in Explorer instead), `editor` (the user's editor at `line`: prefs.editor with `{file}` and `{line}`, else VS Code, Cursor, Zed, Notepad++, found on PATH or where they install, else the default app; a folder opens in the editor too), `reveal` (Explorer with it selected). A relative path is taken from `root` |
| `pickFolder(req)`, `pickFiles(req)`, `pickSave(req)` | The system's dialogs; `""` / `[]` when cancelled |
| `saveBlob({blob, name}): string` | Save a copy… of a file of the session (a picture or a song Kyro Cloud made): the system's save dialog opens with `name`, and the file is copied there **from the blob cache only**, by its SHA-256 (`blob`, 64 lower-case hex; the window never names a file to copy), through a file beside the target then renamed. Returns where, `""` when cancelled; "That file is no longer in Kyro Desktop's cache." when the cache has no such file |
| `clipboardWrite(text)` | Text to the clipboard (pictures go through the WebView's own clipboard API) |
| `editText(text): string` | Opens the text in the user's editor ($VISUAL or $EDITOR as the terminal's, VS Code and Cursor with `--wait`; else Notepad) and resolves with it as saved when the editor closes: "Write in your editor" (`Ctrl G`). The call waits that long: show it as waiting |
| `update(check): UpdateInfo`, `installUpdate()` | Kyro Desktop's own updates (GitHub releases tagged `desktop-v*`, a minute after start and every 2 h, as `prefs.updates` says): `state` idle, checking, downloading (`progress` 0-1, `kd:update` as it goes), ready, failed (`error`), off (development, isolated or portable builds). `installUpdate` downloads when not done yet, checks the size and the release's SHA-256, ends every session as `/exit`, runs the per-user installer silently and starts the app again |
| `installVersion(version)` | Another release than the newest, downloaded, checked and installed as `installUpdate` does: `version` ("0.1.2"), or `""` for the newest one before this (Settings › Updates: "Install a version…", "Go back to the previous version"). Refused for the version running, a version with no release, or a build that does not update itself |

Events: `kd:prefs` (Prefs), `kd:window` (WindowInfo: maximised, fullscreen,
focused, name; `closing` + `working` when the last window's close waits for
the user), `kd:update` (UpdateInfo), `kd:open` ({session?, folder?, from?}:
show it; `from` is the session whose `/worktree new` started `session`).

The window's title and taskbar button follow the sessions (the backend sets
them): "Needs you · <session> — Kyro Desktop" with a full yellow taskbar bar
and a flash while a box waits, "Working · <phase> · <session> — Kyro
Desktop" with a moving bar, else the session looked at.

**Prefs** (the window's own settings; the engine's are the engine's):
`theme` system/dark/light · `palette` kyro/mono/ember, or `own:<id>` (a theme of the user's own or a plugin's, `themes`) · `motion`
full/reduced/off (reduced also when the system asks; off: nothing moves) · `fontSize` 12-20 ·
`density` comfortable/compact · `thinking` collapsed/full/hidden ·
`notify` background/always/never · `closeWhileWorking` ask/background/stop ·
`idleSessionMinutes` (0 = keep) · `updates` notify/auto/off (a newer
Kyro Desktop: tell me; download it and install it when the app quits;
look only when asked) · `onStart` reopen/new (the window's start: the
last session again, or a new one in the last project) · `browser` (the
browser screenshots use, a program's path; "" = the one found, which
`app.browser` names; sessions get it as `KYRO_BROWSER`) · `pictures`,
`pictureSize` small/medium/large (pictures in the conversation, or a line
of text each) · `taskbarProgress` (the taskbar button shows working and
needs you) · `remoteNewSessions` (each new session turns remote control on
once ready) · `deviceName` (how the Kyro console lists this computer; ""
= the engine's own; sessions get it as `KYRO_DEVICE_NAME`, and
`desktop.config` says the name in use) · `sidebar`, `rightPanel`, `rightTab`
work/changes/pictures/session, `sidebarWidth`, `rightWidth` · `keys` (action → keys,
overrides of `DefaultKeys`) · `editor` (`{file}`, `{line}`) · `window`
(place, kept by the backend) · `importDeclined`.

**Keys** (`DefaultKeys`, the design spec's table): send Enter, newline
Shift+Enter (also Ctrl+J, Alt+Enter in the composer), afterTurn Tab,
takeBack Alt+↑, stop Esc, rewind Esc Esc, answerNow Ctrl+S, mode Shift+Tab,
palette Ctrl+K, commands Ctrl+Shift+P, newSession Ctrl+N, newWindow
Ctrl+Shift+N, openFolder Ctrl+Shift+O, toolOutput Ctrl+O (when a tool row has
the focus), settings Ctrl+,, options Ctrl+., attach Ctrl+U, context Ctrl+I,
workView Ctrl+E, changes Ctrl+D, sessions Ctrl+H, search Ctrl+F, history
Ctrl+R, sidebar Ctrl+B, rightPanel Ctrl+Alt+B, rightTab1-4 Ctrl+1-4, rename
F2, help Ctrl+/, quit Ctrl+Q, editor Ctrl+G, thinking Ctrl+T, pastePicture
Ctrl+V, prev/nextMessage Ctrl+↑/↓, undo/redo Ctrl+Z/Ctrl+Y, copyLastReply
Ctrl+Shift+C. The frontend handles keys; the backend only stores overrides.

## 2. First run and import

| Method | Does |
|---|---|
| `importOffer(): ImportOffer` | What Kyro Code's folder (`~/.kyro`, `$KYRO_HOME`) holds that can be copied: servers (name, kind, preset, url, hasKey, signedIn, account, exists here already), your instructions (KYRO.md), skills, commands, agents, guides, MCP servers, plugins, memory, the web search key, other settings. Reads only. `available` false: nothing to copy, or `declined` before (the lists are filled either way, for Settings › General). `memory_shared`: Kyro Desktop uses Kyro Code's memory itself (sharing on, Kyro Code's home on this computer): the form says "Memory: shared with Kyro Code" and the choice never copies memory (`memory` still counts Kyro Code's notes folders). `plugins_shared`: Kyro Code's imports (kyro skill add) Kyro Desktop loads from Kyro Code's folder itself, as it shares it: never copied (a copy would replace the shared one), `plugins` counts the others, and the form says "Skills added from links: shared with Kyro Code" |
| `import(choice): ImportResult` | Copies what was chosen into Kyro Desktop's home: servers with their keys (Kyro Code's key store read, Kyro Desktop's written), the model Kyro Code uses when Kyro Desktop has none, files (only those not there already), settings (never Bypass as the start mode, never the disaster block off, never the terminal's screen settings). Never changes `~/.kyro`. **Kyro account sign-ins are not copied**: the console renews a sign-in's refresh token at each use, so a copy shared by two apps would sign Kyro Code out; the result says to sign in again (Settings › Servers, the device code). Returns one line per thing copied and per problem |
| `declineImport()` | Not offered again (Settings › General keeps the button) |

The engine's own first steps come as prompts in the first session, as in
the terminal: trust this folder (required), connect a model server (local
servers found, Kyro, a cloud provider, an open-source server, any address),
sign in to the Kyro console (device code), choose a model, the first mode.

## 3. Projects and saved conversations

| Method | Does |
|---|---|
| `projects(): Project[]` | The folders the rail lists, pinned first, then newest: folder, name, pinned, lastOpened, missing (gone), trusted (the engine's list), branch, `recent` (5 newest conversations), `live` (ids of its running sessions). A folder joins the list when a session of it opens |
| `addProject(folder)`, `forgetProject(folder)`, `pinProject(folder, pinned)` | Forget takes it off the list only: files and conversations stay |
| `conversations(folder): Conversation[]` | All its saved conversations, newest first, as `/resume` lists them: path, id (as `kyro sessions` shows it), title (its name or first message), named, started, updated, turns, fork, `session` (the running session it is open in). The engine reads them (the core's program, `--desktop-tool`); what was read is kept by size and time, so a second call is instant |
| `renameConversation(path, title)` | As `/name` (a name record in its log; a conversation open in a session is named by that session) |
| `deleteConversation(path)` | As `/resume`'s delete; refused while it is open in a session (here, in another Kyro Desktop, or anything holding its lock) |
| `searchConversations(folder, query)` | As `/resume`'s search (every word, in its title or anything said); `match` is the line found |
| `conversationTurns(path): ConversationTurn[]` | A saved conversation's exchanges, oldest first (the last 400 at most), as a reopened session's history reads them: {index (its place among the user's messages, as `/rewind` lists them; -1 where earlier turns were compacted), user (at most 4,000 bytes), replies (Kyro's words without its thinking, at most 6 of 1,200 bytes), tools, summary, media[{kind picture/song, path, name, title, seconds}]: the files its calls made, from the log's media events; those of calls no longer in the messages are the first turn's}. The sessions view's timeline of a conversation not open in a session (media as lines with Open and Show in folder); rewinding or forking it opens it (`openSession`) and runs `/rewind` or `/fork` there |

Event: `kd:projects` (no payload): read `projects()` again. `projects()`
never waits on a log: a project's newest conversations not read yet come
with a later `kd:projects`. Paths must be the app's own conversations
(under its home's `sessions`): any other is refused.

## 4. Live sessions

| Method | Does |
|---|---|
| `openSession(req): SessionInfo` | Starts a session core: `folder` (required), `conversation` (`new` default, `continue` = the conversation of the session of this folder the user last looked at, kept in projects.json, when it has a turn and is open nowhere, else the newest here; or a saved conversation's path or id), `mode`, `model` (`<server>/<id>`), `effort`, `worktree` (`auto` or a name: a git worktree of its own), `host` (`user@host[:/path]`), `sandbox`, `message` (a first message, sent once the session is ready: after the trust question). A conversation already open in a session returns that session |
| `sessions(): SessionInfo[]` | The running sessions |
| `closeSession(id, force): CloseResult` | Ends it as `/exit` does. Without `force` a session that works or waits is refused (`working: true`): ask, then close with force |
| `focus(id, focused)` | The user looks at this session (the window has the focus and shows it) or not. Alerts wait while they do; the machine's figures are sampled only then (S6); a session not looked at sends at most 2 frames a second (S6) |
| `command(id, cmd, files?)` | One command of the session protocol (section 5.5); resolves when the core has it; its result is the `command_ack` with `cmd.id`. `Session.send()` in the store wraps this and resolves with the result |
| `complete(id, what, query): Completion[]` | `file`: the project's files for the `@` list (fuzzy, 50 at most); `history`: the messages sent here, newest first |
| `attach(paths): AttachFile[]` | Prepares local files (absolute paths, at most 100): a picture (PNG, JPEG, GIF, WebP) or a text file (UTF-8, no NUL) up to 30 MB is attached (`ref` goes in `attachments`, or `pastes` for a text pasted; a picture's preview is `/kd/blob/<sha>`); any other file, a bigger one or a folder is mentioned (`mention` = `@path`, quoted when it has a space, put in the text, as the terminal's `@`) |
| `attachData(name, mime, base64): AttachFile` | Saves data the window has (a pasted picture, a long paste; at most 30 MB) as a file under the home's `tmp\desktop-attach` and prepares it as `attach` does. Files there go after 2 days |
| `clipboardPicture(): AttachFile` | The picture on the clipboard now, attached as `attachData` does (its PNG form, else its bitmap): the attach menu's "Paste from the clipboard", which a click (not a paste) cannot read without the page asking leave. An empty `path` when the clipboard holds no picture; Windows (Linux: refused, use the paste event) |
| `captureScreen(): AttachFile` | "Capture part of the screen": starts the system's own snipping (Windows: `ms-screenclip:`), waits up to 2 minutes for the part chosen to reach the clipboard (looking every 200 ms only while it waits; its PNG form, else its bitmap), and attaches it as a picture, as `attachData` does. An empty `path` when nothing was chosen in time; refused on a system without it (Linux, for now). Show it as waiting |

**SessionInfo**: id, folder (the worktree's own for `worktree`), pid,
conversation (its log), `state` starting / ready / ended (the process; the
session's own idle/working/waiting is `status.state`), started, why and code
when ended, log (the core's log file, for a bug report).

**Events**:

- `kd:session` {session, what: started / ready / changed (its conversation: `/new`, `/resume`, `/fork`) / ended, info}
- `kd:frame` {session, frame}: one frame of the core, whole (section 5)
- `kd:alert` {session, title, body}: the session calls the user (section 7)

A core that ends unasked (a crash) gives `kd:session` ended with `why` (the
error and the last lines of its log) and `code`; the window offers "Open it
again" (the conversation is saved: `openSession({folder, conversation:
info.conversation})`). A session nobody looked at that stayed idle for
`prefs.idleSessionMinutes` ends with `why: "idle"` (open it again the same
way). A session closed with `closeSession` ends with `why: "closed"`: every
window takes it off its list. Its core stops in the background, so its last
frames, its `bye` and its end come after `closeSession` returned; the store
drops them (`Sessions.forget`), and an end or a `bye` of a session a window
does not have makes no session. `command(id, cmd, files)` refuses a `files` entry that is not a
SHA-256 with an absolute path of a file that exists.

## 4b. The engine's setup outside a session

What `kyro plugin`, `kyro skill`, `kyro memory`, `kyro mcp` and `kyro
doctor` do, from the window (Settings › Extensions, Skills and Memory;
Updates and about › Check this setup), the reserved ports and the engine's
own files. The core's program answers each
with the command line's own code (`--desktop-tool`,
`cmd/kyro/desktop_setup.go`): the same checks, files and words, as data.
No session is needed. What a session has loaded is its
`desktop.extensions` command (6.1).

| Method | Does |
|---|---|
| `plugin(req): SetupResult` | `action` add (`source`: a git address or a folder), update (`name`, "" for all), remove, enable, disable (`name`); `project` (with `folder`) for the project's `.kyro/plugins`. A first call that would ask on the terminal (installing shows what it adds first; an update that changes what runs) returns `done: false`, the plugin's description in `lines` and `ask` {title, detail, options}: show them, then call again with `yes: true`. A remove the window confirmed itself may send `yes` at once |
| `mcpServer(req): SetupResult` | `action` add (`name`, then `command` + `args` + `env` for a program, or `url` + `headers` (+ `clientId`) for an address; `project` saves it in the project's `.kyro/settings.json`), remove (`name`), doctor (`name` or "" for every one that is on: starts them and lists their tools in `servers`). Adding asks first; a key written out in `env` or `headers` is offered as `${NAME}`: `ask.options` has three choices, and the second call sends `yes` and `answer` (0: `${NAME}` in the file, 1: the key in the file) |
| `doctor(folder): DoctorReport` | "Check this setup": `lines` [{group (the app's name, Servers, This folder, Tools), label, detail, level ok/warn/info}]: the engine and its home, the shell and Python, each server (address, account, ping or why not), the model, the folder's instructions and trust, the key store, the sandbox, git, ripgrep, the browser for screenshots. Pings the servers (up to 15 s) |
| `reservedPorts(): string[]`, `setReservedPorts(ports): string[]` | The ports Kyro's commands keep off (`reserved_ports` in your own settings; "8080", "8090-8092"); a port that is no port is refused. A session applies them from its next start |
| `openEngineFile({which, folder}): string` | Opens one of the engine's files in the user's editor (`openPath` editor), made first when missing as the engine makes it, and resolves with its path: `instructions` (yours, every project), `project_instructions` (the project's KYRO.md, or the CLAUDE.md / AGENTS.md Kyro reads there), `settings`, `project_settings` (`.kyro/settings.json`), `memory` (the memory folder: `config.MemoryRoot`, Kyro Code's when shared), `home` (the app's folder, in Explorer) |
| `skill(req): SetupResult` | `kyro skill` (Settings › Skills). `action` add (`source`: a link, a folder, `claude:`/`pi:`/`dsh:` and a name; `name` the bundle's, `pick` a collection's skills by name, `ref`), update (`name`, "" for every import), remove, rollback, on, off (`name`; `bundle` true: the bundle of that name), programs_on, programs_off (`name`), link, unlink (`source` or `name`: a folder or an app, claude, pi, dsh, agents, codex); `project` (with `folder`) for the project's `.kyro/plugins`; `scope` the bundle's copy that update, rollback, remove and programs_* act on, as its row's `scope` says (user: Kyro Desktop's own folder, also when it shares Kyro Code's; shared: Kyro Code's; project). A pick list's `options` are its two buttons: Install (a collection's skills: the pick is the install question, its `detail` where they are from and where they go) or Update (Check for updates: its `detail` what each update changes). A `kyro:` source with sharing on is copied into Kyro Desktop's own folder. The backend always sends `folder` (the project, else its own home: the core's program has no working folder). A question comes back as `ask` {title, detail, options, id} (detail: the preview of what it adds), a collection's pick list as `ask` {multi, items[{label, detail, on}], options [Install, No], id}; answer them as below. `reload`: an open session loads the change with `run_command reload` when idle; new conversations use it either way. A refused request rejects with the engine's words (E1 … E22) |
| `skillList({folder}): SkillList` | Every skill for the folder as a session there loads them, no session needed: {skills[{name, description, source (built-in, user, project, plugin x, other (folder)), bundle, origin, from, state on/off/user-only, afterReload, hidden, offInCode (shared, and Kyro Code has it off: read only), dir}], bundles[{name, scope user/project/shared, from, commit, format ("" a Kyro plugin, which `plugin` removes; else skill, skill-collection, flat-skills, claude-plugin, claude-marketplace, pi-package, dsh-bundle, kyro-plugin), harness, state on/off/problem/replaced, replacedBy (whose copy is used instead), programsOn, runsPrograms, skills, problem}], found[{id, title, folders, count, skills, descriptions (each skill's line), note}] (other apps' skills on this computer), folders[{dir, count, hidden (of count, hidden by a skill of the same name)}] (other_skills, read in place), promptBytes, promptBudget (32768), unshared (while Kyro Desktop does not share with Kyro Code: how many of Kyro Code's imports it leaves out; the section says so)} |
| `memory(req): MemoryResult` | `kyro memory` (Settings › Memory), no session needed: `action` list, search (`query`; at most 50), add (`text`, `subject`, `kind` user/host/project/decision/command/reference/note, `hosts`, `scope` user or project; with no project open a note is yours), change (`id`, then only the fields sent: `text`, `subject`, `kind`, `hosts`), move (`id`, `scope`), undo (`id`: back to the text an update replaced), delete (`id`), hosts (with `id`: that machine with every visit), host_forget (`id`: the machine's key), get_settings, set_settings (`value` {on, auto, shared}, each left out stays), stamp (only `stamp`: nothing is read or counted; the section asks for it when the window gets the focus back and lists again only when it changed); `scope` "" (yours and this project's), user, project, all (every project's: another's `readOnly`); `folder` the project (the backend's home when none); list and search: `kind` (only the notes of that kind), list: `limit` and `hostLimit` (a page of notes and machines, 0 or none: all; the section asks for 50 and 20, Show more for the next). Returns {notes[{id (u-… yours, p-… this project's), scope, project, folder, kind, subject, hosts, tags, text, source user/model/auto, saved, updated, previous, readOnly}], hosts[{key, label, address, ct, via, users, aliases, projects, first, last, activity[{at, project, session, commands, ok}] newest first (a list's newest 3), activities (how many are recorded)}], settings{on, auto, shared, sharedAvailable, where, codeNotes, codeImports (what Kyro Code keeps that sharing brings: the question before sharing is turned off names them)}, counts{yours, project, machines} (of everything), moreNotes, moreHosts (left out of the page), stamp, line}. A password, key or token is refused, as a note over 600 characters; memory is outside the prompt, so a change needs no reload |
| `themes(): UserTheme[]`, `importTheme(path): UserTheme`, `saveTheme(theme): UserTheme` | Themes of the user's own (the home's `themes/<id>.json`) and the plugins' (`plugins/<plugin>/themes/<id>.json`), for Settings › Appearance › Your own… and From plugins: `{id, name, description, from, dark, light}`, the window's roles (its CSS tokens without `--`: `bg`, `surface-1`, `text`, `accent` …) as `#rrggbb`. A file is Kyro Code's theme format (its terminal roles under `colours`, mapped onto the window's) with the window's own roles under `window: {dark, light}`. `importTheme` reads a theme file and keeps a copy among the user's own (a name of its own when one is taken; refused when it names no colour the window can use); `saveTheme` writes edited roles (Kyro Code's roles kept; a plugin's is saved as a copy). The window reads and writes these files itself, no session needed |

**SetupResult**: `done`, `lines` [{level ok/warn/error/info/dim/title, or
`text` for a block it printed (a plugin's description, a server's
settings): show those monospaced}], `ask`, `servers` (doctor: [{name, from
(yours, project, plugin x), transport, target (keys masked), state
connected/off/failed, tookMs, tools, why, log, unset}]), `reload`: saved;
an open session loads it with `run_command reload` (refused while Kyro
works: say "from the next start"). A refused request (no such plugin, a
bad address, a name taken) rejects with the reason in the window's words.

**Answering `skill`'s questions.** Each call runs the engine from the
start and fetches again; it answers the questions it asks, in order, only
with answers given for their ids, and stops at the first one it has none
for (nothing is written until the last is answered). So the window sends
the same request again with:

- `yes: true`, `answers` the options chosen in the order the questions
  came and `asked` the `ask.id` of each (the same length), and
- for a pick list, `picks` the rows ticked and `picksFor` its `ask.id`
  (`picks` null or left out: not ticked yet; an empty pick installs
  nothing, so the window offers no Install then). A pick list does not
  take a place in `answers`.

An answer given for another id (what the question shows or would install
changed since: a commit pushed, an earlier question gone) is not taken:
the engine asks again, with the warning line "What this would install
changed since you were asked: look at it again." The window then starts
the answers over from a clean call (`asked` empty) and shows the new
question with that warning; it does the same when a question it answered
already comes back (`frontend/src/areas/settings/sections/skills.ts`
`askThrough`, at most 12 calls). The last option is always No: the window
stops there and sends nothing. A collection's "All N / Choose / No" never
reaches the window (the engine goes straight to its pick list, which has
All itself); a remove the window confirmed inline answers the engine's own
two-option "Remove …?" with its yes and shows any other question.

## 5. The session protocol

### 5.1 Frames

`kd:frame.frame` is one of:

| `t` | Fields | Meaning |
|---|---|---|
| `hello` | proto (1), version, pid, root, home, blobs | The core is up. The window refuses another `proto` |
| `events` | events: ProtocolEvent[] | The session's changes since the last frame, in order |
| `alert` | title, body | A call to the user (section 7) |
| `bye` | why, code | The session ended (then the process ends) |
| `open` | folder, args | The session goes on in another folder (`/worktree new`): the backend starts it and sends `kd:open` |
| `edit` | path, line | The session opened a file in the user's editor (`/instructions`' "Open in your editor"): the backend opens it with `prefs.editor` (as `openPath` editor); the frontend need do nothing |

### 5.2 Events and how to apply them

These are the Kyro console's remote-control events, unchanged; the store
applies them with `reduce.ts` (`apply(transcript, event)`):

| `type` | Fields | Apply |
|---|---|---|
| `snapshot` | reason (start, new, resume, fork, compacted, rewind, resync), omitted, items, state | Replace the whole transcript and every state part |
| `item_add` | id, kind, parent?, fields | Add (or replace, same id) at the end; a child after its parent |
| `item_update` | id, fields | Set those fields; `null` removes a field |
| `item_append` | id, field, text | Add text at the end of that text field |
| `item_remove` | id | Remove it and everything under it |
| `item_truncate` | id | Remove that top-level item and every top-level item after it, with their children (a rewind) |
| `state` | one or more state parts | Replace those parts whole |
| `command_ack` | command_id, status (accepted, refused, prompt), what, message, lines, prompt_id, text, files, completions, result | The result of a command this window sent |

Every item added during a turn carries `turn` (the turn's number).

### 5.3 Items

Fields per kind (TS: `ItemFields` in `protocol.ts`; the engine's makers in
`internal/tui/remote_items.go`, `remote_prompts.go`, `remote_workflow.go`):

| Kind | Fields | Shown as |
|---|---|---|
| `welcome` | mode | The empty session's welcome (after `/new`) |
| `history` | turns[{user, replies[], tools, media[HistoryMedia]}], earlier, earlier_media[HistoryMedia] | A reopened conversation in brief; what its calls made (Kyro Cloud) under each turn, and what calls a compaction took or turns past the 50 shown made first, as "Earlier in this conversation" (below) |
| `user_message` | text, from (terminal/remote), note ("· Kyro reads it at its next step", "· after this turn"), shell, private (`!!`), command_id, attachments[], pastes[] | The user's message |
| `assistant_message` | text (streamed), done, refusal, draft | A reply; a refusal replaces its text with one line; a draft (Kyro asked about the proof as it would have ended the turn, and the reply after it says it all again) folds to one line |
| `reasoning` | text (streamed), done, took_ms | Thinking: folded per `prefs.thinking` ("Thought for 12s") |
| `tool_call` | name, label, icon, family (command/read/edit/write/search/web/agent/mcp/media/other), status (writing → running → done/attention/denied/stopped/error), size (writing: characters so far), summary, model_summary, input, auto (a check Kyro ran), flags (delete, leave, stop, system, discard, secrets, disaster: in every mode), unasked (ran in Bypass where Auto would ask), sub, started_at, progress (last 2 lines), display, result (text or blob), result_format (markdown for agents), diff, diff_format (numbered: each line its number, then + - or space), added, removed, diff_more, path, link (a screenshot's file), images[blob], moving[blob or null] (per images item: the animation a still stands for), audio[AudioClipRef], saved[path] (the files a media call made), duration_ms, exit_code, reason | A tool row: icon, label, summary, figures, flags; folds open to its output, diff and pictures. Family `media` (Kyro Cloud's make_picture, retouch_picture, make_song): its pictures open in the viewer over the conversation (which stays as it is: a song plays on, the place is kept), with Open, Save a copy… and Show in folder under them (an animation shows its still with "▶ moving" and plays in the viewer); its songs play in a song card (below) |
| `notice` | text, level (info/warn/error/ok/limit), tag (queued, stopped, taken_back, carry_on, weekly_limit, hook, bypass, mode, no_model, secrets, goal, background), sub, hint, code, action, item (the work item it is about), event | A line from Kyro |
| `guide` | label, guide, note, sub | "✦ guidance · …" |
| `command_output` | text (text or blob) | What a command printed (/help, /context, /jobs …) |
| `document` | text, header | A document shown before a question (a plan, the checks, a goal's criteria), as Markdown. An import's preview (header Install, Skills or Programs) is one code block whose fence is longer than any run of backticks in it: the window draws it as written, long lines wrapped, so a hook's `*` or `[x](y)` shows as the command runs it |
| `turn_end` | outcome (done/stopped), checks (checked/failing/unchecked/no_checks/none), tool_calls, duration_ms, evidence[], changed[{path, added, removed, binary}], still_working[], suggestion, write_tps, think_ms, ttft_ms, tokens_in, tokens_out, context_used | The turn's footer: proof, changed files, figures |
| `todo` | items[{text, status, started_at}] | The task list (one item per turn that wrote it) |
| `workflow` | state (running/finished/failed/stopped), phases[{name, state, started_at, ended_at, took_ms}] … | The workflow card / work view |
| `workflow_phase` | text | A phase's line |
| `agent` | role, title, task, state, view "work", started_at, ended_at, background, phase, activity, tool_calls, report, files[], words, stopped_by | A subagent (its steps are its children) |
| `job` | view "work", state, started_at, ended_at, label, command, pid, log, tail[], exit_code, stopped_by | A background job |
| `goal` | card "met", text, status, turns | "Goal met" |
| `compacted` | title, figures, summary, request | After a compaction (the transcript restarts) |
| `permission`, `question`, `field`, `picker` | section 5.4 | Prompts |

A text field longer than 256 KB comes as a blob (`{blob, name, preview,
lines}`): show `preview`, load the rest from `/kd/blob/<sha>` on demand.

What a Kyro Cloud call made (family `media`):

- `images[]` are its pictures: one of at most 8 MiB with its bytes (a
  remote page shows it too), a larger one file-backed; an animation's
  item is its still (a PNG of the GIF's first frame), with `moving[i]`
  the GIF (file-backed), so nothing repaints for ever in the
  conversation. `moving` is there only when one is moving (`null` for a
  still picture).
- `audio[]` are its songs, `AudioClipRef` {clip (blob, file-backed), mime
  (audio/mpeg, audio/wav), title, duration_ms, style (comma-separated
  tags; a tag said again, in any case, is shown once), lyrics (text or
  blob), path}: play `/kd/blob/<clip.blob>?type=<mime>` in an `<audio>`
  (the page's rules allow same-origin sound only, never data: or blob:),
  `preload="metadata"`; a history's song card waits (`none`) until it
  comes into view, so a history of many songs starts no player for each.
- `saved[]` are the files it made, in order (pictures, then songs).
- `HistoryMedia` (history turns and earlier_media): {kind picture/song,
  picture (the still for an animation), moving (its GIF), clip, name,
  path, title, mime, duration_ms, width, height, style, lyrics, missing
  (the file is gone or of another size than when made: "The song file is
  no longer at <path>."), not_loaded (past the newest 200: named only),
  tool (the tool that made it), at (Unix ms: when, from the log), turn
  (the history turn it shows under, from 1; none for earlier_media)}.
  No file is read to build it: each blob is the file by the SHA-256 the
  log recorded, which the core copies into the cache checking the hash.
  A picture of it opens in the viewer over the conversation: among the
  Pictures tab's when the tab lists it, else on its own (one past the
  tab's newest 60), with its When and From. A forked conversation (`/fork`,
  a copy of a session) keeps the media events of the calls it kept, and of
  those a compaction took, with their time.

### 5.4 Prompts and how to answer them

A prompt is an item the session waits on; the newest one without
`resolved` is open (`openPrompt()`, `Session.prompt`). It gets `resolved`
({by: terminal/remote/cancelled, command_id, option_id, action, text, label,
dismissed}) when answered, whoever answered (another window, the console).
Answer with `{type: "answer", request_id: <the prompt's id>, …}`:

| Kind | Fields | Answers |
|---|---|---|
| `permission` | title, tool, summary, category, input, reason ("why it asks"), detail, sub, remember (what "don't ask again" covers), preview {path, added, removed, new_file, diff, diff_format, error}, options | `option_id: "once"` · `"always"` (only when offered: the every-time guards offer two choices) · `"no"` with `text` (what to do instead) · `dismiss: true` (as Esc: no answer) |
| `question` | text, header (Plan, Goal, Checks, Workflow, …), options[{id o0…, label, description, recommended}], allow_text, text_label, placeholder, text_max, document (the item shown above) | `option_id: "oN"` · `text` (the user's own answer) · `dismiss` |
| `field` | label, hint, mask (a key: never shown, never echoed), value, text_max | `text` · `dismiss` |
| `picker` | title, options[{id i0…, label, description, group, current, disabled, turn (/rewind's and /fork's: the message's turn, from 1, as its user_message's `turn`)}], selected, filter (typing filters), required (no dismiss), wrap, note, actions[{id, label}] (the picker's own keys) | `option_id: "iN"` · `option_id` + `action` (a key; `text` too when that key opens a field) · `dismiss` (not when required) |

A refused answer (the prompt closed meanwhile) comes back `refused`.

### 5.5 Commands

`Session.send(cmd)` → `command_ack`. `what` says what happened.

| Command | Fields | Results (`what`) and refusals |
|---|---|---|
| `send_message` | text, attachments[FileRef], pastes[FileRef], after_turn | `started` (a turn starts), `told` (Kyro is working: read at its next step), `queued` (after this step, or after the turn with `after_turn`), `waiting_for_connection`, `no_model` (refused: choose a model in the model control), `refused` ("There is nothing to send."). `!cmd` runs a shell command (output shown to Kyro), `!!cmd` runs it for the user alone. It never runs a slash command: use `run_command` |
| `run_command` | name (without /), args | `ran`, or `prompt` (it opened a picker: `prompt_id`). Refused while Kyro works for work commands and compact/undo/redo/new/rewind/fork (`commands[].while_working`). Never run from a window: copy (use `desktop.copy`), terminal-setup, exit, quit, hotkeys, keys. The desktop window may run `remote-control` (`rc`) and `worktree` (`worktrees`), which the `commands` part leaves out (it is shared with the console's page): the frontend adds them to its `/` menu. `/worktree new` ends the session as the terminal's does; the window starts the session that goes on in the worktree and sends `kd:open {session, from}` |
| `set_control` | name, value | `changed`. Names: `mode` (ask/auto/bypass; to Bypass with a box open it answers as Shift+Tab does), `effort` (a level of the model's, `default`, `off`), `ultracode` / `filters` (true/false, only when offered), `model` / `submodel` / `vision` (`<server>/<id>`, `same` for submodel; a model the console has not loaded asks first), `agents` (`auto`, 0-8; read-only on a Kyro console) |
| `answer` | request_id, option_id, action, text, dismiss | `answered` (section 5.4) |
| `stop` | target? | Without target: the turn stops as Esc, the open box goes unanswered, `text` carries the unread messages taken back (`stopping`); "Nothing is running." when idle. With target `job3`, `run2` or `bg4`: that background job or agent alone. With target `workflow`: the running workflow, kept as stopped in its phase (the turn it runs in, when one runs, and its agents and jobs, also between turns); "No workflow is running." when none |
| `take_back` | | `taken_back` with `text` (the messages Kyro has not read: put them back in the composer); refused "Nothing to take back." |
| `answer_now` | | `asked`: a Kyro console reply stops thinking and answers (only while `live.working.answer_now` is offered and `capabilities.answer_now`) |
| `complete` | what (file/history), query | `completed` with `completions` (use `Backend.complete`) |
| `desktop.*` | section 6 | `done` with `result` |

`command_ack.lines` are the lines the command said (level, text): show them
where the command was given if no item shows them.

### 5.6 State parts

| Part | Fields | Used for |
|---|---|---|
| `status` | title, folder, version, mode, host, state (idle/connecting/no_model/waiting/working), model, provider, model_name, model_description, model_loaded, context_max, context_used, compact_at, cache_percent, reasoning, activity, live_tps, last_tps, prefill_tps, ttft_ms, week_used_percent, week_resets_at, week_state, week_limit_tokens, week_remaining_tokens, branch, chips[{text, style, kind (bypass, ultracode, filters, goal, jobs, agents, checks: what a click on it opens or turns off), moving (Ultracode's wave moves)}], logo (idle/working), machine {cpu, threads, system, cpu_load, ram_used, ram_total, gpu, gpu_load, gpu_mem_used, gpu_mem_total}, hint | Session header, status bar, context ring, weekly allowance, chips (BYPASS, ULTRACODE, UNCENSORED, goal, jobs, agents, checks) |
| `live` | working {text, started_at, answer_now}, compaction {phase, tokens, written, summary, expected} | The activity strip; the compaction bar |
| `panels` | [{id tasks/running/session, title, figure, progress, rows[{text, mark, item, label}]}] | The right panel's sections |
| `input` | suggestion, back {text, n} | The composer's suggestion (Tab takes it); a message Kyro hands back to the box (a rewind, a fork from before it), numbered so the same words handed back again are taken again |
| `controls` | [{name, label, type select/toggle, value, options[{value, label, description, level 0-3, group, loaded, meta, disabled}], cycle, group, help}] | The options popover, model flyout, mode switch, effort bars |
| `commands` | [{name, description, group, aliases, while_working, choices}] | The `/` menu and the palette |
| `capabilities` | attachments, attachment_max, pastes, queue, after_turn, take_back, cancel_queued, stop_target, answer_now, shell, complete | What the composer offers |
| `queue` | [{id, text, when next_step/after_step/after_turn}] | The queue strip |
| `desktop` | section 6.2 | The window's own (only Kyro Desktop's sessions send it) |

## 6. The desktop's own (the core's `internal/tui/desktop_state.go`)

### 6.1 Desktop commands

Sent like any command; the result is `command_ack.result`
(`DesktopResults` in `protocol.ts`). Only Kyro Desktop's window may send
them (a console page's are refused). A refusal is `status: refused`,
`what: refused`, `message`.

| Command | Fields | Result |
|---|---|---|
| `desktop.changes` | args: turn (default) / earlier / session / uncommitted; value {turn: an index of `turns`} for earlier | {scope, name, turn, files[{path, status (A/D/M/R/C), old, added, removed, binary, new, deleted, diff (text or blob), diff_format "numbered", cut, notes, outside}], more, added, removed, turns[{index, text, when, files, undone, open}], notes}: what `/diff` reads, file by file. `diff` is in the tool rows' numbered form ("+12 text", "-12 text", " 12 text", " … " at a hunk): word highlights come from a `-` line and the `+` line after it. Read in the background (up to 30 s); the result comes when ready |
| `desktop.pictures` | | {pictures[DesktopPicture]}: the pictures this session's tools took, newest first |
| `desktop.copy` | args: "" (last reply), "2" (the one before), "code" (its code blocks), "code 2", as `/copy` | {text}: the window writes it to the clipboard (`clipboardWrite`) |
| `desktop.settings` | | {groups[{name, rows[{key, label, value, desktop: hidden/own}]}]}: the rows of `/settings` (Model, Behaviour, Screen, Connections, Safety), from the same function the terminal's picker uses. `hidden`: a terminal row (screen layout, theme, colours, pictures, Kyro Code's updates); `own`: the window has its own (motion, thinking: prefs). The status line's command (`statusline`) is shown: its first line is `status.hint`, the status bar's right |
| `desktop.setting` | name: a row's key | Opens that row's own picker or field (`status: prompt`, `prompt_id`): the same code changes the same file. A hidden row is refused |
| `desktop.context` | | {rows[{key system/summary/conversation/tools/free, label, tokens}], used, max, compact_at, largest, window_from_server, cache_percent, instructions, model, subagents, server, sandbox, waits[{at, agent, took_ms, why}]}: what `/context` shows |
| `desktop.state` | | The `desktop` part now |
| `desktop.extensions` | | What the session loaded, as /mcp, /skills, /hooks, /plugins show it: {mcp[{name, source (user, project, plugin x), transport, target, state connecting/connected/failed/off, tools, error, log, took_ms, signed_in, needs_sign_in}], skills[{name, description, source, dir, state (on/off/user-only, as the settings have it now), after_reload (what the loaded list becomes at /reload), bundle, origin, from, hidden}], hooks[{event, what, tool, hooks[{command, match, plugin}]}], guides[{name, when, source, file}], plugins[{name, version, description, scope, state on/off/problem/replaced, dir, adds, runs_programs, skills, commands, mcp, hooks, themes, warnings, problem, after_reload}], commands[{name, description, source}], agents[{name, description, path, edits, model}], memory[{id (u-… yours, p-… this project's), text, saved, updated, scope, kind, subject, hosts}] (yours and this project's, newest first), code[{name, lang, installed, command}] (code intelligence), untrusted, dirs{plugins, skills, commands, agents, project_plugins}}. MCP servers are turned on or off, reconnected and signed in to with `/mcp` (its picker); plugins on or off with `/plugins`; adding and removing with the backend's `plugin` and `mcpServer` (4b), then `/reload` |
| `desktop.memory` | args add (value {text, scope user or project (default), kind, subject}), change (name: the note's id, value {text}), delete (name) | {memory}: the notes now. As /memory does it: said in the conversation. Settings › Memory uses the backend's `memory` (4b) instead, which needs no session |
| `desktop.rule` | args what the user wrote (a command's start `git push`, a tool `github__create_issue`, a file pattern `.env*`, or a rule as the settings file writes it), name the scope (yours, project: shared in .kyro/settings.json, local: .kyro/settings.local.json), value {effect: allow, ask or deny} | {rules, effect, scope}: the rules saved (a file pattern is one each for read_file, write_file and edit), checked as `kyro -p --allow`/`--deny` check theirs; the running checker takes them at once and the conversation says so |
| `desktop.job_log` | name: a background job's item (job4) | {lines, earlier}: its log's last 5,000 lines (read from its last 2 MB) and whether the log has lines before them; the work view's OUTPUT. Read in the background; a job of an earlier session is refused |
| `desktop.resync` | | Accepted at once (the session core answers it itself), then a `snapshot` (reason resync) of the transcript and every state part: a window opened on a session that runs already (the work view's "Open in its own window") starts from it. Every window takes the snapshot |
| `desktop.cloud_folder` | | {folder}: Kyro Cloud's folder for pictures and songs (the `cloud` part's folder), made when it is not there yet, so Settings › Models' Show folder opens it before the first file. Refused when Kyro Cloud is not on. The window names no path |
| `desktop.config` | args get; set (name, value): `goal_turns` (0-1000), `codemode` (bool), `formatters` ({".py": "black -q {file}"}), `mcp_tools` (auto/direct/on_demand), `other_skills` ([folder]), `hook_add` ({event, match, command}), `hook_remove` ({event, index}), `rule_add` ({pattern, effect allow/ask/deny, scope yours/project}: project = `.kyro/settings.local.json`); describe (value: a permission pattern) | {goal_turns, codemode, format, formatters, mcp_tools, other_skills[{path, skills (-1: no folder)}], hooks[{event, index, match, command}] (yours), idle_compact_minutes, idle_compact_percent}; describe gives {reads}. The settings Kyro Code sets only in settings.json: saved as /settings saves (merged with the file), the line it said in `lines`; a goal's turns, codemode and the formatters are used at once, hooks, rules and skill folders after `run_command reload`, MCP tools in the list from the next start |

### 6.2 The `desktop` state part

`conversation` (its log: changes with `/new`, `/resume`, `/fork`) · `remote`
{state, url, viewers, why} (remote control to the console, while on; after
the console, a page's End or a sign-out ended it, {state: "ended", why}
until it is turned on again, so Settings says why it is off) ·
`git` {branch, dirty (-1 not known yet)} (read while the window shows the
session, after each turn and as tools change files) · `changed` [{path,
added, removed, binary}] (every file this conversation changed, newest
first) · `pictures` [{path, sha, turn, tool, note, at, and for a picture of
the work: number (#N as the model is told it), place, size, reviewed,
no_proof, review {seen, wrong, missing}: what the model wrote of it, one
line each as written, once it reviewed it; for a picture Kyro Cloud made:
kind "made", name, moving (an animation's GIF: the viewer plays it), no
number (never proof of the work); one of a reopened conversation has the
turn and time its log says, turn 0 for one a compaction took}] (`/kd/blob/<sha>`; "sha", not "blob", as a field named blob
is a file reference) · `cloud` {state on/off/off_all/signed_out/key_console/
not_set_up/unreachable/no_console, console, line, chat[], pictures, songs,
folder, licence} (Kyro Cloud for this account as the console last said:
asked again at the start, after a sign-in or out, on `/reload` and after a
Kyro Cloud call failed; Settings › Models' Kyro Cloud card, hidden for
no_console; the model picker's "Kyro Cloud" group comes with the model
control's options, a group like any server's) · `goal`
{text, status, turns, auto, why, criteria[{text, proves, last pass/fail,
met, when}]} · `checklist` {line, locked, active, done, by, audit,
reviewed, plan, counts {must, proven, open, stale, blocked, skipped,
for_you, nice, left_out}, items[{id, text, must, asked, kind, proof,
status open/proven/stale/blocked/skipped/"for you", cmd, why, evidence,
sources, late, at}], left_out[{id, why}], notes, unapplied} (the locked
checklist of a big task, once locked, as Kyro's own gate counts it:
internal/tui/desktop_checklist.go, docs/checklist.md; the Work tab's
Checklist section and the status bar's chip; Drop list runs
`/checklist off`) · `title` {state idle/working/needs_you/done, phase} (the
window title and the taskbar; done: a turn ended while the window did not
show the session, until it does) · `tip` (a new one each turn) · `bench`
{name, category, prompt, folder, started_at, doing (while it runs),
tool_calls, and once it ended ended_at, outcome, score, stopped} (the bench
running now, or the last one: the work view's Bench; stopped with
`/jobs stop bench`).

An idle session looks at its state every 2 s while the window shows it
(as often as the machine's figures are sampled; GPU every 10 s), every 5 s
while it does not; a command, an event or a turn sends it at once. A
session the window does not show (`focus(id, false)`) sends at most 2
frames a second; the machine's figures (`status.machine`) and git are read
only while it is shown.

## 7. Notifications and alerts

The engine decides when to call the user (a question or permission box,
long work ended, an error, goal met/blocked/not met/paused), with its rules:
not while the user looks (`focus`), not within a minute of a key, at most
once every 15 s, the Alerts setting (/settings). The core sends an `alert`
frame; the backend emits `kd:alert` and, by `prefs.notify`, shows a system
notification titled as the engine says ("Kyro needs you · kyro-console"),
from Kyro Desktop; clicking it shows the session (`kd:open`). The frontend
may also show an in-app toast.

## 8. Files and blobs

- `/kd/blob/<sha256>` serves a file an item names (`?type=` may give an
  image or text type, or exactly `audio/mpeg` or `audio/wav`: an MP3
  without its ID3 tag reads as octet-stream otherwise). Pictures:
  `<img src>`; long texts: fetch on demand; songs: `<audio src>` (Range
  requests are answered: the player seeks).
- A blob of a made song, animation or larger picture, and every file of a
  reopened conversation's history, is **local-only** (`remote.FileBlob`,
  `Blob.Local`): the core copies it from its file into the cache, hashing
  as it copies (kept only when the hash is the one named), it is never
  held whole in memory and never uploaded to the Kyro console; a remote
  page shows such a reference as a missing file (and plays no songs).
- Attachments: `attach(paths)` / `attachData(...)` give `AttachFile`s;
  `send_message.attachments` takes their `ref`s and `command`'s `files`
  maps each `ref.blob` to its `path`.
- The `@` list: `complete(id, "file", query)`; a chosen file goes into the
  text as `@path` (with `#20-45` for lines), as in the terminal.

## 9. Errors and edge cases

- A method on a session that ended rejects with "no session sN is running".
- A command refused by the engine is a `command_ack` with `status: refused`
  and `message` (show it near the control that sent it).
- `bye` then `kd:session` ended: the session's transcript stays visible,
  read-only, with "Open it again".
- A core that cannot start (missing, broken install) rejects `openSession`
  with the reason.
- Frames may arrive before `kd:session` started on a reloaded page: the
  store makes the session from its first frame.

## 10. The mock backend

`mockBackend({speed, firstRun})` implements `Backend` with three projects,
conversations, prefs (kept in localStorage when it can), and sessions that
are `MockCore`s: they send `hello`, a `snapshot` with every state part
filled, and answer commands with the same events a core sends. Send these
messages in a mock session:

| Message | Shows |
|---|---|
| anything | A turn: reasoning streamed, a read, an edit with its diff, a streamed reply, the turn's end |
| `gallery` | One item of every kind |
| `cloud` | Kyro Cloud: a done make_picture, an animation (its still with `moving`), a done make_song, one being made (its progress), one refused (Kyro Cloud off); the made pictures in `desktop.pictures`; desktop.cloud on with Sparky under "Kyro Cloud" in the picker |
| `cloud history` | A reopened conversation's history with what its calls made: earlier_media (a picture the Pictures tab does not list), a picture (listed), a song whose style says a tag twice, a song whose file is gone, a song with a long style, an older song (not_loaded), a song the window cannot play; each with its tool, time and turn |
| `cloud state <state>` | desktop.cloud in that state (on, off, off_all, signed_out, key_console, not_set_up, unreachable, no_console), for the Settings card. Settings' servers (`desktop.setting servers`) are a Kyro console "Kyro" and OpenAI: the Kyro console's Sign in shows the code box, then Kyro Cloud is on; `desktop.cloud_folder` gives the folder while on |
| `skills state <full\|empty\|slow\|error>`, `memory state <…\|many>` | What Settings › Skills (`skillList`) or Memory (`memory` list) reads next: everything, nothing, an answer that never comes (the loading look), a failure; memory's many: the design's most, 2,000 notes and 200 machines with 30 visits each. Reopen Settings to see it |
| `permission`, `question`, `picker`, `field` | That prompt |
| `/settings` (run_command) | The Settings picker |

Scenarios live in `mock/scenarios/`: each frontend area has its own file
(`shell.ts`, `composer.ts`, `panel.ts`, `settings.ts`, `palette.ts`) and adds
its scenarios to its list; `scenarios/index.ts` already includes every list.
`speed: 0` runs a scenario without delays (unit tests).

The cloud scenario's files are fixed SHA-256s (`cloudShas`): the mock
has no `/kd/blob/` route (viewing it by hand shows broken thumbnails, which
is accepted; no production code serves mock files), and
`mock-cloud.spec.ts` serves them with Playwright's `page.route`.
`saveBlob` answers `C:\Users\you\Music\<name>`.

Every `desktop.*` command answers with data shaped as the core's
(`scenarios/commands.ts`: changes, pictures, copy, settings, setting,
context, state, extensions as the Extensions board shows them, memory that
changes). The setup methods (4b) answer as the core's program does
(`mock/setup.ts`): `plugin` add and remove and `mcpServer` add ask first and
do it on `yes`; `mcpServer` doctor gives a connected, a failed and an off
server; `setReservedPorts` refuses a port that is no port. `captureScreen`
gives a picture as if one was chosen. `skill`, `skillList` and `memory`
are `mock/skills.ts`, a store the session's `desktop.extensions` and
`desktop.memory` read too: `skill add` asks first with an id and installs
only on a yes sent back with it (a yes for another id is asked again with
the engine's warning); a link ending in `anthropics/skills` gives a pick
list; one with `hookify`, `with-hooks` or `plugin` offers its programs off
or on; one with `moving` changes after its first answer (asked again);
`missing` is "Nothing found", a text with spaces E1. Memory holds yours,
this project's (`D:\Projects\kyro-console`) and another project's notes
and three machines on TEST-NET addresses; a password is refused.

## 11. Where the inventories land

| Inventory | Contract |
|---|---|
| C01-C07 work commands, skills, your commands | `commands` part + `run_command`; their questions, plans and workflow as items and prompts |
| C08-C47 screen commands | `run_command` (their pickers as `picker` prompts, their output as `command_output`), or a control (`set_control`) for model/mode/effort/switches/agents; `/copy` as `desktop.copy`; `/diff` as `desktop.changes`; `/context` as `desktop.context` too |
| S01-S35 settings rows | `desktop.settings` + `desktop.setting` (the engine's own pickers and fields); Screen rows hidden; the window's own in Prefs |
| K01-K37 keys | `DefaultKeys` + `prefs.keys` (frontend) and the commands they map to (`stop`, `take_back`, `answer_now`, `set_control mode` …) |
| I01-I10 message box | `send_message` (told/queued/after_turn), `take_back`, `complete`, `attach`, `editText`, `queue` part, `input.suggestion` |
| B01-B29 boxes | Prompt items (5.4) |
| F01-F39 flows | Items, state parts and prompts as listed in ARCHITECTURE.md section 6 |
| U01-U15 screen parts | `status`, `live`, `panels`, `desktop`, items; U14 classic layout and U15 terminal themes are terminal-only (the window has its palettes) |
| A01-A10 animations | The frontend's motion (design spec 9), from `status.logo`, `status.state`, tool statuses and `live` |
| X01-X21 command line | `openSession` flags (X02-X05, X12); the rest is Kyro Code's (ARCHITECTURE.md section 12) |
| R01-R03 RPC | Superseded by this contract (R03 is its core) |
