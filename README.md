# [K]yro Harness

A terminal coding agent that works with the model you choose, installs with one command, and lets you decide how much freedom it gets.

Built first for Qwen3.8-Flash-Next and Qwen3.8-27B: it speaks their own tool format and uses the tool names they already know, so they call tools right the first time. Any OpenAI-compatible server works (dgpp, llama.cpp, vLLM, SGLang, Ollama, LM Studio), plus the OpenAI and Anthropic APIs.

## Install

macOS and Linux:

```sh
curl -fsSL -H "Authorization: Bearer $(gh auth token)" -H "Accept: application/vnd.github.raw" \
  https://api.github.com/repos/sirxsniper/kyro-harness/contents/install.sh | sh
```

Windows (PowerShell):

```powershell
irm -Headers @{Authorization="Bearer $(gh auth token)"; Accept="application/vnd.github.raw"} https://api.github.com/repos/sirxsniper/kyro-harness/contents/install.ps1 | iex
```

While the repository is private, the GitHub CLI must be signed in (`gh auth login`). Then open a new terminal and type `kyro`.

## Use

- `kyro` in a project folder. The first time, it asks which model server to use and whether you trust the folder.
- Type what you want done. `/` shows every command; `shift+tab` switches Ask and Auto; `esc` stops.
- `@` and part of a file name attaches a project file to the message (text files up to 200 KB, pictures as images). Drop a picture on the terminal, or press `ctrl+v` on an empty input, to attach a picture.
- `!` runs a shell command yourself, for example `!git status`; Kyro sees the command and its output.
- `esc` twice (or `/rewind`) goes back to before an earlier message: files and conversation, conversation only, or files only.
- `kyro --continue` (or `-c`) reopens the last session in the folder; `kyro --resume` lets you pick one; `kyro sessions` lists them.
- `kyro -p "task"` runs one task without the screen; add `--output json` for scripts.
- `kyro -C <folder>`, `--mode ask|auto|full`, `--model <name>`, `--effort low|medium|xhigh` and `--agents <n>` set things for one session.
- `kyro update` installs the newest version; Kyro also checks once a day and tells you (or installs it, if Updates is set to automatic in `/config`). `kyro doctor` checks the install and connections.

## Permission modes

| Mode | What it does |
| --- | --- |
| Ask | Reads freely, asks before every edit and command. The default. |
| Auto | Free hand inside the project. Asks only before deleting, discarding work, pushing or sending anything off the machine, stopping processes, system changes, reading secrets, or commands it cannot read clearly. |
| Full | Never asks. Chosen per session with `--mode full` or `/mode full`; never saved. |

Disasters (`rm -rf /`, wiping a disk) are blocked in every mode. Every change is snapshotted; `/undo` restores the files of the last turn and `/rewind` goes back to before any earlier message.

## Flows

Every task runs in one flow: a quick answer, a task list (2 to 6 steps), or a workflow (plan, build, verify, review, critique, fix, done). Never a task list and a workflow at once.

**Done gate:** nothing is called done until the `verify` tool passes after the last change, plus a screenshot when a changed file draws a screen. If nothing can be checked, Kyro says "Not verified" and why.

## Code intelligence

Kyro uses a language server for a language when one is installed (on PATH):

| Language | Server |
| --- | --- |
| Go | `gopls` |
| TypeScript, JavaScript | `typescript-language-server` |
| Python | `pyright-langserver`, or `pylsp` |
| Rust | `rust-analyzer` |
| C, C++ | `clangd` |
| PHP | `intelephense`, or `phpactor` |

A server starts the first time a file of its language is read or edited, only in a trusted folder, and stops when Kyro exits. After every `edit` and `write_file`, Kyro sends the new content to the server and waits up to 2.5 seconds for its report: errors and warnings (up to 20, errors first) go into the result so the model fixes what it broke, and the screen shows how many there are. The `lsp` tool answers diagnostics, definition, references, hover and symbols. With no server installed, nothing changes and nothing waits.

## Commands

Work commands are Markdown instruction files: `/plan`, `/build`, `/goal`, `/review`, `/critique`, `/fix`, `/verify`, `/test`, `/commit`, `/explain`, `/init`. Put a file with the same name in `.kyro/commands/` (project) or `~/.kyro/commands/` (you) to change one, or a new file to add a command.

Session commands: `/model`, `/mode`, `/effort`, `/connect`, `/context`, `/compact`, `/undo`, `/rewind`, `/resume`, `/new`, `/export`, `/jobs`, `/mcp`, `/skills`, `/hooks`, `/help`.

## MCP servers, skills and hooks

Your own extensions go in `~/.kyro/settings.json`, or in the project's `.kyro/settings.json` (used only once you trust the folder). `/mcp`, `/skills` and `/hooks` show what is loaded.

**MCP servers.** A command Kyro starts (stdio) or the URL of a Streamable HTTP server. They connect in the background when Kyro starts; each tool appears as `<server>__<tool>`. Tools a server marks read-only run without asking; tools marked destructive always ask in Auto. `${NAME}` takes a value from the environment, so keys stay out of the file.

