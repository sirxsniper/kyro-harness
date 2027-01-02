# Kyro Desktop: testing

How each layer of Kyro Desktop is tested, how to run it, and how to add to
it. The plan behind it is [PLAN.md](PLAN.md) (c) and (d).

| Layer | What it proves | Where | Run |
|---|---|---|---|
| Engine | Kyro Code unchanged; the desktop seams (`remote` views, `product`, `tui` desktop mode) | root packages | `go test ./...` at the root (throwaway home) |
| Desktop unit | the contract (Go = TS), prefs, paths, sessions, projects, import, attach, updates | `desktop/internal/**` | `cd desktop && go test ./internal/...` |
| Fake model server | the scripted server itself, both APIs | `desktop/test/fakemodel` | `cd desktop && go test ./test/fakemodel/` |
| Core protocol | the session core over its wire protocol, against the fake server, no window | `desktop/test/coretest` | `cd desktop && go test ./test/coretest/` |
| Frontend unit | reducer, store, components with the mock | `desktop/frontend/src/**/*.test.ts` | `cd desktop/frontend && npm test` |
| Frontend in a browser | every screen against the mock backend, in the installed Edge | `desktop/e2e/specs/<area>/mock-*.spec.ts` | `pwsh desktop/scripts/e2e.ps1 -Project mock` |
| E2E, real window | the user's paths in the real WebView2 window, real cores, the fake server | `desktop/e2e/specs/<area>/app-*.spec.ts` | `pwsh desktop/scripts/e2e.ps1` |
| Resources | idle and streaming CPU, memory, start time, sizes against the budget | `desktop/e2e/specs/measure/*.measure.ts` | `pwsh desktop/scripts/measure.ps1` |
| Live | the user's main paths in the real window against a real model server (any model) | `desktop/e2e/specs/live/live-*.spec.ts` | `pwsh desktop/scripts/live.ps1 -Model <id>` (announced first: it uses the loaded model) |

## Rules every test keeps

- **Throwaway folders only.** Every app or core a test starts gets
  `KYRO_DESKTOP_HOME` in a throwaway folder; the E2E library also points
  `KYRO_HOME` (Kyro Code's home, which the import offer reads) into it, and
  the core tests also `USERPROFILE` and `HOME`. The window and its session
  cores keep the real profile folder: Chromium (WebView2, the browser tool,
  full-page pictures) opens no debugging port when `USERPROFILE` is not the
  user's ("DevTools remote debugging requires a non-default data
  directory"). The core's program that answers Settings gets the throwaway
  one through `KYRO_DESKTOP_TOOL_PROFILE` (honoured only with a throwaway
  home), so the skills Settings › Skills finds in other apps' `~/.claude`,
  `~/.pi` … are the test's. Keys, tokens and the ssh agent of the shell
  running the tests are not passed to the app. The real
  `%APPDATA%\Kyro Desktop`, `%LOCALAPPDATA%\Kyro Desktop` and `~/.kyro` are
  never read or written. Root Go tests run with
  `KH=$(mktemp -d /d/temp/kd-XXXX); KYRO_HOME=$KH KYRO_DESKTOP_HOME=$KH KYRO_KILL_SCOPE=$KH go test ./...; rm -rf $KH`.
- **Ports.** The fake server, WebView2's debugging port and the mock
  frontend take free ports on 127.0.0.1; 8080, 8090, 8091, 8092, 8888 and
  18080 are refused everywhere (the fake server refuses them even when
  asked).
- **No live models, no GPU** in any automated test: the fake server only.
  The live suite (below) is the one exception, run only by hand with
  `live.ps1`, never part of the default run.
- **Own processes only.** The E2E library ends an app with
  `kyro-desktop --quit` on that app's own home (its process tree is ended
  only if it has not gone 15 s later); a core test closes the core's stdin
  (killed 10 s later if still there); a fake server ends when its stdin
  closes.
- **First starts probe local ports.** A core with no model server at all
  asks localhost's usual model ports (8080, 11434, 1234 …) for a running
  server, as Kyro Code does. Tests therefore start with a server set up
  (`settings.json` names the fake one) and reach the connect step through
  `/connect` or Settings, never through an empty first start (see Requests
  in PLAN.md).

## The fake model server (`desktop/test/fakemodel`)

A Go package (and a command) that answers as a model server would:

- **OpenAI-compatible**: `GET /v1/models` (with the fields the engine reads:
  `context_length`, `max_output_tokens`, `capabilities` tools/vision/reasoning,
  `supported_reasoning_efforts`, `loaded`), `POST /v1/chat/completions`
  streamed (SSE chunks, `reasoning_content`, tool calls in pieces by index,
  the finish reason, a usage chunk, `[DONE]`) or whole.
- **Anthropic Messages**: `POST /v1/messages` streamed (`message_start`,
  thinking blocks with their signature, text, `tool_use` with
  `input_json_delta`, `message_delta`, `message_stop`) or whole, and the
  models list in Anthropic's shape (when the request has `anthropic-version`).
  The engine reaches Anthropic's API only at api.anthropic.com, so the core
  and E2E tests use the OpenAI side; the Anthropic side is checked by the
  package's own tests.
- **Records every request** (never a key: only whether one was sent): the
  model, tools offered, system prompt, the last message's role, the newest
  user text, tool results by call id, pictures, effort, the turn that
  answered, the status and the outcome (done, error, dropped, hung, gone).

### Scripts

JSON (or `fakemodel.Script` in Go). For each chat request the first turn
whose `match` holds and that has answers left answers it; `default` answers
the rest ("OK." when there is none).

