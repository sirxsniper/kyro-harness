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
- `kyro -p "task"` runs one task without the screen. `kyro --continue` reopens the last session.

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

## Commands

Work commands are Markdown instruction files: `/plan`, `/build`, `/goal`, `/review`, `/critique`, `/fix`, `/verify`, `/test`, `/commit`, `/explain`, `/init`. Put a file with the same name in `.kyro/commands/` (project) or `~/.kyro/commands/` (you) to change one, or a new file to add a command.

Session commands: `/model`, `/mode`, `/effort`, `/connect`, `/context`, `/compact`, `/undo`, `/rewind`, `/resume`, `/new`, `/export`, `/jobs`, `/help`.

## Settings

Every setting can be changed inside Kyro with `/config`: mode, model, vision and subagent models, how many subagents run at once, reasoning effort, longest reply, servers and keys, the Exa key, saved permission rules, trusted folders. Nobody needs to open these files; they are listed for reference.

## Files

| Where | What |
| --- | --- |
| `~/.kyro/settings.json` | servers, model, default mode, rules |
| `~/.kyro/KYRO.md` | your instructions for every project |
| `KYRO.md` (or AGENTS.md / CLAUDE.md) | project instructions; a `## Checks` list sets what verify runs |
| `.kyro/settings.json`, `.kyro/settings.local.json` | project rules |
| `.kyro/commands/` | project commands |
| `~/.kyro/sessions/`, `~/.kyro/memory/`, `~/.kyro/snapshots/` | session logs, memory notes, undo snapshots |

API keys live in the system key store (macOS Keychain, Linux Secret Service) or environment variables, never in settings files. Nothing is sent anywhere except to the model you chose and, for web search, Exa.

## Build

```sh
go test ./...
go build -o kyro ./cmd/kyro
scripts/release.sh v0.1.0 --dry   # all six release files in dist/
```