```json
"mcp_servers": {
  "github": {"command": "npx", "args": ["-y", "@modelcontextprotocol/server-github"], "env": {"GITHUB_TOKEN": "${GITHUB_TOKEN}"}},
  "docs": {"url": "https://docs.example.com/mcp", "headers": {"Authorization": "Bearer ${DOCS_KEY}"}, "enabled": true}
}
```

**Skills.** A folder with a `SKILL.md` in `~/.kyro/skills/<name>/` or `.kyro/skills/<name>/`. Kyro tells the model each skill's name and description; the model loads the instructions (and sees the folder's other files) only when a task needs them.

```markdown
---
name: release
description: Cut a release: version bump, changelog, tag.
---
1. Bump the version in internal/version/version.go.
2. Add the changes to CHANGELOG.md under the new version.
3. Commit and tag it vX.Y.Z.
```

**Hooks.** Commands run in the project with the event as JSON on stdin (`event`, `tool`, `args`, `result`, `root`), 30 seconds each. `match` is a tool name or glob; leave it out for every tool. A `pre_tool` hook that exits with code 2 blocks the call and its stderr tells the model why. What a `post_tool` hook prints is added to the tool's result; what a `session_start` hook prints is added to the instructions before the first turn; `stop` runs when a turn ends.

```json
"hooks": {
  "pre_tool": [{"match": "run_shell_command", "command": "grep -q 'git push' && { echo 'Pushing is done by hand here.' >&2; exit 2; } || exit 0"}],
  "post_tool": [{"match": "edit|write_file", "command": "gofmt -l . | head"}],
  "session_start": [{"command": "git log --oneline -5"}]
}
```

## Settings

Every setting can be changed inside Kyro with `/config`: mode, model, vision and subagent models, how many subagents run at once, reasoning effort, longest reply, servers and keys, the Exa key, saved permission rules, trusted folders. Nobody needs to open these files; they are listed for reference.

## Files

| Where | What |
| --- | --- |
| `~/.kyro/settings.json` | servers, model, default mode, rules, MCP servers, hooks |
| `~/.kyro/KYRO.md` | your instructions for every project |
| `KYRO.md` (or AGENTS.md / CLAUDE.md) | project instructions; a `## Checks` list sets what verify runs |
| `.kyro/settings.json`, `.kyro/settings.local.json` | project rules, MCP servers and hooks |
| `.kyro/commands/` | project commands |
| `~/.kyro/skills/`, `.kyro/skills/` | your skills, the project's skills |
| `~/.kyro/logs/` | what local MCP servers write to stderr |
| `~/.kyro/sessions/`, `~/.kyro/memory/`, `~/.kyro/snapshots/` | session logs, memory notes, undo snapshots |

API keys live in the system key store (macOS Keychain, Linux Secret Service) or environment variables, never in settings files. Nothing is sent anywhere except to the model you chose and, for web search, Exa.

## Eval bench

`kyro bench` runs Kyro on small tasks that a script can check, so a change to Kyro shows up as a number.

```sh
kyro bench list                                # the tasks
kyro bench run --parallel 2                    # every task; results in bench/results/
kyro bench run --tasks go-pages,py-median --model local/qwen3.8-27b
kyro bench report                              # the latest result, compared with the one before
scripts/measure.sh                             # start-up, memory and prompt size against the targets
```

Run it from the repository folder. Each task runs headless inside a fresh git copy (in the system temp folder, or `--work` / `KYRO_BENCH_WORK`), in Full mode unless its `meta.json` says otherwise, using the model from your settings. A run records pass or fail, steps, tool calls and tool errors, tool calls read from text, arguments that were not valid JSON, done-gate prompts, whether it ended verified, tokens and time. It writes `bench/results/<time>.json` and a Markdown report beside it, compared with the previous result on the tasks both share, and exits with 1 when that pass rate dropped. Results name the model only, never the server.

To add a task, make a folder `bench/tasks/<name>/`:

| File | What |
| --- | --- |
| `task.md` | the request, sent as the user's message |
| `files/` | the starting project |
| `check.sh` | exit 0 means passed; runs in the project copy after the agent. It gets `$TASK_DIR` (the task folder), `$ANSWER` (a file with the agent's last reply), `$BENCH_BASE` (the starting commit), `$BENCH_VERIFIED`, `$BENCH_CHANGED` and `$BENCH_GATES` |
| `meta.json` | `{"category": "bugfix-go", "max_steps": 30, "timeout_sec": 240, "mode": "full"}` |
| `setup.sh` | optional: makes large files in the copy before the run |
| `hidden/` | optional: tests and files only `check.sh` uses |
| `solution/`, `solution.sh`, `solution-answer.txt` | a reference solution: `go test ./internal/bench` proves `check.sh` fails on the starting files and passes on it |

Keep tasks small, checks strict and the same on every run (no network, no clock). Targets for `scripts/measure.sh`: start-up under 50 ms, idle memory under 40 MB, tool definitions under 2,000 tokens.

## Build

```sh
go test ./...
go build -o kyro ./cmd/kyro
scripts/release.sh v0.1.0 --dry   # all six release files in dist/
```