```json
{
  "models": [{"id": "fake-model", "context": 131072, "reasoning": true}],
  "tps": 200,
  "turns": [
    {"name": "write", "match": {"user": "(?i)write a file"}, "reply": [
      {"reasoning": "I will write hello.txt."},
      {"text": "Writing it."},
      {"tool": "write_file", "args": {"file_path": "hello.txt", "content": "hi\n"}}
    ]},
    {"name": "after", "match": {"tool": "write_file"}, "reply": [{"text": "Done: {{tool_result}}"}]}
  ],
  "default": {"reply": [{"text": "Fake reply to: {{user}}"}]}
}
```

| Part | Fields |
|---|---|
| model | `id`, `context`, `max_output`, `no_tools` (no native tool calls; its tool steps are left out), `reject_tools` (400 when tools are offered), `vision`, `accept_images` (a picture to a model without vision is refused with 400 unless set), `reasoning`, `think_tags` (reasoning streamed in the content between `<think>` tags), `no_reasoning` (reasoning steps left out), `efforts`, `loaded`, `owned_by` |
| match | `user` (regexp on the newest user text, when the last message is the user's), `tool_result` (regexp, when the last message is a tool result), `tool` (that result's tool), `after` (`user` or `tool`), `system`, `not_system`, `any` (the whole body), `model`, `tools` (offered or not), `images` (the newest user message has a picture), `api` |
| turn | `name`, `match`, `times` (0 = any number), `reply` (steps), `finish` (`stop`, `tool_calls`, `length`, `refusal`; default by whether it called a tool), `usage` (`prompt`, `completion`, `cached`; estimated when 0), `headers` (e.g. `x-kyro-week-used-percent`), `tps`, `chunk` |
| step | one of: `error` {`status`, `message`, `type`, `code`, `retry_after`, `headers`} (before any output: the HTTP answer; after: an error event), `drop` (cut the connection), `hang` (send nothing more until the client leaves), `wait_ms` (+ `ping`: keep-alives every second), `reasoning`, `long_reasoning` (n tokens), `text`, `long` (n generated tokens, one a piece), `tool` + `args` (+ `id`); each may set `tps` and `chunk` |

Texts and tool arguments fill in `{{user}}`, `{{tool_result}}`, `{{tool}}`,
`{{model}}` and `{{n}}` (the request's number). Example scripts:
`desktop/test/fakemodel/scripts/smoke.json` (a greeting), `tools.json`
(write, edit, read, shell, a job, jobs, the task list, a question, a plan,
a subagent, a screenshot), `kinds.json` (model kinds, long output, slow first
token, weekly limit, busy, context too long, crash, drop, hang, refusal,
cut at the cap, a big context).

The engine's tool names: `read_file`, `write_file`, `edit`, `glob`,
`grep_search`, `repo_map`, `run_shell_command`, `todo_write`, `workflow`,
`approve_plan`, `ask_user`, `web_search`, `web_fetch`, `screenshot`,
`browser`, `verify`, `try_checks`, `memory` (a script's `save_memory`, its
old name, is still taken as `memory`), `agent`, `jobs`, `lsp`,
`session_search`, `skill`, and with a signed-in Kyro account (Kyro Cloud)
`make_picture`, `retouch_picture` and `make_song`.

### Running it

- In Go: `s, _ := fakemodel.Start(fakemodel.Options{Script: sc})`,
  `s.URL()` (the base URL with `/v1`), `s.Chats()`, `s.WaitRequests(n, d)`,
  `s.SetScript(sc)`, `s.Close()`.
- By hand: `pwsh desktop/scripts/fakemodel.ps1 -Script tools` prints its
  base URL and runs until Ctrl+C.
- From outside (the E2E specs): `GET /_fake/requests?since=N`,
  `DELETE /_fake/requests`, `GET`/`PUT /_fake/script`, `POST /_fake/reset`,
  `GET /_fake/health`.

## Core protocol tests (`desktop/test/coretest`)

`go test ./test/coretest/` (from `desktop/`) builds the core once
(`go build -tags desktop ./cmd/kyro` into a temporary folder; `KD_CORE=<exe>`
uses a built one), then each test makes a throwaway home whose
`settings.json` names a fake server, starts a core in a throwaway project and
talks the wire protocol as the window does, keeping the transcript and state
exactly as the frontend's store does (`reduce.ts`). About 20 s.

- `-short` skips the slow ones (the server going away waits for the engine's
  retries, about 30 s).
- `KD_STRICT=1` fails the tests that stop at a known engine issue (they skip
  otherwise, saying what it is; see "Known issues").

Covered: the trust question; a streamed turn folded into a few appends;
permission once / always / no (with what to do instead, which the model
gets); Bypass running unasked while a change to Kyro's own files (KYRO.md)
is still asked, with no "always"; stop mid-turn (the request ends too);
messages while working (told, take back, after the turn, the queue part);
the commands part, `/help`, `/settings` (dismissed), `/model` with the
model's use picker; `-c`, `/new`, `/resume`; `/rewind`; `/compact` (the
summary request and the `compacted` item); models without tool calling,
without reasoning, with reasoning in think tags, a refused tools request, a
picture sent to a model without vision going to the vision model; a refusal,
the weekly limit, a 400; a dropped stream tried again; `ask_user` answered
and `todo_write`; a subagent asking the model with its own task and coming
back as an `agent` item with its report; a background job as a `job` item
that ends; the server going away mid-stream. Kyro Desktop's own
side: the core says Kyro Desktop (User-Agent `kyro-desktop/…`, the model's
first line, its home; no item or command says Kyro Code); `desktop.changes`,
`desktop.copy` (reply and code), `desktop.settings` and a row's own picker
(a hidden row refused), `desktop.context`, `desktop.state` and the `desktop`
part; a session the window does not show sending about 2 frames a second
(28 when shown). The setup tool (`tool_test.go`,
`TestTheSetupToolSpeaksTheWindowsTypes`) decodes the real core's answers
strictly into the window's types: the doctor, the ports, `mcp doctor`,
`skill list`, a `skill add` of a local folder (asked first with its
question's id; a yes sent for another id asked again; the yes for this one
installs, the list then has it on in its bundle), `skill off`, and
`memory` add, list, a search for "CT 132" and `set_settings`.

