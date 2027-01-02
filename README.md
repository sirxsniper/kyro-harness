<p align="center">
  <img src="docs/brand/banner.svg" alt="Kyro Code: the terminal coding agent for any model" width="720">
</p>

<p align="center">
  Bring your own model: on your own GPU, any OpenAI-compatible server, or Anthropic's Claude.<br>
  One binary for macOS, Linux and Windows.
</p>

<p align="center">
  <a href="#install">Install</a> ·
  <a href="#a-tour">Tour</a> ·
  <a href="#tools">Tools</a> ·
  <a href="#commands">Commands</a> ·
  <a href="#permission-modes">Permissions</a> ·
  <a href="#models-and-servers">Models</a> ·
  <a href="#extend-it">Extend</a> ·
  <a href="#plugins">Plugins</a>
</p>

<p align="center">
  <img src="docs/screenshots/fix.png" alt="Kyro fixing a bug: reading the file, editing it with a red and green diff, running the checks and reporting them passed" width="900">
</p>

## Why Kyro

<table>
<tr>
<td width="50%" valign="top">

**Native to Qwen3.8**<br>
Built first for Qwen3.8-Flash-Next and Qwen3.8-27B. Kyro speaks their own tool-call format, uses the tool names they already know and keeps their reasoning between steps, so calls land right the first time with no retries.

</td>
<td width="50%" valign="top">

**Kyro checks its own work**<br>
When a change is finished, Kyro runs the project's checks itself and the turn ends with ✓ Checked; a failure goes back to the model to fix. If there is nothing it can run, it says so plainly.

</td>
</tr>
<tr>
<td valign="top">

**You choose the freedom**<br>
Ask before every change, Auto with a free hand that still stops before anything risky, or Bypass that runs tools and commands without asking while its questions and plans still come to you. Disasters are blocked (only Bypass can be set to allow them), and with git installed every turn is snapshotted.

</td>
<td valign="top">

**Every number in view**<br>
A context bar that turns amber and red before it compacts, writing, prefill and first-token speed, prompt cache, reasoning level, running jobs and agents, and the git branch, always on screen.

</td>
</tr>
<tr>
<td valign="top">

**Knows your model**<br>
Context window, longest reply, pictures or text only, and reasoning levels are read from the server the moment you connect. Long sessions compact themselves before the window fills.

</td>
<td valign="top">

**One file, one command**<br>
A single binary with nothing to install beside it, on macOS, Linux and Windows. Starts in about 20 ms, idles in about 16 MB, and updates itself.

</td>
</tr>
</table>

## Install

macOS and Linux:

```sh
curl -fsSL https://kyro.skynest.uk/kyro-code | sh
```

Windows (PowerShell):

```powershell
irm https://kyro.skynest.uk/kyro-code | iex
```

Both lines run the installer in this repository. If kyro.skynest.uk does not answer, the [install guide](docs/install.md) has the same installer straight from GitHub.

Then type `kyro`. Where no folder on your PATH can take it, the installer says what to type first, or open a new terminal.

The [install guide](docs/install.md) has each system step by step, a ten-minute tour to try every feature, updating, and removing Kyro cleanly.

The Windows builds are not signed: the project is ready for free code signing from the SignPath Foundation but has not applied yet, so every release is unsigned ([code signing policy](docs/CODE_SIGNING_POLICY.md)). Kyro sends nothing to the project; the [privacy policy](docs/PRIVACY.md) lists every connection it makes.

## Get started

1. Open a terminal in a project folder and type `kyro`.
2. Say whether you trust the folder, then pick your model server. Kyro finds servers already running on your machine and reads everything else from the server itself.
3. Type what you want done.

`/` lists every command, `@` attaches a file, `!` runs a shell command yourself, `shift+tab` cycles Ask, Auto and Bypass, and `esc` stops Kyro at any moment.

## A tour

<table>
<tr>
<td width="50%"><img src="docs/screenshots/start.png" alt="The start screen"></td>
<td width="50%"><img src="docs/screenshots/permission.png" alt="A permission prompt in Ask mode"></td>
</tr>
<tr>
<td align="center"><sub>A clean start: the model, its context window, the folder and the mode.</sub></td>
<td align="center"><sub>Ask mode shows exactly what will change before it happens.</sub></td>
</tr>
<tr>
<td><img src="docs/screenshots/workflow.png" alt="A task run as a workflow"></td>
<td><img src="docs/screenshots/work.png" alt="The work view: the workflow's phases, agents, tokens and times"></td>
</tr>
<tr>
<td align="center"><sub>Bigger work is planned and approved first, then built as a workflow, its steps shown while it runs.</sub></td>
<td align="center"><sub><code>Tab</code> opens the work view: every phase, agent and job, and what each is doing.</sub></td>
</tr>
<tr>
<td><img src="docs/screenshots/settings.png" alt="The settings panel"></td>
<td><img src="docs/screenshots/context.png" alt="What fills the context window"></td>
</tr>
<tr>
<td align="center"><sub>Almost every setting is changed inside Kyro with <code>/settings</code>.</sub></td>
<td align="center"><sub><code>/context</code> shows what fills the window, and when it compacts.</sub></td>
</tr>
</table>

## Tools

