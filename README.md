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

Disasters (`rm -rf /`, wiping a disk) are blocked in every mode. Every change is snapshotted; `/undo` restores the files of the last turn.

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

Session commands: `/model`, `/mode`, `/effort`, `/connect`, `/context`, `/compact`, `/undo`, `/resume`, `/new`, `/export`, `/jobs`, `/help`.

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