A test in short:

```go
s, srv, h := ready(t, sc, HomeOptions{Files: map[string]string{"a.go": "package a\n"}}, StartOptions{Args: []string{"--mode", "auto"}})
s.Idle()
end := s.Turn("write a file")           // sends, waits for that turn's turn_end
p := s.Prompt("permission")             // the open prompt
s.Answer(p, "once", nil)
s.WaitItem("done", func(it Item) bool { return it.Kind == "tool_call" && it.Str("status") == "done" })
s.Run("model", "")                      // a slash command
s.Send(map[string]any{"type": "set_control", "name": "model", "value": "fake/other"})
```

## E2E in the real window (`desktop/e2e`)

`pwsh desktop/scripts/e2e.ps1` builds the app into a throwaway run folder
(`%TEMP%\kd-e2e-xxxxxx`), builds the fake server, installs the E2E packages
when missing (Playwright 1.66, no browser download), runs the `app` project
and removes the run folder when everything passed. When something failed it
keeps the folder: `results\<test>\` has the failed test's screenshot, screen
text, the backend events it recorded, the window's and sessions' logs and the
fake server's requests. Options: `-SkipBuild` (use `desktop\bin`),
`-AppDir <dir>`, `-Grep <title>`, `-Project mock|app|measure`, `-Keep`.

Without the script: `cd desktop/e2e && npx playwright test --project=app`
(global setup builds what is missing; `KD_APP_DIR` points at another build).
Keep `KD_RUN_DIR` short: WebView2's data folder nests deep in each home, and
a long path made the Playwright worker crash.

### The library

`import { test, expect } from "../../lib/fixtures.ts"` gives the `launch`
fixture (and `app`, one launched with the defaults). `launch(options)`:
a throwaway home, a fake server playing `script`, the window started with
`KYRO_DESKTOP_CDP_PORT` on a free port, Playwright connected over CDP, a
recorder of every backend event installed, and (when a folder is opened)
the first session ready. Options: `script`, `fake` (share one server),
`noServer`, `model`, `vision`, `subagent`, `trust` (default true),
`settings`, `files`, `git`, `kyroCode` (files of a fake `~/.kyro`, for the
import offer), `prefs`, `folder` (true = the project, a path, or false),
`env`, `waitReady`, `home` (start again in a kept home).

`App`:

| Member | Does |
|---|---|
| `page`, `browser` | Playwright's page (the window's) and connection |
| `home` {root, dir, user, project}, `fake`, `pid`, `webviewDir` | the throwaway folders, the fake server, the window's process |
| `call(method, ...args)` | a backend method by its Go name (`"Boot"`, `"OpenSession"`, `"Command"` …), as the frontend calls it |
| `sessions()`, `waitReady()` | the running sessions; wait for one to be ready |
| `events(name?)`, `waitForEvent(name, pred)`, `clearEvents()`, `protocolEvents()` | the backend events recorded (`kd:frame`, `kd:session`, `kd:alert` …) and the session protocol's events inside the frames |
| `screenText()`, `waitForText(text)` | what is on screen |
| `byRole(role, name)`, `click(role, name)`, `clickLabel(label)` | find and click by role and accessible name, or by label, text or title |
| `composer()`, `sendMessage(text)` | the message box; type and send with Enter |
| `screenshot(name)` | into the test's results (`shots\`) |
| `measure(seconds)` | the app's processes (window, cores, WebView2): private and working set MB, CPU ms and % of a core |
| `front()` | brings the window back (from minimised too) |
| `quit({keep})` | `kyro-desktop --quit` on its home, the fake server stopped, the folder removed |

### The specs there now

- `specs/smoke/app-smoke.spec.ts`: the app starts on the fake server, a
  message typed in the window gets its streamed reply on screen.
- `specs/joins/app-joins.spec.ts`, the joins whatever the frontend draws:
  two sessions in two projects at once; a second launch with a folder
  handing it over (`kd:open`) and exiting; quitting while Kyro works
  (marked, see Known issues); a conversation closed and opened again
  (marked); a permission asked and answered from the window; the import
  offer reading a fake `~/.kyro` and leaving it byte for byte as it was;
  the projects list with the live session; the trust question answered
  from the window; a setting changed through `desktop.setting` saved in
  `settings.json`; the window's maximised place kept after a restart; the
  changes view after a turn.
- `specs/packages/app-packages.spec.ts` (with `-PackageDir`): the portable
  app and the installed app each run a session; install and uninstall in a
  test root.
- `specs/tour/app-tour.spec.ts`, the boards' main paths as the user takes
  them in the real window: the welcome of an empty session, an Ask-mode
  permission card answered from the window, the turn's proof (one tile a
  turn), the work, changes and sessions views (the live conversation
  listed), the palette, the composer's Options, Attach and Context
  popovers, Settings; a question card, the every-time guard in Bypass (a
  change to KYRO.md, two answers only, declined), a refusal said once;
  streaming with a message sent after the turn (shown once) and nothing
  moving once idle; the first run from welcome to the trusted project.
  `KD_SHOTS=<folder>` also saves a screenshot of each screen.
- `specs/asks-app-*.spec.ts`, everything Kyro asks and the window's own
  questions, each answer checked where it lands (the file, the rule saved,
  what the model was told, the goal's state, trusted.json): permission
  cards (once, don't ask again, no with words, Esc, keys, typing held as a
  card arrives, Auto and Bypass, the card's mode control, a subagent's
  card, a card answered elsewhere); the every-time guards (Kyro's own
  files, a user account, keys on the desktop, a run as another user,
  stopping a program the test started itself; never answered by waiting,
  Bypass or typing); `ask_user`, `/plan` and Plan first, `/goal` agreed,
  carried on until met, paused, replaced, cleared; the folder trust
  question, Quit and Close while working, Run a task in the background, a
  background job, a session not on screen calling (its toast and Open), a
  second launch's folder, a core that ends unasked, `/fork`, Delete; nothing
  moving while a card waits. `KD_SHOTS=<folder>` saves the key screens.
- `specs/work-app-*.spec.ts`, the work and its views, each action checked
  where it lands (the project's files, git, the core's items, the saved
  conversations, the processes): the task list; a workflow through all five
  phases with its builder, critic, reviewer and fixer, and one stopped while
  its reviewer works; agents inside the turn and in the background, watched
  and stopped (their command ends with them); background jobs (live
  output, the port a server serves, copy, Stop, S, the panel's Stop, Stop
  all); the bench (picker, your own prompt, a run beside the conversation,
  its judged card, the work view's Bench, stops); the Changes view (every
  scope, letters, word highlights, previous / next, a patch git applies,
  undo and redo); Pictures (real screenshots at both widths, reviews, a
  fault named, the filters, the viewer); Sessions (timeline, undo and redo,
  export, rename, search, rewind, fork, resume, delete); a git commit.
  `work-lib.ts` is their library; `KD_SHOTS_WORK=<folder>` sets where the
  key screens go.
- `specs/remote-app-viewer.spec.ts`, remote control watched from the web
  page: a real Kyro console on this computer (`lib/console.ts` runs
  `lib/console_up.py`: the console of the kyro-console checkout
  `KD_CONSOLE_DIR` as its own tests run it, its fake engine, a throwaway
  data folder, free ports, three test accounts with two-step on, made for
  the run) and the installed Edge as the page. The window signs in with the
  device code approved by the test account; the page shows the history and
  a turn streaming, sends a message, answers cards yes and no with words and
  stops a turn; another account and a browser not signed in get nothing;
  the window counts the page (1 watching, 0 when it leaves), says why after
  the page's End, and its own off ends the page in Kyro Desktop's words; a
  phone-wide page has no sideways scroll. Skipped without `KD_CONSOLE_DIR`
  (`KD_CONSOLE_PYTHON` names the Python, `KD_RC_SHOTS` a folder for the
  screenshots of both sides).
- `specs/cloud/app-cloud.spec.ts`, Kyro Cloud in the real window against a
  real Kyro console on this computer (`lib/console.ts` with `fakeCloud`:
  the console of `KD_CONSOLE_DIR` with its `tests/fake_cloud.py` in place of
  the service, a throwaway key) and the fake model server for a local
  model: (1) the Kyro Cloud card's Sign in: the device code, approved by
  the test member on the console's stdin (`approveCode`, no browser), then
  Show folder before any file was made (Kyro makes the folder; the file
  manager's call is caught, no Explorer opens); (2) the model
  flyout lists Sparky under "Kyro Cloud", picked; (3-4) Sparky's
  make_picture reaches the fake service and the picture shows in its row
  (decoded, at least 256 px, `/kd/blob/<sha>`), in the Pictures tab and in
  the viewer; (4b) a picture attached (Attach › Picture…) and changed: the
  edit reaches the service with the picture and the new one shows; (4c) an
  animation: its still with "▶ moving", the GIF in the viewer; (5) a song:
  the player loads (about 2 s), plays muted, the lyrics unfold, and a
  picture opened while it plays opens over the conversation: it plays on,
  Esc leaves the place as it was; (5b)
  seeking in WebView2 (`seekable.end(0) > 1`, a seek to 1.0 lands within
  0.15 s: Range through the window's file server); (10) remote control on,
  then another song: the console holds the pictures and no song or GIF;
  (6) the window reloaded: the picture and the song again; (7) quit,
  started again and the conversation reopened: the history shows the
  pictures and the player, a history thumbnail opens the viewer over it
  (the GIF plays, its turn, never "earlier"; Esc leaves the place), the
  Pictures tab lists the three made pictures again, each with its turn;
  (7b) the blob cache deleted: both play again (copied from the
  files by their SHA-256), the song file changed: "The song file is no
  longer at …"; (9) the member switched off (`setCloud`): a local model's
  make_picture says so in its row and reaches nothing, the picker loses the
  group, the Settings card says the console's line; a phone-narrow window
  with no sideways scroll; (8) signed out in another home: no group, the
  card says to sign in, no make_picture offered; the fake service's key in
  none of the console's logs, rows or audit. Skipped without
  `KD_CONSOLE_DIR`; screenshots (`kd-cloud-*.png`, light and dark) go to
  `KD_CLOUD_SHOTS`.
- `specs/smoke/mock-smoke.spec.ts`: the frontend loads on its mock backend
  in Edge without an error.
- `specs/cloud/mock-cloud.spec.ts`, Kyro Cloud against the mock in Edge
  (dark and light): the mock's cloud scenarios with their files served by
  `page.route("**/kd/blob/**")` (the PNG and GIF fixtures of
  `e2e/fixtures`, a WAV made in `cloud-lib.ts`: the mock has no blob route,
  and data: or blob: sound is blocked by the page's rules): the picture
  decoded, the animation's still with its badge and its GIF in the viewer
  over the conversation (not the Pictures view in its place: a song playing
  under it plays on, the conversation is not drawn again and keeps its
  place), the song loaded unplayed, played muted and seeked, the lyrics,
  Save a copy… with the picture's, the song's and the GIF's SHA-256, a
  reopened history with earlier media, a song gone, a song in view loaded
  unplayed (its player reads the file's head once in view), a style that
  says a tag twice (one tag each, no page error), an older song (Open
  file), one the window cannot play ("Kyro Desktop cannot play this
  file."), the history's pictures in the viewer (one the Pictures tab
  lists among its pictures, one it does not on its own, "3d ago", never
  "just now"), the Settings card in all eight states of `desktop.cloud`
  (the servers list the Kyro console and OpenAI), its Sign in through the
  console's code box (then Kyro Cloud on) and Show folder
  (`desktop.cloud_folder`, then the file manager), the model picker's
  "Kyro Cloud" group with Sparky while on and none while off, a
  phone-narrow window with no sideways scroll in the page or the
  conversation's scroller and every song tag inside its card (a long style
  shortens with …), and the sessions view's media lines of a saved
  conversation (a song of 119.6 s says 2:00) with Open and Show in folder.
- `specs/cloud/mock-live-signout.spec.ts` (no page): the live Kyro Cloud
  spec signs the device out in a `finally` around its steps, so a failed
  step never leaves the owner's approved device signed in on the console.
- `specs/settings-app-skills.spec.ts`, Settings › Skills in the real window
  against local git repositories made in the run folder
  (`lib/home.ts` `makeSkillRepo(dir, files)` and `commitSkillRepo`: absolute
  paths, a throwaway git identity, never `~`, never the network): a
  collection pasted, its pick list with two ticked, installed with its
  commit shown; a skill switched off (`aria-checked` false,
  `skills_disabled` in the home's settings.json, the next new
  conversation's request without it in `# Skills`) and on; a commit
  upstream, Update showing the change, its yes; the bundle removed through
  the inline confirm; a Claude plugin with a hook and an MCP server asked
  about with its programs offered off, installed off, "Turn on…" naming the
  hook command, Kyro Code's plugin.json left as it was; a link Kyro cannot
  read (E1); Found on this computer with a fake Kyro Code home
  (`launch({kyroCode})`) listing and importing its skill into Kyro
  Desktop's own folder. The pick list says where the skills are from with
  the repository's commit, the row shows it, and Remove's confirm names
  the fake Kyro Code home's folder and says Kyro Code loses it too (the e2e
  homes share: `KYRO_HOME` is set), the folder gone after.