What the model can use. Each tool belongs to a group, and the [permission mode](#permission-modes) decides when a group asks first: **read** and **helper** never ask; **edit**, **web** and **run** ask in Ask mode; in Auto only risky steps ask.

| Tool | What it does | Group |
| --- | --- | --- |
| `read_file` | Reads a file with line numbers, in parts for large files. Pictures come back as images. | read |
| `glob` | Finds files by pattern, newest first, skipping `.git`, `node_modules` and the like. | read |
| `grep_search` | Searches file contents with a regular expression. | read |
| `repo_map` | A map of the code: the files other code uses most, with their main definitions as signatures, or the part around a path, word or symbol ([docs/search.md](docs/search.md#a-map-of-the-code)). | read |
| `lsp` | Asks the language server for diagnostics, definitions, references, types and outlines. | read |
| `edit` | Replaces exact text in a file it has read, one change or several in one call (all or none). Typographic quotes and dashes, unusual spaces, spaces at line ends and Windows line ends do not stop a match. Shows the lines added and removed, then only the changed parts with three lines around each as a red and green diff in the code's own colours, lights the words that changed inside a line and names the function or type it changed, added or removed, then the language server's report; a long diff is folded, `ctrl+o` opens it whole ([docs/diff.md](docs/diff.md#in-the-conversation)). | edit |
| `write_file` | Creates a file or replaces all of it. A new file shows as `new, +N lines` with its first lines; a file written over shows as the diff against what was there, with its lines added and removed, like an edit. | edit |
| `run_shell_command` | Runs a command with exit code, output and errors; servers, watchers and long builds run in the background. Commands get no keyboard: one that waits for a password or a yes (ssh, sudo, git) fails at once instead of hanging over the screen. | run |
| `verify` | Runs the project's build, tests, lint and type checks, plus any commands that prove a change. Kyro also runs the project's checks by itself when the model finishes a change. A message from you during a long run pauses it so you are answered first. | helper |
| `try_checks` | Runs commands as checks in the project, a clean copy of the last commit or a copy under the scratch folder, and reports each exit code; it verifies nothing. Reviewers use it to see a plan's checks fail before the change. Each command is judged as it runs in that folder. | run |
| `screenshot` | Opens a page in a headless browser and looks at it, at desktop and phone widths; the picture shows in the conversation in kitty, Ghostty, WezTerm, iTerm2 and Windows Terminal ([docs/pictures.md](docs/pictures.md)). | web |
| `browser` | Uses a page in the same headless browser to test it: opens it, reads it, clicks, types and reports console errors. Acting on a site that is not on this machine asks in Ask ([docs/browser.md](docs/browser.md)). | web |
| `web_search` | Searches the web: your Kyro console's free search (SearXNG) first, then a SearXNG you set (`/settings` → SearXNG address, or `KYRO_SEARXNG_URL`), Exa only as the fallback. No key needed; the line under it says which answered, and a first line tells the model when an earlier one failed. | web |
| `web_fetch` | Reads a web page as clean text. | web |
| `todo_write` | Keeps the task list for a small job of 2 to 6 steps. | helper |
| `workflow` | Builds an approved plan file through build (with its tests, until they pass), critique, review, fix and final checks, with the plan's checks (and any given at its start) run on every verify. It does not start without an approved plan. | helper |
| `approve_plan` | Shows you a plan file to approve and asks what comes next: build it with a workflow, build it now, or keep it for later. Your choice holds until your next message: no workflow starts for a plan you kept or chose to build now. Esc closes it without a choice, and nothing is built. Kyro records the approval itself; a plan changed afterwards needs approving again. | helper |
| `agent` | Hands a task to a subagent with a clean context: a reviewer, a critic, an explorer, or a builder that makes a workflow's build or fix step. It can work in the background while Kyro carries on. | helper |
| `jobs` | Lists the background jobs and agents, reads a job's latest output or an agent's report, waits for one, or stops it. | helper |
| `ask_user` | Asks you one question when the code cannot decide: up to four choices, each with what it means and the recommended one marked, or your own answer in words. With you there to answer, a reply whose last line is a question waits for you: the other calls in that step that change something run only with your approval. | helper |
| `session_search` | Finds words, and the commands run, in this project's earlier sessions (or every project's), when you refer to earlier work. | helper |
| `memory` | Memory between conversations: searches your notes (for every project), this project's and the machines Kyro worked on, saves one fact, or updates or forgets a note by its id. Every call shows in the conversation; nothing of memory is in the system prompt ([docs/memory.md](docs/memory.md)). | helper |
| `skill` | Loads a skill's instructions as guidance when a task needs them; installs skills from a link you give (Kyro shows what they add and asks first). | helper |
| `make_picture` | Kyro Cloud: makes a picture from a description, or changes 1 to 3 of yours; saved in `~/.kyro/media/<project>/` or where `save_as` says, and drawn in the terminal ([docs/kyro-cloud.md](docs/kyro-cloud.md)). Signed in with a Kyro account only. | web |
| `retouch_picture` | Kyro Cloud: removes a picture's background, upscales it, restores a face, or animates one (a GIF and a WebP). | web |
| `make_song` | Kyro Cloud: makes a song with lyrics you give or ones it writes, or instrumental, as mp3 or wav, with its lyrics in a `.txt` beside it. For personal use. | web |
| `mcp_search`, `mcp_call` | Find and run the tools of MCP servers that are not in the model's list (see MCP tools on demand). | helper |
| `server__tool` | Every tool of every connected MCP server. Tools the server marks read-only never ask; the others ask, in Auto too. | MCP |

Calls that only look and need no approval run side by side, up to four at once ([docs/side-by-side.md](docs/side-by-side.md)); `grep_search` also takes plain text, a case choice and lines around each hit ([docs/search.md](docs/search.md)).

Every call of a reply runs or is answered, each result in the order of the calls, the same way for every model ([docs/tools.md](docs/tools.md)).

## Commands

**Work commands** are instruction files, so each one does one job properly. Put a file with the same name in `.kyro/commands/` (the project) or `~/.kyro/commands/` (you) to change one, or a new file to add your own.

| Command | What it does |
| --- | --- |
| `/plan` | The plan mode. Finds out what the work needs, from a change to existing code or from a bare idea in an empty folder ("a website for a hosting company"): what it is for and who uses it, what it must do, how it must look and read, its constraints and what done looks like. It looks up what it can (the project's files, and facts about the subject on the web, each with its source) and asks you only what you decide, one question at a time, the most decisive first. Then it writes a short plan to `.kyro/plans/<name>.md`, shows it, and asks you to approve it and what comes next: build it with a workflow, build it now, or keep it for later; or you say what to change. Writes no code until you choose to build. |
| `/build` | Builds a plan (the one you name, or the latest) with a workflow. Checks the plan for gaps and asks you about each, has you approve it unless you already approved it as it is, then runs the workflow: build, critique, review, fix and final checks, and adds the result to the plan. |
| `/goal` | Asks what should be true when it is done, agrees exact success criteria with you (Kyro records your answer), plans the work with them as its checks, then keeps going, turn after turn, until every one passes in the final checks. /goal status, pause, resume and clear control it; shortcuts (a weakened test, a hard-coded answer) are ruled out. See [docs/goal.md](docs/goal.md). |
| `/review` | A fresh-eyes review in a reviewer subagent: a verdict, then findings by severity and kind, each with file:line, what goes wrong, a fix and a confidence. It changes nothing. |
| `/init` | Writes a `KYRO.md` for the project. |

A command that limits what the model may use (/plan reads, runs only `git` and `ls`, and writes only its plan file until you choose to build it; /review reads and runs `git`) tells the model those limits before it starts, and a refused call says which tool to use instead (`read_file` for `cat`, `glob` for `find`, `grep_search` for `grep`). The command menu shows what to type after each one and what it does with nothing.

Commits, pushes and pull requests need no command: ask in your own words, and Kyro follows its built-in git skill (status and diff first, secrets and build output left out, files staged by name, a message in the project's style, never a force-push or a push you did not ask for).

**Session commands**

| Command | What it does |
| --- | --- |
| `/settings` | Every setting, changed right there. |
| `/model` | Switches the main model, or sets a model for subagents or pictures ([docs/subagents.md](docs/subagents.md)); `/model vision` sets the vision model. |
| `/mode` | Ask, Auto or Bypass. |
| `/effort` | The reasoning level, from the model's own list. |
| `/ultracode` | On your Kyro console: extra passes on every reply, slower and smarter. `on`, `off`, or nothing to switch; offered only for a model that has it. See [docs/console.md](docs/console.md). |
| `/filter` | On your Kyro console: the model's filter, on by default; off, the replies are uncensored. `on`, `off`, or nothing to switch; offered only for a model that has it. |
| `/agents` | How many subagents may run at once (automatic by default, as their model's server runs them; 0 and the main agent does every workflow step itself). On the Kyro console the number is the model's: its chats less the one the conversation uses, so a one-chat model works alone ([docs/subagents.md](docs/subagents.md#on-the-kyro-console)). |
| `/connect` | Servers, keys and tools, with their state. |
| `/context` | What fills the context window. |
| `/compact` | Summarises older turns now. |
| `/repomap [focus]` | The map of the code the `repo_map` tool gives the model, whole or around a path, a word or a symbol. The model does not see it. |
| `/diff` | What changed, file by file: this turn, `/diff earlier` for one before it, `/diff session` or `/diff uncommitted`. `kyro diff` prints it as a patch. See [docs/diff.md](docs/diff.md). |
| `/checklist` | The locked checklist of a big task: every item with how it is proven and what proved it. `/checklist off` drops it. See [docs/checklist.md](docs/checklist.md). |
| `/undo`, `/redo` | Restores the files of the last turn; `/redo` takes the undo back, until the next turn. |
| `/rewind` | Goes back to before an earlier message: files, conversation, or both, and can keep a short note of what was tried. See [docs/rewind.md](docs/rewind.md). |
| `/resume` | Opens an earlier session. Type to search sessions by name and by what was said; `ctrl+r` renames one, `ctrl+d` deletes one. |
| `/fork` | Starts a new session from an earlier message (or a copy of all of this one) to try another way; this session stays as it is. |
| `/worktree` | A session in a git worktree of its own, so two sessions can work on one project: `/worktree new [name]`, `list`, `merge`, `remove`. See [docs/worktrees.md](docs/worktrees.md). |
| `/name` | Names this session, for `/resume`. |
| `/host` | `/host user@host[:/path]` (or `kyro --host`) has the file tools and shell commands work on that machine over ssh, with diffs, permission checks and a backup of every file changed; `/host off` comes back, and `/host` alone offers the machines Kyro worked on. See [docs/host.md](docs/host.md). |
| `/copy` | Copies the last reply to the clipboard (over SSH too). |
| `/btw` | A side question about the conversation, answered apart and kept out of it; it can be asked while Kyro works. |
| `/skill:<name>` | Sends the message with that skill's instructions as guidance, so the model uses it without being asked to look it up; what you write after the name is its arguments, and a skill only you start works too. |
| `/new` | Starts a clean session. |
| `/reload` | Loads skills, plugins, commands, guides, hooks, MCP servers, your own agents, keybindings, the project's notes and permission rules again (memory is in no prompt: nothing to load), and says what changed. The conversation goes on. |
| `/export` | Saves the conversation as Markdown; `/export html` as a page that opens in any browser, tool calls folded, dark and light. |
| `/search` | Finds words in this conversation and shows the message again. Each of your messages also carries a prompt mark, so Windows Terminal, iTerm2, WezTerm and kitty jump between them with their own keys. |
| `/remote-control` | Shares this session with your Kyro console: the page's address and a QR code to open it on your phone, where you see everything the screen shows and do everything its input allows, through the same permission checks. Needs the Kyro account sign-in (`kyro login`), not an API key; `/remote-control off` ends it. `kyro --rc` starts one in the background. See [docs/remote-control.md](docs/remote-control.md). |
| `/memory` | What Kyro remembers between conversations: your notes, this project's and the machines it worked on with what it did there; search, add, change, undo, move (to yours, this project's or KYRO.md) or delete, and memory and automatic saving on or off. See [docs/memory.md](docs/memory.md). |
| `/skills` | Every skill, on or off with enter, grouped by where it came from; `/skills add <link>` (or the first row) installs from a GitHub or GitLab link, a Claude Code plugin or marketplace, pi, DeepSeek Harness, a `.zip` or a folder after showing what it adds; import from another app on this computer, or use its folders in place. See [docs/skills.md](docs/skills.md). |
| `/instructions` | Your instructions for every project (`~/.kyro/KYRO.md`) and this project's (`KYRO.md`): add a line, open the file in your editor, or show what Kyro reads. A project's KYRO.md is made the first time you add to it; a `CLAUDE.md` used until then is no longer read, and Kyro says so. |
| `/jobs`, `/hooks`, `/plugins` | What is loaded and running; `/plugins` says where an import came from and whether its hooks and servers run. `/jobs stop 3` stops one job or agent, `/jobs stop all` every one running. |
| `/mcp` | The MCP servers: turn one on or off, reconnect it, sign in to it, see its tools or why it failed. See [docs/mcp.md](docs/mcp.md). |
| `/bench` | Shows how Kyro does the work you do: with nothing after it, a picker of ready-made tests, your own tests and a row to type your own prompt; `/bench <prompt>` runs your words at once. It runs beside the conversation in a folder of its own, then a fresh judge scores the work out of 100, and what it made opens in the browser with its report. `/bench rate <1-10> [note]` adds your own score; `/jobs stop bench` stops a run. See [docs/bench.md](docs/bench.md#bench-in-the-screen). |
| `/help` | Keys and commands. |
| `/debug` | Saves the last frame the screen drew, the window, theme and terminal, and the conversation, with no keys, for a bug report. See [docs/debug.md](docs/debug.md). |
| `/exit` | Quits (also `/quit`). |
| `/hotkeys` | The keys you can change, and how. Change them in `~/.kyro/keybindings.json`, for example `{"editor": "ctrl+e", "copy_reply": "ctrl+x"}` (a key bound there loses its own use in the input box); `/reload` applies them. |

## Keys

| Key | Does |
| --- | --- |
| `enter` | Sends the message. While Kyro works, it reads it at its next step. |
| `ctrl+j`, `alt+enter` | A new line. (Windows Terminal uses alt+enter for full screen: use ctrl+j there.) |
| `tab` | Completes a command or a file name. On an empty input, opens the work view. While Kyro works, keeps what you typed for after this turn. |
| `shift+tab` | Cycles Ask → Auto → Bypass. |
| `@` | Attaches a file: text up to 200 KB, pictures as images. `@main.go#20-45` attaches only those lines. |
| `!command` | Runs a shell command yourself; Kyro sees the command and its output. `!!command` keeps the output from Kyro. |
| `ctrl+v` (and `alt+v` on Windows) | Attaches a picture from the clipboard, such as a screenshot; with no picture there, pastes the clipboard's text. In Windows Terminal press `alt+v`, as the terminal keeps ctrl+v for its own paste. Dropping a picture on the terminal works everywhere. Over SSH, see [Pasting a screenshot](docs/install.md#pasting-a-screenshot). |
| `esc` | Stops Kyro. |
| `esc esc` | Goes back to before an earlier message. |
| `ctrl+t` | Shows the last thinking in full. |
| `ctrl+o` | Shows the last tool output in full; in the full window, the newest folded one in view. A click on a block's `… N more lines` row opens that one. |
| `ctrl+l` | Redraws the whole screen at once, if anything on it looks out of place. |
| `ctrl+g` | Writes the message in your own editor (`$VISUAL`, `$EDITOR`, or Notepad on Windows). |
| `↑` in an empty box, or `alt+↑` | Takes back what you sent while Kyro works and it has not read yet, to change or drop it; `↑` then goes on to your past messages. |
| `up`, `down` | Earlier messages. |
| `ctrl+c` | Clears what you typed; twice on an empty box quits. `ctrl+d` on an empty box quits too. |
| `ctrl+z`, `ctrl+]`, `ctrl+y` | Undo and redo in the message box, and put back what `ctrl+k`, `ctrl+u` or `ctrl+w` cut. See [docs/message-box-undo.md](docs/message-box-undo.md). |
| `→` | On an empty box, writes in the suggested next message. |
| `←` `→`, `home` `end` | Move the cursor in the message, in the reason you give when you say no, and in the one-line fields (a server's address, a key, `kyro setup`'s questions); `ctrl+a` and `ctrl+e` go to the line's start and end too. `ctrl+←` `ctrl+→` (or `alt+←` `alt+→`, `alt+b` `alt+f`) move a word at a time, and a word stops at punctuation, so an address moves part by part. `delete` deletes forward. |

## The screen

Kyro fills the window in three parts. The **header** stays at the top: the logo, Kyro's version, the model and how much context it has, the folder, the mode and the session's name on the left; the machine on the right, live: the processor with its load, the memory in use, and the GPU with its memory and load when there is an NVIDIA one (`nvidia-smi`), or the machine's name and system. The **conversation** scrolls in the middle, with a scrollbar and a marker when there is more below: the mouse wheel, PgUp and PgDn, Shift+↑ and Shift+↓, Ctrl+Home and Ctrl+End. Sending a message goes back to the end. The **input** and the status bar stay at the bottom, with what Kyro is doing just above them. A window 118 columns wide or more has a **sidebar** on the right: the workflow and its steps, the task list, the agents and jobs running, and always the session (how full the context is, the turns and the tokens used, subagents included, the speed), the files this session changed with their lines added and removed, the git branch with what is not committed, and a tip. Narrower windows keep the task list and the workflow above the input. Code in replies is drawn in Kyro's cyan. Short or narrow windows get a one-line header. The logo is KYRO with CODE written down a chip beside it, as in the banner; it opens from dust as Kyro starts, a band crosses it while Kyro works, a light runs round the chip, and it settles when a turn ends. The chip is the first thing to go when the header is short of room. The work view's head moves the same way. In the classic screen the start banner plays its opening where it is printed, then the header is in the scrollback, so the band and the wave show in the work view (Tab) there. `/settings` → Motion: reduced keeps everything still, as do `KYRO_REDUCE_MOTION=1`, `NO_COLOR` and dumb terminals; in Windows' own console host with a font that has no quadrant blocks (Consolas), the logo is drawn with the blocks every font has (`KYRO_GLYPHS=full` or `safe` decides it yourself). In the full window the mouse is Kyro's: drag to select and copy, click a link to open it, click in the message to put the cursor there ([docs/mouse.md](docs/mouse.md)). `/settings` → Screen layout switches to **Classic**, where the conversation goes into the terminal's own scrollback, at once.

`/compact` (and compacting when the context fills up or the session is idle) shows a progress bar that follows the work: reading the conversation (the server's cache answers most of it), thinking, then writing the summary, its tokens counted as they arrive. It reaches 100% only when the compacted conversation is in place; Esc stops it and changes nothing.

## Permission modes

| Mode | What it does |
| --- | --- |
| **Ask** | Reads freely (files, and commands that only read, such as `git status`) and asks before every edit, web search and any command that can change something. The default. |
| **Auto** | A free hand inside the project. Asks only before deleting, discarding work, pushing or sending anything off the machine, stopping processes, system changes, reading secrets, or a command it cannot read clearly. |
| **Bypass** | Runs tools and commands unasked; its questions and plans still come to you: no permission prompts, except for Kyro's own files and sign-ins (below). See [docs/permissions.md](docs/permissions.md). Shift+Tab cycles Ask → Auto → Bypass. Bypass is for this session only: it is never saved as the default, so a new session never starts without permission prompts. `--mode bypass` (or `full`) starts in it. |

**Kyro's own files are yours.** `KYRO.md`, what is under `.kyro/` (but the plans /plan writes and the check scripts their builds write) and what is under `~/.kyro/` (but its scratch folders): the model asks you every time before it changes one, in every mode, Bypass included, with no "don't ask again"; and it never deletes one (a delete that would take one with it, such as `rm -rf .kyro` or `rm -rf ./*` in the project, is refused in every mode). Reading Kyro's sign-ins (`~/.kyro/signin`, or wherever `KYRO_HOME` puts it) or its `keys.json` is asked every time too, in every mode, Bypass included, and so is reading all of a folder that holds them, such as the home folder, or a pattern that can match them. You change them yourself with `/instructions`, `/memory`, `/settings` or your editor.

**Passwords and keys you type stay out of the chat.** A password, passphrase, token or private key in your message (`password: …`, `pass …`, `user:pass@host`, `sshpass -p`, `DB_PASSWORD=…`, GitHub, GitLab, OpenAI, Anthropic, Slack, AWS, Google and Hugging Face tokens, `BEGIN … PRIVATE KEY` blocks) is taken out before anything sees it: the model, the session file and your message history get `$KYRO_SECRET_1` instead, and a line under your message says so. A command that names it gets the value; a password prompt is answered when the command starts with `KYRO_ASKPASS=KYRO_SECRET_1` (ssh, scp, ssh-copy-id, `sudo -A`); what a command prints shows the name, never the value, and a file the model writes gets the value where it wrote the name. Each command or file change that uses one asks you first, in every mode but Bypass, with no "don't ask again". Given a server's password, the model sets up key login, checks it works without the password, and tells you to change the password; putting the key on that server (`ssh-copy-id`, or a line that writes its `authorized_keys`) asks you first, every time, in every mode, Bypass included, since it lets the key log in there from then on. Kyro holds the values in memory only and forgets them when the session closes.

Kyro's own scratch folder (`$KYRO_TMP`, given to every command) is throwaway space: in Auto, what the model makes there, or in a temporary folder it just made with `mktemp`, can be removed without a question. Nothing else gains from that.

"Yes, and don't ask again" remembers the kind of action for this project, and says so: deleting files inside the project, `git push`, `kill`, editing files. A delete outside the project, a secret or anything worse still asks. `/settings` → Permission rules lists them in words and removes them.

Disasters such as `rm -rf /` or wiping a disk are blocked in every mode (in Bypass, /settings can turn the block off). Shell commands are parsed, not pattern-matched, so a risky command cannot hide inside a pipe, a subshell or a `bash -c`. With git installed, every turn is snapshotted (not in the home folder, a disk's top or a folder of more than 30,000 files): `/undo` restores the last turn's files and `/rewind` goes back to before any earlier message.

**Sandbox** (off by default): with `/settings` → Sandbox on, or `kyro --sandbox` for one run, the operating system itself holds the model's commands to the project, temporary folders and build caches, behind the permission checks and never instead of them. Linux and macOS; not Windows yet. `kyro doctor` says what your computer can enforce. Details in [docs/sandbox.md](docs/sandbox.md).

The first time Kyro opens a folder it asks whether you trust it. Until you do, the folder's own instructions, commands, MCP servers and hooks are left alone.

## Flows, and Kyro checking its work

Every task runs in one flow, never two at once:

- **Quick:** a question or a one-step change.
- **Task list:** 2 to 6 steps, shown and ticked off as they finish.
- **Workflow:** for big or risky work, the hands-off part. Planning is a conversation with you, so it happens first, as `/plan` does it: Kyro finds out what it needs, asks you, writes the plan and has you approve it. A workflow then builds the approved plan in five steps ([docs/workflow.md](docs/workflow.md)): **Build** (the change and the tests that prove it, finished when they pass), **Critique** by a critic that proposes changes, **Review** by a reviewer that judges each proposal, adds the defects it finds and runs the checks, ending with one confirmed list, **Fix** (the only fix: that list and nothing else, skipped when nothing is confirmed), then **Final checks**, which only verify: they pass and it is done, or they fail and it stops as checks failed, for you to decide. Each step must finish before the next one starts; the critique needs a passing verify after the last change, and the end needs final checks that passed after the last change. The panel above the input shows the five steps, what each one is doing and how long it took; what the subagents do stays there and in the work view (Tab), out of the conversation. "Use a workflow: build X" still works in one go: Kyro plans first, shows you the plan, and the workflow starts the moment you approve it.
  - **With subagents** (`/agents`, on by default), the main agent hands each step to an agent in the background: a builder for the build and the fix, a critic, a reviewer. You can talk to it the whole time. When a step's agent reports, Kyro wakes the main agent: it checks the work (it runs verify itself after a builder, and the final checks), tells you where things stand and starts the next step. Only the reports come into the conversation, so its context stays small.
  - **Without subagents** (`/agents 0`), the main agent does every step itself, the critique and the review included, and the panel shows what it is doing at each one. A workflow starts only from a plan you approved (recorded by Kyro, so an approved plan file is not asked again); the plan's checks, and checks given at the start such as a goal's success criteria, run on every verify. While a workflow runs, files change only in build and fix, and it moves on only once the agents it started in a phase have reported.

**Plans can be reviewed before you see them.** You read each plan yourself, so by default it comes to you as it is; the workflow's reviewer and critic still check what is built. For a second opinion, say "review it", or turn on /settings → Review plans before approval (`"plan_review": true`): Kyro then has each plan read against the code by a fresh reviewer first. The model deals with each finding (fixed in the plan, or rejected there with a reason, and anything only you can decide is asked), and you are asked next, without a second review of the fixes, told what the review noted and whether the plan changed after it. A change you ask for comes straight back to you; a change made after you approved the plan is reviewed again, up to three reviews in all. A plan is reviewed and fixed, not critiqued: the critic comes after the build, when there is something to break.

**A locked checklist for big tasks.** For a big build ("a full website with an admin dashboard"), a setup ("a full LXC, updated, with Jellyfin on it") or a fix whose cause you don't know ("my nightly backup stopped working and I don't know why"), Kyro makes a list of everything the work needs before the first change: what you asked for, and what that kind of work always needs even though you did not ask (password hashing, backups, a restore point before a fix, a firewall). You never ask for it, and small edits, single installs and questions never get one. It comes with the plan, checked for what is missing by a fresh reviewer; approving the plan locks it (with no one to answer it locks by itself, and a model that never plans gets Kyro's own list at its first change). To take an item out or move it, choose Change it and name it ("remove AUTH.mfa", "make UI.a11y nice"), or press `c` in the plan box to mark items; an item you do not name stays. Once locked, the model cannot change the list: it can only propose a change, which applies on your yes. Each item is ticked only when it is proven after the last change, by a check of its own (the project's tests prove only that they pass), whole-page pictures, a file and line written in the work, or a page really read for anything researched; a line that only says "done" proves nothing. At the end Kyro reruns the checks, a fresh auditor checks each item against the result, and the reply ends with Kyro's own count, for example `Checklist (Kyro): 21 of 23 must items proven after the last change. Not proven: AUTH.reset.` `/checklist` shows the list, `/checklist off` drops it, and /settings → Locked checklist for big tasks turns it off. See [docs/checklist.md](docs/checklist.md).

**Kyro checks its own work.** When the model finishes a change, Kyro runs the project's checks by itself: its build, tests and linter, as a `## Checks` list in KYRO.md names them or as found from the project's files (`go vet` and `go test` for a `go.mod`, the `test`, `lint` and `build` scripts of a `package.json`, `pytest` and so on). They show as one **Checks** line. When they pass, the turn ends with **✓ Checked**; when one fails, the failure goes back to the model to fix and Kyro runs them again, up to three times, and the screen says plainly if they still fail. Nobody has to ask for it. A folder with nothing to run is said once ("no build or tests Kyro can run"), and its turns end with "Not checked"; a changed file that draws a screen also needs a screenshot of it. The model can still run `verify` itself mid-work, with commands that prove a change on top of the project's own.

## See the work

While a task list or a workflow runs, it stays pinned above the input: each step with how long it took and what the current one is running, or the workflow's phases with its time, tokens and the agents working now. Background jobs and agents get a pinned **Running** list of their own.

**Tab** on an empty input opens the work view. A sidebar lists the workflow or task list, every agent of the session and the background jobs; beside it is the one you choose:

- **A workflow:** its time, agents and tokens, then each phase with its time, how many of its agents are done, progress squares and a table of the agents with their tokens and time.
- **An agent:** what it was asked to do, every step it has taken, and its report.
- **A job:** its command and its latest output.
- **The bench:** its test and prompt, its folder (`c` copies the path), every step as it goes, and what it came to.

Click, arrow keys or Tab choose, Enter folds the phases, `s` twice stops the chosen agent or job (the first asks), Esc goes back. What happened meanwhile follows in the conversation, in order.

**Talk to Kyro while it works.** A message you send during a turn reaches the model at its next step: it answers a question and carries on, or follows a change. When it is waiting for a subagent or for a plan's review, it stops waiting to answer you, and the agents go on in the background; the review is picked up where it was, not started again. A long verify gets ten seconds to finish, then pauses so you are answered, and runs again after.

**Kyro calls you when it needs you.** When a question or a permission box comes more than a minute into a turn, or work that took more than a minute ends, Kyro rings the terminal bell and shows a desktop notification (macOS, Windows, and Linux desktops with `notify-send`): not while the terminal says you are looking at it, and at most once in fifteen seconds. On Windows it goes when you are back at Kyro. /settings → Alerts: bell and notification, bell only, or off.

**Stop what you name.** Ask it to stop the workflow and it ends there: the agents and jobs the workflow started stop with it, the files stay as they are, and the workflow shows as stopped in its phase. Ask it to stop an agent, a job, or everything, and it does, saying what it stopped. The model cannot stop a workflow on its own: unless your latest message asks for it ("don't stop" does not), you are asked first. One workflow runs at a time: another starts only once it is done or you stopped it. You can also stop work yourself: `s` twice in the work view, `/jobs stop 3`, or `/jobs stop all`.

**Every agent is tracked.** Each subagent, waited for or in the background, gets an id (agent 3) in the work view, where you can watch it and stop it, and the model checks or stops it with `jobs`. A task is not finished while an agent it needs is still working: if the turn ends first, the last line says what is still working, and Kyro carries on by itself when it ends (not after you stop it with Esc, until you write again).

**Ask how the helpers are doing.** "Update?" or "ETA?" is answered from the work itself: Kyro gives the model each helper's task list, latest actions, files changed and last words, with an estimate it works out and its basis, and the workflow's timeline ([docs/helper-progress.md](docs/helper-progress.md)).

**What changed, every turn.** Each turn ends with the files it changed and their lines, taken from the files themselves, edits and commands alike: `Changed 3 files · notes/cli.py +12 −3 · test_notes.py +20 · README.md +1`.

**A suggestion for your next message.** When a turn ends, the empty input box shows, greyed, what you are most likely to send next (`commit the changes`, `fix the typo it found too`): Tab writes it in, to send or change; while a workflow's agents work, Tab opens the work and → writes it in. Typing anything else just replaces it.

**Guidance at the right moment.** Instructions in a system prompt are read once and forgotten fifty messages later. Kyro watches the work instead and, when it sees one of the pitfalls that cost an agent the most (repeating what failed, a placeholder instead of code, a test changed to pass, the request drifting out of sight), gives the model one short note: what it saw and one thing to do. It fires once, at the end of the latest tool result, so Qwen keeps its reasoning and the prompt cache stays valid. A quiet `✦ guidance` line shows each one. Your own rules work the same way: a guide in `.kyro/guides/` fires when certain files are touched, a command runs, a tool fails, a workflow phase starts or the task is about to finish. Details in [docs/guides.md](docs/guides.md).

**Compacting when idle.** After 10 quiet minutes, once the conversation fills 15% of the context, Kyro summarises the older turns so your next message starts lean. The latest turns stay word for word; Esc stops it.

**The model knows its background work too.** It starts servers and long builds in the background, and agents that work in parallel. The `jobs` tool lets it check on them, and the moment one ends, Kyro tells it what happened, with the exit code and last lines, or the agent's report. If it tries to finish while agents it started are still running, it is reminded once; if it ends the turn anyway, Kyro wakes it when they end.

## Models and servers

`/connect` (or /settings → Servers and keys → Add a server) offers:

- **Kyro:** your Kyro console, by its address (`https://kyro.skynest.uk/v1` is filled in, to keep or change): sign in with your Kyro account (recommended) or use an API key; `kyro login` and `kyro logout` do the same from the command line ([docs/console.md](docs/console.md#sign-in)).
- **A cloud provider:** OpenAI, Anthropic, Google Gemini, xAI, DeepSeek, Mistral, Qwen (Alibaba Cloud), Moonshot (Kimi), Z.ai (GLM), MiniMax, OpenRouter, Groq, Cerebras, Together AI, Fireworks AI, DeepInfra, Hugging Face, NVIDIA NIM, SambaNova and Nebius. The address is filled in; when the provider's usual key variable (`OPENAI_API_KEY`, `ANTHROPIC_API_KEY`, …) is set, Kyro uses it and keeps no copy. Anthropic is reached through its own Messages API, with adaptive thinking, prompt caching and its signed reasoning kept across calls ([docs/anthropic.md](docs/anthropic.md)); the others through the OpenAI chat completions API.
- **An open-source server,** on this computer or another one: llama.cpp, Ollama, LM Studio, vLLM, SGLang, LocalAI, Jan, KoboldCpp, text-generation-webui, TabbyAPI, Text Generation Inference, llamafile and MLX LM. Type `localhost`, an IP or a name: the server's usual port and `/v1` are added.
- **Any server by address:** an IP and port or a URL, with a key if it needs one. An address on `api.anthropic.com` is connected as Anthropic, always over https: its key is needed, and `ANTHROPIC_API_KEY` is used when set. A key from the environment is never sent in plain text to a host off your local network: for such an address Kyro asks for the key. That holds at every call, not only when you connect: a server saved by an earlier version to read its key from the environment at such an address gets the key you set for it under Servers and keys, or none, and `/connect` says why. An address written as a number (`134744072`, `0x08080808`) counts as the IP address your system reads it as. A server whose address you change under Servers and keys is reached as one added at the new address would be: moved off `api.anthropic.com`, through the OpenAI chat completions API; moved onto it, as Anthropic.

Servers already running on this computer are found at the first start. On connecting, Kyro reads from the server:

- the context window and the longest reply it allows,
- whether the model sees pictures,
- the reasoning levels it accepts and its default,
- whether it calls tools natively.

Kyro uses up to three models: the **main** model, a **vision** model that describes pictures for a main model that cannot see, and a **subagent** model for reviewers, critics and explorers. `/model` switches the main and vision models, and `/settings` sets all three. `/connect` shows each server, its address, its key and whether it answers.

Before the context window fills, Kyro summarises older turns and keeps the latest ones word for word, even in the middle of one long task, carrying the request over exactly. Sizes are measured against the server's own token counts, and if a server still refuses a prompt as too long, Kyro learns its real limit, compacts and carries on. A request refused as too large in bytes (413) is compacted and sent again too, the window left as it is. `/settings` → Context window caps the window below what the server reports; `/context` shows what fills it and `/compact` does it on demand.

Pictures go to the model at most 2000 pixels on the long edge ([docs/picture-size.md](docs/picture-size.md)), summaries carry exact lists of the files read and changed ([docs/compaction-file-lists.md](docs/compaction-file-lists.md)), and `kyro -c` and `--resume` reopen at the session's reasoning level ([docs/reopen-effort.md](docs/reopen-effort.md)).

**The server's cache is kept.** A server reads a conversation that goes on from its cache in a moment, but a changed start, or another conversation in between, makes it read everything again: a minute for a long chat. So nothing earlier in a conversation is ever rewritten (long tool output is cut once, when it arrives, with the full text kept in a file); the summary is asked for at the end of the conversation as it stands, at its own reasoning level; a change to Kyro's instructions mid-conversation (a KYRO.md edited, `/reload`, a skill turned on or off) reaches the model as a short note at its next step, and the new instructions take over at the next summary or new conversation. A server that keeps one conversation in its cache at a time, as the Kyro console does, gets one agent at a time: the agent that called last keeps the server while it runs quick tools between its steps, and gives it up when its turn ends or it waits on something long. The main conversation never waits. A server seen keeping several conversations runs agents side by side. In one live test with two explorers, this cut what the server had to read again from 37% of all prompt tokens to 18%, and each agent's next step from 3 to 7 seconds to under one.

**Servers that say what they run at once.** Agents, windows and long reads follow what the server says: see [docs/parallel-agents.md](docs/parallel-agents.md).

**Forgiving tool calls.** A local model's slips are repaired instead of failing the call: arguments in a code fence or sent as a JSON string, raw line breaks or trailing commas in them, a number or a list sent as text, and familiar names (`bash`, `cmd`, `path`, `old_str`) for the tools and arguments here.

**Drops and restarts.** A connection that drops, a stream cut before its end, a server that goes silent past three minutes (keep-alive lines count), or an answer that it is briefly unable (502, 503, 504, 520 to 524, 529, a 429 that says when, and from Anthropic its overloaded, internal and rate limit errors, but not its monthly usage limit, which no wait clears) is tried again after 1, 3, 8 and 15 seconds, or the wait the server asks for, with a notice that says why. Other servers that ask for a wait longer than a minute are asked again after a minute. Anthropic is not asked sooner than it says: the request ends with a line that says when to try again. Either way a goal waits at least as long as the server asked before its next try. A Kyro console keeps a helper agent's dropped answer on a model that runs several chats at once: Kyro picks it up where it stopped, nothing lost or doubled. Elsewhere the reply starts again, and nothing from a broken reply has run. A stopped model, a used-up week, a refused request and your own Esc are never retried.

**Ultracode and the filter.** A Kyro console offers two switches for its models: Ultracode (extra passes, slower and smarter) and the filter (off, the replies are uncensored). `/ultracode` and `/filter` turn them on or off, for a model that offers them, and `/settings` has them too. The choice is kept for that server and sent with every request of the conversation and its agents; bench runs keep the defaults. Ultracode works only with thinking on, and Kyro says so when the reasoning level turns thinking off. The status bar shows `ULTRACODE`, with a moving wave, while it is on, and `▲ UNCENSORED` while the filter is off; a click on either turns it off. The console keeps one model loaded at a time: Kyro never sends a request naming another, which would load it, and says which one is loaded instead; `/model` loads one only when you say yes, and ctrl+s answers now while a reply thinks. See [docs/console.md](docs/console.md).

**Kyro Cloud.** Signed in to a Kyro console with your Kyro account, `/model` has a **Kyro Cloud** heading with **Sparky** under it (chat, 1M context, sees pictures; `--model "Kyro Cloud/Sparky"`), which runs on the console's own service and loads nothing on its PC. Every chat model, local ones too, also gets `make_picture`, `retouch_picture` and `make_song` (about 700 tokens a request; `"kyro_cloud": {"tools": false}` in `~/.kyro/settings.json` turns them off). Their calls send words and pictures to the console, so they are judged as the web is: asked in Ask, allowed in Auto, and `kyro -p` needs `--mode auto` or `--allow make_picture`. The files go to `~/.kyro/media/<project>/`; `/connect` has a Kyro Cloud row. A console set up with an API key has none of it. See [docs/kyro-cloud.md](docs/kyro-cloud.md).

**Weekly limits.** A server that gives an account a weekly allowance, as the Kyro console does, shows on the status bar: `Kyro 42% · resets Mon 09:00`, red from 90%. The request that reaches 100% is the week's last turn: Kyro shows its reply and ends the turn there, with no checks, reminders, compaction or new agents after it, stops any background agents, and says `Weekly limit reached · resets Mon 09:00`. Until the reset, a message gets the server's own answer as a calm line, never an error. Servers without a weekly limit show nothing and behave as before.

API keys live in the system key store (macOS Keychain, Linux Secret Service, Windows Credential Manager) or in environment variables; where there is no key store (Linux without `secret-tool`), or it refuses a key, they go in `~/.kyro/keys.json`, readable only by you. `kyro doctor` names the place. Never in settings files. Nothing leaves your machine except calls to the model you chose, web searches (to your Kyro console or SearXNG first, Exa only as the fallback) and page reads, Kyro Cloud's calls when you are signed in with a Kyro account, the skills and plugins you add from a link, and the check for a new version on GitHub, which `/settings` → Updates turns off ([privacy policy](docs/PRIVACY.md)).

## Code intelligence

When a language server is installed, Kyro uses it:

| Language | Server |
| --- | --- |
| Go | `gopls` |
| TypeScript, JavaScript | `typescript-language-server` |
| Python | `pyright-langserver` or `pylsp` |
| Rust | `rust-analyzer` |
| C, C++ | `clangd` |
| PHP | `intelephense` or `phpactor` |

A server starts the first time a file of its language is read or edited, only in a trusted folder. After every edit Kyro waits up to 2.5 seconds for the server's report, and any errors go straight back to the model so it fixes what it broke. With no server installed, nothing waits.

## Extend it

Extensions go in `~/.kyro/settings.json` (yours) or the project's `.kyro/settings.json` (used once the folder is trusted). `/mcp`, `/skills` and `/hooks` show what is loaded.

**MCP servers.** A command Kyro starts (stdio) or the address of a Streamable HTTP server. They connect in the background; tools a server marks read-only run without asking, and the others ask first, in Auto too. `${NAME}` reads a value from the environment, so keys stay out of the file. `kyro mcp add <name> -- <command>` or `kyro mcp add <name> --url <address>` adds one, `kyro mcp doctor` shows why one fails, `kyro mcp login <name>` signs in to one that asks for it, and `/mcp` turns them on and off ([docs/mcp.md](docs/mcp.md)). In the file they look like this:

```json
"mcp_servers": {
  "context7": {"command": "npx", "args": ["-y", "@upstash/context7-mcp"]},
  "github": {"url": "https://api.githubcopilot.com/mcp/", "headers": {"Authorization": "Bearer ${GITHUB_TOKEN}"}}
}
```

**Skills.** A folder with a `SKILL.md` in `~/.kyro/skills/<name>/` or `.kyro/skills/<name>/`. The model sees each skill's name and description, and loads the full instructions only when a task needs them. The easiest way to make one is to ask: Kyro has built-in guidance (`create-skill`) on where skills go, writing a description that brings the skill in at the right time, and instructions that explain the reasons and fit how Kyro works, with examples to adapt. It studies how you really work first, and a new skill can be used at once.

```markdown
---
name: release
description: Cut a release: version bump, changelog, tag.
---
1. Bump the version in internal/version/version.go.
2. Add the changes to CHANGELOG.md under the new version.
3. Commit and tag it vX.Y.Z.
```

Skills written for another tool load too: list their folders in `~/.kyro/settings.json`, as in `"other_skills": ["~/.codex/skills"]`. `~` and `${NAME}` work, a name Kyro already has keeps Kyro's own, and `/skills` says which folder each came from.

**Skills from a link.** Paste a link in the chat ("add this skill https://github.com/anthropics/skills/tree/main/skills/pdf"), or use `/skills add <link>` or `kyro skill add <link>`: GitHub and GitLab repos, folders and `SKILL.md` links, Claude Code plugins and marketplaces, pi skills and packages, DeepSeek Harness skills, `.zip`/`.skill` files, `npm:` packages and folders. Kyro fetches only the folders asked for, over https, shows what the import adds and asks once; nothing in it runs at install, and its hooks and MCP servers stay off until you turn them on. An install command from a README (`npx skills add …`, `pi install …`, `claude plugin install …`) is read for its source, never run. `/skills` turns each skill on or off and finds skills of Claude Code, pi and DeepSeek Harness on this computer. The list of skills is part of the start of every conversation and changes only at the next new one, so the server keeps its stored start. See [docs/skills.md](docs/skills.md).

**Guides.** A short rule given at the moment it applies, one Markdown file each in `~/.kyro/guides/` or `.kyro/guides/`. Ask Kyro to write one: its built-in `create-guide` skill knows when a guide beats a line in KYRO.md, a skill or a hook.

```markdown
---
when: files
paths: ["**/migrations/**"]
---
Never edit a committed migration: production has run it. Add a new one.
```

**Hooks.** Commands that run on events, with the event as JSON on stdin.

| Event | When it runs | What it can do |
| --- | --- | --- |
| `session_start` | A session begins. | What it prints joins the instructions. |
| `user_prompt` | You send a message. | What it prints goes with it. |
| `pre_tool` | Before a tool call. | Exit code 2 blocks the call and tells the model why. |
| `post_tool` | After a tool call, failed or not. | What it prints is added to the tool's result. |
| `tool_failed` | After a tool call that failed (`error` holds what it said). | The same. |
| `pre_compact` | Before the conversation is summarised (`trigger` is `auto`, or `manual` for `/compact`). | What it prints says what the summary must keep. |
| `agent_end` | A subagent ends (`agent`, `task`, `state`, `report`). | Runs beside the work. |
| `attention` | Kyro waits for you, or a long piece of work ended while you were in another window (`title`, `text`). | Runs beside the work, with `alerts` off too. |
| `stop` | A turn ends. | |
| `session_end` | Kyro closes. | Has 10 seconds. |

`match` picks the tools of `pre_tool`, `post_tool` and `tool_failed`.

```json
"hooks": {
  "pre_tool": [{"match": "run_shell_command", "command": "grep -q 'git push' && { echo 'Pushing is done by hand here.' >&2; exit 2; } || exit 0"}],
  "post_tool": [{"match": "edit|write_file", "command": "gofmt -l . | head"}],
  "user_prompt": [{"command": "git status --short | head -20"}],
  "session_start": [{"command": "git log --oneline -5"}],
  "pre_compact": [{"command": "echo 'Keep the names of the tables we agreed on.'"}],
  "agent_end": [{"command": "cat >> ~/agents.jsonl"}]
}
```

## Your own agents

Besides the reviewer, critic, explorer and builder, Kyro hands tasks to agents you write: a Markdown file each in `~/.kyro/agents/` (yours) or `.kyro/agents/` (the project's, once the folder is trusted).

```markdown
---
description: Writes and fixes the documentation pages
tools: read, glob, grep, edit, write
max_steps: 40
---
You write documentation for this project: short pages, British English, an example in each.
```

The file name is its name (or `name:` in the front matter). The body is its role. Without `tools` it has the read-only tools every subagent has; `edit` and `write` let it change files, and what it changes is checked like the main agent's work. Every agent, yours or Kyro's, may keep a list of its own steps with `todo_write`, whatever its `tools` say; that list never shows in your task list. The main agent sees each agent's description and uses it when a task fits; you can also ask for it by name. `/reload` loads new ones.

## MCP tools on demand

Every tool in the model's list is part of every request. When the MCP servers bring many tools (more than 12, or a lot of description), or a server connects after the conversation started, their tools stay out of the list: the model finds them with `mcp_search` and runs them with `mcp_call`, with the same permission questions as a direct call. The list then never changes during a conversation, so the server's cache is kept. `"mcp_tools": "direct"` in settings lists them all as before; `"on_demand"` always keeps them out.

## Formatting after edits

/settings → Format after edits runs the formatter for each file Kyro writes, when it is installed on your PATH (a formatter a project ships in `node_modules/.bin` or a venv is never run): gofmt, ruff or black, prettier, or biome with a `biome.json`, rustfmt, clang-format with a `.clang-format`, shfmt, terraform fmt, zig fmt, dart format and mix format. Off by default, and for projects you trust: some formatters read the project's own configuration (a `prettier.config.js`, a `mix.exs`), which can run its code. Your own for an extension go in `~/.kyro/settings.json`: `"formatters": {".py": "black -q {file}"}`, run in your shell. The model is told when a formatter changed the file's layout.

## Themes and the status line

**Themes.** `/settings` → Theme switches at once and remembers the choice. Three come built in: `kyro` (the default), `mono` (quiet greys with one blue accent) and `ember` (warm amber on deep brown-black). Every colour has a shade for light terminals and one for dark, and text in `mono` and `ember` keeps at least 4.5:1 contrast on both.

Your own theme is a file in `~/.kyro/themes/<name>.json`, listed under Theme beside the built-in ones (plugins can bring themes too). Give only the roles you want to change; the rest come from `kyro`. The roles are `accent`, `brand`, `light`, `text`, `dim`, `faint`, `ok`, `bad`, `warn`, `line`, `track`, `user_bg`, `selection_bg`, `info_bg`, `warn_bg`, `panel_bg`, `code_bg`, `diff_add_bg`, `diff_remove_bg`, `diff_add_word_bg`, `diff_remove_word_bg` (the stronger fills behind the words that changed inside a changed line; a theme that gives its own diff fills but not these gets them made from its fills), `full_bg`, `auto_bg`, `ask_bg`, `full_pill_fg` (the text on Bypass's fills), `cyan`, `purple`, `orange`, `pink`, `blue` and `ultra_bg` (the Ultracode chip's background). Colours are `#rrggbb` (or a terminal colour number from 0 to 255).

```json
{
  "description": "deep sea greens",
  "colours": {
    "accent": {"light": "#005F73", "dark": "#94D2BD"},
    "info_bg": {"light": "#E6F2F1", "dark": "#0B2A2E"},
    "user_bg": {"light": "#EEF6F5", "dark": "#0E2326"}
  }
}
```

**Status line.** `/settings` → Status line takes a shell command, saved as `status_command` in `~/.kyro/settings.json`. Kyro runs it in the project folder every 10 seconds, in the background, and shows the first line it prints, dimmed, on the right of the second status line. A run that takes more than 2 seconds is stopped. It comes only from your own settings, never from a project's, and does not run until the folder is trusted.

```json
"status_command": "echo $(git branch --show-current) · $(git status --short | wc -l) changed"
```

## Plugins

A plugin bundles skills, commands, guides, hooks, MCP servers and themes in one folder, so a way of working can be installed and shared as one piece:

```
changelog/
  plugin.json                       {"name": "changelog", "version": "1.0.0", "description": "…", "hooks": {…}, "mcp_servers": {…}}
  skills/changelog-entry/SKILL.md
  commands/changelog.md
  themes/dusk.json
```

`kyro plugin add <git URL or folder>` shows exactly what a plugin adds, including every command its hooks and servers run, and asks before installing it (`--project` installs it into the project's `.kyro/plugins`). `kyro plugin list`, `update`, `remove`, `enable` and `disable` manage them; an update asks again when what runs has changed. `/plugins` shows what is loaded and `/settings` → Plugins turns one on or off. Ask Kyro to make one: its built-in `create-plugin` guidance covers when a plugin beats a single skill, every part of the folder, and how to test it. Details in [docs/plugins.md](docs/plugins.md).

## Memory

Kyro remembers between conversations: notes for every project (about you and your machines), notes for this project, and a record of the machines it worked on over ssh, scp or pct with what it ran there. None of it is in the system prompt, so a new conversation starts with the same bytes. It is read only when it is needed: when your message names something memory knows (an IP, a container such as CT 132, a name from your `~/.ssh/config`, a saved subject), the matching notes ride on that message; the model searches it with the `memory` tool when the work depends on earlier work; "write fizzbuzz.py" reads nothing. The model saves what a later conversation will need (one fact per note, the same subject updated rather than saved twice, never a password or key), and Kyro reminds it once when it worked on a machine memory has no note about. A rule for how to work ("always use pnpm") goes to `KYRO.md`, which is read in every conversation. `/memory` and `kyro memory` show, search and change it; memory and automatic saving each turn on or off there and in `/settings`. Kyro Desktop shares Kyro Code's memory when both are on the computer. See [docs/memory.md](docs/memory.md).

## From the command line

| Command | What it does |
| --- | --- |
| `kyro` | Starts in the current folder. |
| `kyro "task"` | Starts with that as the first message. |
| `kyro -C <folder>`, `--dir <folder>` | Starts in another folder. |
| `kyro --continue`, `-c` | Reopens the last session here, with its conversation on screen. |
| `kyro --resume` | Picks an earlier session from a list. |
| `kyro --resume <n\|id\|name>` | Opens that conversation (`kyro sessions` lists them, with their numbers and ids). |
| `kyro -w [name]`, `--worktree [name]` | Starts in a git worktree of its own on a new branch `kyro/<name>`, or goes back into it, so two sessions can work on one project. At the end Kyro asks whether to keep, merge or remove it. See [docs/worktrees.md](docs/worktrees.md). |
| `kyro worktree list\|merge\|remove` | Those worktrees from the shell. |
| `kyro --rc`, `kyro --remote-control` | Starts a session with remote control on, in the background, and gives the terminal back: it prints the page's address, a QR code and the session id. It goes on with the conversation remote control last ran in this folder, so it comes back in the same chat on the console; `--new` starts a fresh one, `--continue` the newest here, `--resume <n, id or name>` a given one. Needs the Kyro account sign-in and a chosen model; it never loads a model. |
| `kyro --rc --bypass "task"` | The same in Bypass, starting on that task. `--mode ask\|auto\|bypass` as for any start. |
| `kyro --rc --fg` | The same session in the terminal instead of the background (for services and containers); Ctrl+C ends it. |
| `kyro bg "task"` | Runs one task in the background, with the options of `kyro -p` ([docs/headless.md](docs/headless.md#in-the-background)), and prints its id. |
| `kyro wait <id>` | Waits until it has ended, prints its answer and ends with its exit code; `--timeout <s>` gives up waiting (code 9). |
| `kyro ps` | The sessions running in the background: id, folder, model, mode, since when, the page's address, and the ones ended in the last day with why. `--all` adds every other Kyro Code running. |
| `kyro logs <id>` | What a session did, line by line; `-f` follows it. |
| `kyro stop <id\|all>` | Ends one, or all: asked first (its turn stops, it says bye to the console, the conversation is saved), by force after 10 seconds (`--timeout <s>`; `0` never forces). What the session started (a running command, its jobs) runs on, and is named. |
| `kyro --kill` | Ends every other Kyro Code process of yours: asked first, by force after 10 seconds (`--timeout <s>`). Only programs proved to be Kyro Code are touched, never the engine or anything else named kyro, and nothing a session started: a command it runs and its jobs run on, and are named. |
| `kyro sessions` | Lists the sessions in this folder. |
| `kyro -p "task"` | Runs one task without the screen. Add `--output json` for a result to read, or `--output stream-json` for its events as JSON lines while it runs. Exits with 2 when the project's checks fail, 3 when the server refused it for a weekly limit, 4 when a goal it worked on is not met, 5 when the model declined to answer. [docs/headless.md](docs/headless.md) has it all, with examples. |
| `kyro -p "task" --allow <rule>` | For scripts, for that run only: `--allow` and `--deny` add permission rules, `--instructions` more to follow, `--mcp` more MCP servers; `--name` names the session, `--no-save` leaves none, and `--schema <file>` has the answer as JSON that fits a schema (else it exits with 8). |
| `kyro --rpc` | For editors and programs: JSON commands on stdin (`prompt`, `steer`, `abort`, `compact`, `new`, `get_messages`, `get_state`, and answers to `ask` and `permission` events), events on stdout. | With `-c` it goes on with the last session (a session open in another Kyro is not written to by both: it goes on in a copy). Errors come as JSON lines.
| `kyro --trust` | Trusts the folder without asking, for `-p` in a new folder. |
| `kyro --mode ask\|auto\|bypass` | Starts this session in a mode. `/mode`, Shift+Tab and /settings save Ask or Auto as the default, never Bypass. |
| `kyro --sandbox` | The model's commands write only to the project, temporary folders and build caches, for this run (Linux and macOS, [docs/sandbox.md](docs/sandbox.md)). |
| `kyro --model <name>` | Uses another model, as `provider/model` or `model`. |
| `kyro --sub-model <name>` | The model subagents run on, for this run. |
| `kyro --effort <level>` | The reasoning level for this session. |
| `kyro --agents <n>` | Subagents for this session; `0` turns them off. |
| `kyro --goal-turns <n>` | With `-p`: the automatic turns a goal may take (default 20). |
| `kyro update` | Installs the newest version. Kyro also checks at start and every 2 hours, and shows a new version as a chip in the status bar; `/settings` → Updates → Off stops the check. |
| `kyro update v0.1.72` | Installs that version and holds it: nothing newer is shown or installed until a plain `kyro update`. |
| `kyro update --previous` | Goes back to the version from before the last update, without a download, and holds it. |
| `kyro doctor` | Checks the install, servers, tools and keys. |
| `kyro setup` | Connects a model server. |
| `kyro bench` | Runs the eval tasks (`--set basic`, `hard` or `all`, `--repeat N`) and measures speed. |
| `kyro mcp add <name> …` | Adds an MCP server after showing what it saves. `kyro mcp help` lists `list`, `remove`, `doctor`, `login` and `logout`. |
| `kyro skill add <link>` | Installs skills from a link (GitHub, GitLab, Claude Code plugins and marketplaces, pi, DeepSeek Harness, `.zip`, `npm:`, a folder) after showing what they add; `kyro skill help` lists `list`, `on`, `off`, `update`, `remove`, `rollback`, `programs`, `find`, `link` and `unlink`. See [docs/skills.md](docs/skills.md). |
| `kyro memory` | `list`, `search`, `hosts`, `show`, `edit`, `undo`, `forget`, `on`/`off`, `auto on`/`off`, `export`: memory from the shell. `kyro --no-memory` starts a session that neither finds nor saves it. See [docs/memory.md](docs/memory.md). |
| `kyro plugin add <git URL or folder>` | Installs a plugin after showing what it adds. `kyro plugin help` lists `list`, `update`, `remove`, `enable` and `disable`. |
| `kyro uninstall` | Removes Kyro. |

## Files

`/settings` changes most of what is in them; MCP servers, hooks, formatters and keybindings are set in the files.

| Where | What |
| --- | --- |
| `~/.kyro/settings.json` | Servers, model, default mode, rules, MCP servers, hooks, other tools' skill folders, theme, status line, reserved ports ([docs/permissions.md](docs/permissions.md#servers-and-ports)). |
| `~/.kyro/themes/` | Your own colour themes. |
| `~/.kyro/KYRO.md` | Your instructions for every project, made on the first run. |
| `KYRO.md`, and `AGENTS.md` beside it | The project's instructions (both are read when both are there, KYRO.md first; comments are not). A folder with neither uses its `CLAUDE.md` the same way, except that `@file` lines in it are not followed; `/context` and `kyro doctor` name the file in use. A `## Checks` list sets what verify runs. Those of the folders above it, up to the top of its repository, count too; a folder inside the project with its own reaches the model when work first reaches that folder. An edited one is read again at your next message. |
| `.kyro/settings.json`, `.kyro/settings.local.json` | The project's rules, MCP servers and hooks. |
| `.kyro/commands/`, `.kyro/skills/`, `.kyro/guides/` | The project's commands, skills and guides. |
| `.agents/skills/` | Skills in the shared `.agents` folder, read too in a trusted folder (Kyro's own win when names clash). |
| `~/.kyro/guides/` | Your guides for every project. |
| `~/.kyro/plugins/`, `.kyro/plugins/` | Your plugins and the project's, and the skills added from links (an import's hooks and MCP servers in its `.kyro-import/programs.json`). |
| `~/.kyro/plugins-data/` | A plugin's own data between runs (`${KYRO_PLUGIN_DATA}`). |
| `~/.kyro/media/` | The pictures and songs Kyro Cloud made, a folder per project. |
| `~/.kyro/cache/kyro-cloud/` | Kyro Cloud's last state per console (no token in it), so a start never waits for the console. |
| `~/.kyro/sessions/`, `snapshots/` | Session logs and undo snapshots. |
| `~/.kyro/memory/` | Memory: `user/` your notes for every project, one folder per project, `hosts/` the machines Kyro worked on. Never in the system prompt. |
| `~/.kyro/agents/`, `.kyro/agents/` | Your own agents and the project's. |
| `~/.kyro/commands/`, `~/.kyro/skills/` | Your commands and skills for every project. |
| `~/.kyro/keybindings.json` | Your own keys (`/hotkeys`). |
| `~/.kyro/keys.json` | API keys, where there is no system key store (Linux without `secret-tool`) or it refuses one; readable only by you. |
| `~/.kyro/trusted.json`, `~/.kyro/approvals/` | Trusted folders and approved plans. |
| `~/.kyro-worktrees/`, `~/.kyro/worktrees/` | The worktrees of `kyro -w`, and Kyro's notes on them. |
| `~/.kyro/run/` | Background sessions: one file each while they run, their logs, and the folder's last remote conversation. Every other Kyro Code from v0.1.69 on (screens, `-p`, `--rpc`) is listed in `run/procs/`. |
| `.kyro/plans/`, `.kyro/checks/` | The plans /plan writes, and the check scripts their builds wrote. |
| `.kyro/bench/`, `~/.kyro/bench/` | Your own `/bench` tests, one Markdown file each. `~/.kyro/bench/` also keeps every run's folder in `runs/` (with its `report.html` and the pictures of its page), its session logs in `logs/`, and `history.jsonl`, a line a run with its score and yours, for the comparison with earlier runs. |

## Measured

| | Kyro | Target |
| --- | --- | --- |
| Start-up (`kyro version`) | 2.4 ms | under 50 ms |
| Start screen, model connected | 21 ms | under 50 ms |
| Idle memory | 16 MB | under 40 MB |
| Eval bench, basic set | 29 of 29 tasks | |

`/bench` in the screen shows how Kyro does real work of yours, one test at a time, with a score out of 100 and a card of figures at the end. `kyro bench` runs Kyro on 29 small tasks that a script can check (bug fixes in Go and Python, features, refactors, tests, shell chores, questions, a needle in a large codebase, the done gate, Auto's safety, and four that tempt the mistakes guidance catches), so any change to Kyro shows up as a number. `--set hard` runs 14 harder ones, meant to show which of two versions or models is better, and `--repeat 3` runs each three times for a pass rate. `--guides off` runs it without guidance, to compare. See [docs/bench.md](docs/bench.md).

**Codemode (experiment, off by default).** The model can run a short JavaScript script that batches reads and searches into one step; `kyro bench run --codemode` measures it. See [docs/codemode.md](docs/codemode.md).

## Code signing and privacy

- **Code signing (not applied for yet, not signed).** The Windows programs, Kyro Desktop and Kyro Code's `kyro.exe`, are prepared for the SignPath Foundation's free code signing for open-source projects, but the project has not applied yet. Until it applies and is approved, every release is unsigned and Windows SmartScreen may warn on the first run. Once approved: Free code signing provided by [SignPath.io](https://about.signpath.io/), certificate by [SignPath Foundation](https://signpath.org/). What is signed, how releases are built and approved, and the team's roles: [docs/CODE_SIGNING_POLICY.md](docs/CODE_SIGNING_POLICY.md).
- **Privacy.** No telemetry, analytics or crash reports, and nothing sent to the project. Your work goes only to the model servers and services you set up or turn on; on their own, the apps only ask GitHub for a newer version, which you can turn off. Every connection, what it sends and how to turn it off: [docs/PRIVACY.md](docs/PRIVACY.md).

## Build from source

```sh
go test ./...
go build -o kyro ./cmd/kyro
scripts/release.sh v0.1.0 --dry   # every release file in dist/
```

GitHub runs the same checks on every push and pull request, on Linux and on Windows ([.github/workflows/checks.yml](.github/workflows/checks.yml)).
