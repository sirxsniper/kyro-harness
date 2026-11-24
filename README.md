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
- `kyro -p "task"` runs one task without the screen. `kyro --continue` reopens the last session.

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