- `specs/settings-app-memory.spec.ts`, Settings › Memory in the real
  window: notes seeded in the memory folder (yours, the project's, a
  machine's record on a TEST-NET address; the folder read from the
  backend's `get_settings`: Kyro Code's, as the e2e homes set `KYRO_HOME`)
  listed with no session; a search for "CT 132" finding the note and the
  machine; a note changed, moved to yours and deleted, each in its file;
  the switches writing `memory` and `memory_auto`; a fake-model script
  calling the `memory` tool ("saved ·" in the conversation, the note in the
  section on the window's next focus); Share with Kyro Code on. A second
  test closes every session first: Memory and Skills list with none, and
  Show folder asks the core for memory's folder (`openEngineFile` memory,
  caught: no Explorer window).
- `specs/mock-skills.spec.ts` and `specs/mock-memory.spec.ts`, the two
  sections against the mock in Edge (`settings-mock-lib.ts`), dark and
  light at 1440 px and at 390 px (nothing scrolls sideways: the page, the
  settings' scroller, every card in its section, the offenders named):
  Skills' lists (the core's format words), a switch off and on, a link
  added through its one question, a collection's pick list (where the
  skills are from and what each carries above and in the rows; Install off
  while nothing is ticked, Cancel installs nothing), a source that changed
  after its answer (asked again with the engine's warning, then
  installed), a link Kyro cannot read, a plugin's programs turned on
  through their question, a bundle turned off (its skills with it), Check
  for updates (one list, its button Update, what each changes; nothing new
  the second time), a bundle shared with Kyro Code removed with the inline
  confirm (the folder deleted, Kyro Code loses it too), a plugin added in
  Extensions removed as Extensions does, Import… from Claude Code (its own
  pick list with each skill's line is the one question), Use in place;
  Memory's switches and Show folder (`openEngineFile` memory), its notes, a
  search for "CT 132" (note and machine, the machine's line not repeating
  its label), the chips and the kind filter, a note changed and its change
  undone (Undo then goes back to it, as the core's store does), moved to
  yours, deleted, one added and a password refused in the form (the
  refusal gone once the text changes), a note saved elsewhere shown on the
  window's focus, what was done on a machine and one forgotten, the
  switches; both sections listing with every session closed; each
  section's empty, loading and error looks ("skills state …", "memory state
  …": the error said once), the link rows from Extensions and
  Instructions, and Search settings finding the new rows; memory at the
  design's most ("memory state many": 2,000 notes, 200 machines with 30
  visits each) shows a page of 50 notes and 20 machines (under 4,000
  elements), Show more brings the next, an opened machine all 30 visits,
  and a focus with nothing changed asks for the stamp alone.
  `KD_SHOTS=<folder>` saves every state's screenshot.
- `specs/mock-session-review.spec.ts`, the kd-014 review's window findings
  against the mock in Edge, headless: the Sessions view's "Your messages"
  drawn whole with its column scrolling to the last message at 1440x440;
  Page Up moving the chat at once after a chat is picked in the rail (also
  the one on screen); one Esc keeping a form typed in Settings (Add an MCP
  server) and the next closing Settings, one Esc closing it with nothing
  typed.
- `specs/measure/resources.measure.ts`: the resource probe (below).

### Adding specs

Each frontend area has its own folder, `desktop/e2e/specs/<area>/`
(`shell`, `composer`, `panel`, `settings`, `palette` …): `app-*.spec.ts` run
in the real window, `mock-*.spec.ts` against the mock frontend
(`mockURL` fixture: Vite with `--mode mock` on a free port, opened in the
installed Edge, `channel: "msedge"`). Prefer roles and accessible names
(`getByRole("button", { name: "Send" })`) over CSS classes, and check what
the user sees (`waitForText`) or what reached the model
(`app.fake.chats()`), not the frontend's internals.

```ts
test("a permission card", async ({ launch }) => {
  const app = await launch({ script: { turns: [{ match: { user: "^write" }, reply: [{ tool: "write_file", args: { file_path: "a.txt", content: "x" } }] }] } });
  await app.sendMessage("write it");
  await app.click("button", /allow once/i);
  await app.waitForText("a.txt");
});
```

### Kyro Cloud's console commands (`lib/console_up.py`)

The local console reads its stdin line by line (EOF ends it) and answers
each command with one line, `ok …` or `error …`: `approve <account>
<user_code>`, `cloud <account> on|off`, `cloud all on|off`, `requests` (the
cloud rows by api), `leaks` (the fake service's key in the console's logs,
rows and audit: a count), `blobs` (the files remote control uploaded),
`fake` and `fake reset` (what reached the fake service). `KD_FAKE_CLOUD=1`
starts the checkout's `tests/fake_cloud.py` with a throwaway key, its
pictures drawn as a sunset (the sky moves on with each one) and its
animation the fixtures' GIF; `KD_CLOUD_URL` / `KD_CLOUD_KEY_FILE` (the real
service) are taken only with `KD_CLOUD_KEY_OK=1`. `lib/console.ts` has them
as `ask`, `approveCode`, `setCloud`, `cloudRows`, `keyLeaks`,
`remoteBlobs`, `fakeRequests`, `fakeReset`. Kyro Code's own end to end
(`cmd/kyro/cloud_e2e_test.go`, tag `e2e`) runs the same console:

```
KD_CONSOLE_DIR=<kyro-console checkout> go test -tags e2e -run TestCloudE2E -timeout 30m ./cmd/kyro/ -v
```

## Resources (`desktop/scripts/measure.ps1`)

Builds the production app (or `-SkipBuild`/`-AppDir`), then measures with the
real window on the fake server, and prints the table of ARCHITECTURE.md
section 9 with each figure, its target and pass/fail; the JSON (with every
sample's detail) goes to `-Json` (default `%TEMP%\kd-measure-<time>.json`).

1. Start: the window's first paint and the first session ready, from the
   process's launch; a cold start (new home) and a warm one (same home).
2. Idle with the window in front, one idle session: CPU % of one core and
   private / working set memory per process kind.
3. Idle minimised.
4. A reply streamed at 1,000 tokens a second (20,000 tokens): CPU per
   process kind, frames a second received by the page, and the page's
   script + layout + style time per frame (CDP `Performance.getMetrics`).
5. Two more sessions in two more projects: how long each takes to be ready
   after `OpenSession`, and the private memory each adds.
6. `idleSessionMinutes` set to 1: whether the unseen idle sessions end.
6b. With `-Media` (`KD_MEASURE_MEDIA=1`), last, in a home of its own: idle
   with the window in front and a conversation open that holds what Kyro
   Cloud makes. A turn of the session's own is written to its log, the app
   quits, the log gets a picture, an animation (GIF and still) and two
   90 s songs (WAV, about 2.9 MB each) as `media` events with their files
   in the home's media folder, and the app is started again on it (reopened
   at start, else `OpenSession` with its path, else chosen in the sessions
   rail). It is measured once the core has copied the files into the
   window's cache: idle CPU (< 0.5 % of a core), private memory in all
   (<= 320 MB), of the core (<= 80 MB) and of WebView2 (<= 200 MB), with a
   note of the pictures and players shown and the animations running.
   Nothing should move (the animation is its still; the GIF plays only in
   the viewer) or grow (a song is a file-backed blob, never held in memory;
   a reopened conversation's players, `preload="none"`, read their file
   only when played).
7. Sizes: both programs, the installer and portable exe (`-PackageDir`),
   the frontend's gzip size.

`-Quick` samples 10 s instead of 60 and skips step 6 (about 1 minute in
all, 2 with `-Media`); `-IdleSeconds n` sets the samples' length. The
Kyro Cloud check of SPEC 7.3 is `pwsh desktop/scripts/measure.ps1 -Quick
-Media`, its figures set beside an earlier run's with `-Baseline`.

## Packages (`desktop/scripts/package.ps1`)

`pwsh desktop/scripts/package.ps1 -Version 0.1.5` builds the app into
`desktop\bin` (or `-SkipBuild`) and makes, in `-Out` (default
`desktop\bin\packages`):

- `KyroDesktop-Setup-x64.exe` (about 21 MB): the per-user installer, a Go
  program (`desktop/build/installer/setup`) carrying the window and the core
  gzip-compressed. It installs into `%LOCALAPPDATA%\Programs\Kyro Desktop`
  without administrator rights, adds the Start menu entry "Kyro Desktop",
  "Open in Kyro Desktop" on folders and folder backgrounds in Explorer, App
  Paths (`Win+R kyro-desktop`) and its uninstall entry, all under HKCU; asks
  a running Kyro Desktop to quit first; asked, it offers a desktop shortcut
  (an update keeps one that is there); `/S` is silent (the updater), `/D=`
  another folder, `/desktop` a desktop shortcut. "Uninstall Kyro
  Desktop.exe" `/uninstall [/S] [/purge]` removes it, keeping
  `%APPDATA%\Kyro Desktop` and `%LOCALAPPDATA%\Kyro Desktop` unless purged
  (or the question answered yes). It says so when the WebView2 runtime is
  missing (never on Windows 11). No NSIS is needed (none is installed here,
  and installing it needs administrator rights); the plan's NSIS features
  are all in the Go installer.
- `KyroDesktop-x64.exe` (about 53 MB): the portable app, the window with the core
  inside (`-tags portable`); the core goes once into `Kyro Desktop Data\bin`
  beside it, and its home is that folder.
- `checksums.txt`: `<sha256>  <name>` per file, as the updater reads it.

The names carry no version (it is in each program's file details and the
release's tag `desktop-v<v>`), so the download links stay the same from one
release to the next; the updater also takes the first builds'
`KyroDesktop-Setup-<v>.exe`.

Tests: `go test ./build/installer/...` installs and uninstalls with a fake
payload in a test root (registry under `HKCU\Software\KyroDesktopTest`,
removed after); the E2E specs in `specs/packages` (with
`-PackageDir desktop\bin\packages`) run the real installer silently with
`KD_SETUP_TEST_ROOT`, start the installed app and the portable app on the
fake server, and uninstall. With `-PreviousSetup` (the last release's
installer, `KD_PREVIOUS_SETUP`) the spec also installs that release with a
desktop shortcut, runs it, installs this one over it silently as the
updater does, and checks that the shortcut stays and points at the app, the
uninstall entry and the window say the new version, and the uninstaller
removes it all. Nothing is ever installed for real by a test.

## macOS (`desktop/scripts/package-macos.sh`)

"Kyro Desktop.app" is built on a Mac, by `.github/workflows/macos-build.yml`
on a GitHub-hosted one (`macos-26`, Xcode pinned): the frontend's tests
(the Mac's keys among them: `lib/ui/keyname.test.ts`), the Mac's own Go
tests (`go test -run 'Mac|Darwin|LoginPath' ./internal/ui`: the login
shell's PATH and its desktop.log line, the editors, Quit that never holds
up a logout, the files never opened, the screenshot tool, the clipboard's
picture with `KYRO_TEST_CLIPBOARD=1`), the app (universal, signed ad hoc),
and three starts: Apple silicon's and Intel's (Rosetta) with a throwaway
home, and one as the Finder starts it (`open`), whose desktop.log must say
which PATH the login shell gave. Each page loads and reaches the app
(desktop.log's "a window's page started") and the app is still running
15 s on; a picture of the first window is kept. Kyro Code's
`kyro-darwin-arm64` and `-amd64` are built, signed and started there too.
`checks.yml`'s macOS job vets the desktop module with cgo and runs the same
Go tests on every push. Installing and opening them: [MACOS.md](MACOS.md).

## Known issues the tests found

The tests mark a fault known and reported: core tests skip at the point
unless `KD_STRICT=1`; E2E specs are `test.fail` (shown as expected
failures) unless `KD_STRICT=1`, and turn red once fixed, when the marker
comes off.

None is open now. Fixed and turned into plain checks: the `state` event's
`status` part (the window now knows a session works, so `Quit(false)` asks),
`OpenSession` with a conversation's path, reasoning streamed in `<think>`
tags inside the content (it streams as thinking), and an OpenAI-compatible
`refusal` (the notice "The model declined to answer: …", the declined text
not kept). `TestTheSetupToolSpeaksTheWindowsTypes` runs the built core's
setup tool (doctor, ports, mcp) and decodes each answer strictly into the
window's types, so a renamed field fails it.

## Live (`desktop/scripts/live.ps1`)

The main paths in the real window against a real model server, so the app
is proven with whatever model is loaded, not only the fake one. Not part of
any default run: the specs skip without `KD_LIVE_MODEL`, and the `live`
Playwright project is run only by the script. It never starts a model
server and never loads or switches a model.

```
pwsh desktop\scripts\live.ps1 -Model Lyra -Vision
pwsh desktop\scripts\live.ps1 -Model Nova -Grep "L3:|L4:" -SkipBuild -Shots <folder>
```

The script refuses to start while one of `-HoldFiles` exists (the owner's
"no GPU now" switches), checks that `-Model` is listed and loaded at `-Base`
(default `http://127.0.0.1:8090/v1`), reads the server's key from `-KeyFile`
into the variable `-KeyEnv` (default `KC_LIVE_KEY`; never printed, written
or put on a command line), builds the app into a run folder under
`-RunRoot` (default `D:\temp\kdl\<id>`; `-AppDir` or `-SkipBuild` to use a
built one) and runs the `live` project. Every app gets a throwaway home in
the run folder (`KYRO_DESKTOP_HOME`, `KYRO_HOME`), `KYRO_KILL_SCOPE` the run
folder, `KYRO_NO_LOCAL_SCAN=1`, and `reserved_ports` 8080, 8090-8092, 8888
and 18080 in its settings; its server is saved with `key_env`, never with
the key. Screenshots (`<model>-<step>.png`, dark, 1440 × 920) and
`live-results-<model>.json` (each scenario's status, time, notes, every
request it made, its screenshots) go to `-Shots` (default
`<RunRoot>\shots\<model>`). The run folder goes when everything passed
(`-Keep` keeps it); a failure keeps it with the failed scenario's
screenshot, screen text, events and logs in `results\`.

The specs are driven only by the environment the script sets:
`KD_LIVE_MODEL`, `KD_LIVE_BASE`, `KD_LIVE_KEY_ENV`, `KD_LIVE_VISION=1` (the
model takes pictures), `KD_LIVE_SHOTS`, `KD_LIVE_OUT`. Each app talks to
the server through a recording pass-through proxy (`live-lib.ts`) on a free
port: what the app asked (model, effort, sampling fields, tools, pictures)
and what came back (sizes, finish, usage, tok/s) are checked and recorded;
no header is kept, so never a key. Every request is checked to name
`-Model`, and every turn's replies to show no raw thought, tool call or
template tokens (`<think>`, `[THINK]`, `[TOOL_CALLS]`, `<|im_start|>`, DeepSeek's `<｜…｜>` and DSML …).
Assertions check behaviour (a file written and run, a card answered from
the window, a stream stopped, what reached the model), never a model's
exact words, nor the order of its steps (a tool row is found by its item,
not by the file it names: a model may look for hello.py before writing
it); timeouts are generous (a tool task may take minutes).

| Id | Scenario |
|---|---|
| L1 | First run: the welcome's "Any server by address", the project picked and trusted, the live address, the key as `$KC_LIVE_KEY` (the key field takes `$NAME`: the server is saved with `key_env`), the server named, the loaded model taken and listed as loaded and current; the key is nowhere in the home; a first reply (or, from a model that wrote its words only in its thinking, the notice that says so with the thought folded) |
| L2 | A Markdown reply with a code block: headings, a list, highlighted code, no `<think>`, tool-call or template markup in it; thinking folded (a thought of 10 s or more as "Thought for …", a shorter one opened with Ctrl T); a turn that only talked has no footer, its speed is the status bar's "last reply" and the Session tab's; the status bar's tokens; no sampling field the user did not set |
| L3 | Ask mode: "create hello.py … then run it": a permission card for the write and one for the command (the shell's, or Kyro's checks', "Kyro wants to run these checks", which its tools steer a model to), answered from the window; the write's row with its diff, the command's output "5" (or the check that passed comparing it), the footer's files and figures; the Changes view lists hello.py |
| L4 | An edit to hello.py shown as a diff (card and row); Undo this turn in the Changes view; the file as it was, and the view offering Redo this turn (never a second undo, which would take back an earlier turn) |
| L5 | A long story stopped mid-stream: idle at once, "Stopped", the server's request ended, the box usable; then a message sent "After this turn" (the split Send) while a turn works: queued, sent when the turn ends, answered |
| L6 | Plan first in Options: the next message plans; the plan approval card; Build it now; the work done |
| L7 | Bypass chosen in Options (never a start mode), a fresh folder: a small page made and checked; no card asked (a guard asked would be declined, never allowed); the proof and picture rows shown |
| L8 | Options' reasoning effort changed (the levels waited for as the window shows them; a server that lists levels the window does not offer fails it): the next request carries it; the Context popover and the status: the model's window as the server lists it |
| L9 | With `-Vision`: a PNG attached with the Attach button; the model says what is in it (a red disc); the request carried the picture to that model |
| L10 | While a real reply streams: the app's CPU and private memory by process (window, core, WebView2), then idle after the turn; the model's tok/s (the app's and the proxy's); set against the budget in the notes (the resource probe is its gate); after the turn no endless animation runs and the CPU is near nothing |
| L11 | A second session in a second project (Ctrl Shift O) opened while the first works: both finish; the rail switches between them, each with its own conversation |
| L12 | Settings › Skills' Add from a link with `https://github.com/anthropics/skills/tree/main/skills/pdf` (network): its one question (Skill pdf, its commit), Install, the switch on; the next new conversation lists pdf in `# Skills` (the proxy keeps each request's system message) and a task that names it loads it (a skill call) |
| L13 | The same skill turned off there: the next new conversation's request lacks it in `# Skills`, and its start is otherwise the same |
| L14 | Memory across two sessions in two projects through a fake `ssh`/`pct` first on the core's PATH (`launch({env})`; TEST-NET addresses only; a pre-flight stops the run unless `ssh -V` says KCS-FAKE-SSH): the first records the machine 192.0.2.4 CT 132 and its note; the second project's session finds them without asking (in a user message or a memory search, never in the system message) and uses them; an unrelated new conversation there reads nothing and its first request's prefix (system and tools) equals the one before |

`specs/live/live-cloud.spec.ts` is Kyro Cloud live: the real window
against production (`KD_LIVE_CONSOLE=https://kyro.skynest.uk`), a
throwaway home signed in with a device code the owner approves (printed;
the spec waits up to 10 minutes), Sparky picked, "Make a picture of a
lighthouse at dusk." (at least 512 px wide) and "Make a 20 second
instrumental song called Harbour Lights." (15-25 s, played and seeked),
with the same checks as `app-cloud.spec.ts` (`specs/cloud/cloud-lib.ts`),
then signed out, in a `finally`: whatever step failed, the device is
signed out on the console too (a sign-out that fails says to remove the
device on the console's devices page). It is skipped without `KD_LIVE_CONSOLE` and runs only by
hand, announced (it takes the shared picture and song queue for a few
minutes): `npx playwright test --project=live specs/live/live-cloud.spec.ts`.

## Live checklist (by hand, announced first: it loads models)

What the live suite does not cover yet:

On the owner's PC, with Kyro Desktop installed or from `desktop\bin`:

1. Import from Kyro Code (servers, sign-in), then a Kyro console model
   (the loaded one): a turn with tools, a permission card, answer now.
2. A cloud provider with vision: a pasted picture.
3. A local server without tool calling; one with reasoning on and off.
4. A long streamed reply; a workflow; a subagent; a background job.
5. Two sessions in two projects at once; close while working; reopen.
6. The window minimised during a turn: the notification, click to return.
