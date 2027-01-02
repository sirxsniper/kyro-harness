# Kyro in scripts: `kyro -p`

`kyro -p "task"` runs one task without the screen, prints the answer and ends with an exit code. It is the same Kyro: the same tools, checks, commands and settings.

```text
kyro -p "Why does TestLogin fail? Do not change anything."
kyro -p "/review"
kyro -c -p "Now write the changelog entry"
```

The task can be a slash command or a goal ([goal.md](goal.md#without-the-screen)). Words after `-p` need no quotes as long as no option follows them. `-c` and `--resume <n|id|name>` go on with a saved session.

## Before the first run

- **A model**: the one saved in the settings, or `--model <provider/model>`.
- **Trust**: the folder must be trusted, as its instructions, hooks and servers run. Open `kyro` there once, or pass `--trust`, which trusts it for good.
- **A mode that fits**: no one is there to say yes, so a call that would ask is not run. The model is told so, and stderr shows `needs approval`. Three ways to let it work, the narrowest first: `--allow` for exactly what the task needs, `--mode auto`, or `--mode bypass`.

| Mode | Without anyone to ask |
| --- | --- |
| Ask (the default) | It reads and searches, and runs commands that only look. |
| Auto | It also edits, builds, tests and uses the web. It does not delete, push, stop programs, change the system or use MCP tools. |
| Bypass | It does all of that. For a container or a machine you can lose. |

In every mode disasters such as `rm -rf /` are blocked (only `/settings` turns that off, for Bypass). Kyro's own files cannot be changed, its sign-ins cannot be read, a program Kyro did not start cannot be stopped, nothing runs as another user or with more rights (Windows' `sudo` and a service's program too), no user account is changed and no keys are pressed or clicks made on the desktop, as nobody can approve that: the model is told why and what to do instead, such as taking another port ([permissions.md](permissions.md)). Only what surely does one of these is refused: a search for their names, a program that only reads a directory, a browser test's typing and a dialog run as before.

## Options for one run

They hold for this run only and are never saved. Each needs `-p`; with the screen, `--rc` or `--rpc` Kyro refuses them. A mistake in one ends the run before the model is asked anything.

| Option | What it does |
| --- | --- |
| `--allow <rule>` | Runs what the rule names without asking. Can be given several times. |
| `--deny <rule>` | Refuses what the rule names, in every mode, Bypass too. Can be given several times. |
| `--instructions <file or text>` | Added at the end of the system prompt, so subagents follow it too. 64 KB at most. One word that looks like a path (`rules.md`) must be a file that exists. |
| `--mcp <file>` | Starts more MCP servers, beside those of your settings. |
| `--name <name>` | Names the session, as `/name` does, so `kyro --resume <name>` finds it. |
| `--no-save` | Leaves no session file, so nothing can be reopened. The snapshots for `/undo` and what the model saves to memory stay as usual. |
| `--schema <file>` | The answer must be JSON that fits this JSON Schema. See below. |

The options any start takes work too: `-C <folder>`, `--model`, `--sub-model`, `--effort`, `--agents`, `--host`, `--no-memory`, and `--goal-turns` for a goal. `--no-memory` has the run neither find nor save memory: no notes on its messages, no machines recorded, and the `memory` tool refuses; its first message says so, and the start of the prompt is the same as with memory on ([memory.md](memory.md#turning-it-off)).

### Rules

A rule is a tool, or a tool with what it may do in brackets. `*` stands for anything, and quotes keep the shell off it.

| Rule | What it covers |
| --- | --- |
| `edit` | Every call of that tool. |
| `run_shell_command(npm test*)` | Commands that start with `npm test`. In a line of several commands, all of them must be allowed; one that is denied refuses the whole line. |
| `edit(docs/*)` | Files under `docs`, from the project folder. `write_file` and commands that write need rules of their own. |
| `web_fetch(https://go.dev/*)` | Pages of that site. |
| `docs__search`, `docs__*` | A tool of the MCP server `docs`, or all of them. |
| `Kind(edit project)`, `Kind(web)` | Every edit in the project; every web search and page. Only for `--allow`. |
| `@me@box run_shell_command(uptime)` | The same on the host of `--host me@box`. With `--host`, `--allow` rules for files and commands need it. |

`--deny` always wins over `--allow`, and the `permissions.deny` and `permissions.ask` rules of your settings win over `--allow` too. No rule lets through a change to Kyro's own files, a look at its sign-ins, a stop of a program Kyro did not start, a run as another user, a change to a user account, keys pressed or clicks on the desktop, or a disaster. A rule that would match nothing, such as `Bash(ls)`, is refused with the right name, so a mistyped `--deny` never passes in silence.

A `kyro` the model itself starts with `--allow`, `--mcp`, `--trust` or Bypass is asked about in Auto, so a run cannot give itself more than you did.

### MCP servers

The file has `mcp_servers` as in `settings.json`, or `mcpServers` as other tools write it:

```json
{"mcp_servers": {"docs": {"command": "docs-server", "args": ["--read-only"]}, "issues": {"url": "https://example.com/mcp"}}}
```

They are treated as the servers of your settings: they start at once, so name only a file you trust, and their tools ask as MCP tools do. In a script allow the ones it needs, such as `--allow "docs__*"`. A name your settings already use is refused.

### An answer as JSON

With `--schema` the model is given the schema, and Kyro checks its last message. An answer that does not fit goes back to the model once, with what is wrong. If the second one does not fit either, the run ends with **exit code 8**.

- Plain output prints the bare JSON and nothing else on stdout; what is wrong goes to stderr.
- `--output json` and `stream-json` carry the parsed value as `answer`, or the list of problems as `schema_errors`.

Kyro checks types, `enum`, `const`, `properties`, `patternProperties`, `additionalProperties`, `required`, `items`, `prefixItems`, `uniqueItems`, `pattern`, the limits on length, count and size, `anyOf`, `oneOf`, `allOf`, `not`, `if`/`then`/`else` and `$ref` within the file. A keyword it does not check is refused at the start, never passed over; `title`, `description`, `default`, `examples` and `format` are only read by the model. The file can be 32 KB.

An answer is not checked when the run ends with an error or with code 3, 4 or 5.

## Output

| `--output` | On stdout |
| --- | --- |
| `text` (the default) | The answer. What Kyro does goes to stderr, a line for each tool call and notice. |
| `json` | One object at the end. |
| `stream-json` | One JSON object on each line while it runs, the last one the result. |

`json` gives:

| Field | What it is |
| --- | --- |
| `reply` | The answer: the turn's reply with its `Checked:` or `Not verified:` block last, also when a note of Kyro's drew a shorter reply after it (see [proof.md](proof.md)). |
| `answer`, `schema_errors` | With `--schema`: the parsed answer, or what does not fit. |
| `checks` | `checked` (they passed after the last change, or nothing changed: files put back as they were proven, or only the project's data written by a command, are no change), `failing`, or `not_checked` (the folder has no build or tests). `verified` is true for the first. |
| `evidence` | The checks that passed. |
| `changed_files` | The files it changed (not one put back as it was last proven, nor one the turn made and deleted again). |
| `media` | Each file the run's calls made (Kyro Cloud's pictures and songs, see [kyro-cloud.md](kyro-cloud.md)): `kind` (`image` or `audio`), `path`, `mime`, `bytes`, `width` and `height` or `seconds`, `title`, `also` (an animation's WebP, a song's `.txt`). Only when there is one; every output says each on stderr: `· saved <path> · 1024×1024 · 2.1 MB`. |
| `pictures` | Each picture the run took, as taken: `n` (its number, as the reply names it), `of` (the page or window), `url`, `width`, `height`, `full_page`, `state` (what was done on the page before it), `covered_by`, `reviewed`, `no_proof` (why it counts for nothing), `after_last_change`. Only when there is one; with `text`, the same list goes to stderr. |
| `tools` | Every tool call: `tool`, `summary`, `result`, and `error` when it failed or was refused. |
| `model`, `context_used`, `cache_percent` | The model and how full its context is. |
| `stopped` | What the run left running, which Kyro stopped at its end: each `job`, `command` and `ports`. |
| `error`, `refusal`, `weekly_limit`, `goal` | Only when there is one. |

`stream-json` sends lines by `type`: `text` (a piece of the answer), `reply_done`, `tool_start`, `tool_end` (with `media` when the call made files), `notice`, `goal`, `turn_end`, and at the end `result` with `reply`, `checks`, `changed_files` and the fields above that are there only when needed (`stopped`, `pictures` and `media` among them). Kyro Cloud's tools send words off this computer, so a run needs `--mode auto`, or `--allow make_picture` (`retouch_picture`, `make_song`), to use them. Signed in to a Kyro console, a run starts on the Kyro Cloud state last answered (under 7 days old, the same sign-in) and asks the console beside the run for the next start; only with nothing kept does it wait for the console's answer, 3 s at most. A line from a subagent has its name as `agent`. Pass over types you do not know: more may come.

A run never leaves a server behind. When it ends, Kyro stops the jobs it started, a server started with `&` in a command among them (see [permissions.md](permissions.md#servers-and-ports)), and says which on stderr: `· Stopped what the run left running: job 1 (php -S localhost:8123 -t ., port 8123)`. A `/bench` run and each task of `kyro bench run` do the same, and their results keep it as `stopped`.

An error before the run starts is `{"error": "..."}` with `json`, and `{"type": "error", "error": "..."}` with `stream-json`.

## Exit codes

| Code | Meaning |
| --- | --- |
| 0 | Done. The project's checks passed, or there was nothing to check. |
| 1 | An error: a bad option, no trust, no model server, a request that failed, or the run was stopped before it was done. |
| 2 | The project's checks fail after the last change. |
| 3 | The model server refused the run for its weekly limit. |
| 4 | The goal it worked on is not met. |
| 5 | The model declined to answer. |
| 6, 7 | `kyro diff` only: nothing changed, or no session or git to compare with ([diff.md](diff.md)). |
| 8 | The answer does not fit `--schema`. |
| 9 | `kyro wait --timeout` only: the session still runs. |

When several apply, the first of 1, 3, 5, 4, 8, 2 is given.

## Skills and memory in a run

Installing skills needs your yes, and a run has no one to ask: when the model is asked to add a skill from a link (the
`skill` tool's `install`), the run's answer says "Installing needs a yes and no one can answer here: run `kyro skill
add LINK` in a terminal." (E15), or, for a link the model found itself, that it is not installed and the link goes back
to you (E14). Two cases need no question: in Bypass (`--mode bypass`), one skill or bundle with no hooks or MCP servers
from a link written in the task itself installs, and the answer says what was added and how to turn it off; and
`kyro skill add <link> -y` in a script installs with programs off (`--with-programs` turns them on). With `--rpc` the
question comes as an `ask` event (header `Install`, `show` what it adds, the options), and the answer installs it.

Memory works in a run as in the screen: a message that names something memory knows gets those notes, and the machines
the run's commands reach are recorded (`--no-memory`, or `kyro memory off`, turns both off). `--no-save` keeps what the
model saves to memory.

## In the background

`kyro bg "task"` runs the same task in the background and gives the terminal back. It takes the options of `kyro -p`, before or after the task, and prints the run's id alone on stdout:

```sh
id=$(kyro bg "fix the failing tests" --mode auto --name "Failing tests")
kyro logs "$id" -f         # what it does, until it ends
kyro wait "$id"            # waits, prints the answer, ends with the run's exit code
kyro --resume "$id"        # goes on with it, here on the screen
```

- `kyro wait <id> --timeout <seconds>` gives up waiting with exit code 9; the task runs on. A `kyro --rc` session can be waited for too.
- `kyro ps` lists it while it runs and for a day after it ended, and `kyro stop <id>` ends it (exit code 1).
- A task that cannot start (no trust, an unknown model) says why at once and ends with code 1.
- When it ends, the `attention` hooks run.
- Its answer (`result.txt`) and what it printed (`output.log`) are in `~/.kyro/run/<id>/`.

## Driven by a program: `kyro --rpc`

`kyro --rpc` serves one conversation to a program, such as an editor or a service that runs tasks for people: JSON commands on stdin, one event a line on stdout. It stays up between messages, so its background jobs, helpers and prompt cache live on. It ends when stdin closes (it stops what it started, as `/exit` does) or at a stop request (SIGTERM, `kyro --kill`: the turn stops, the session is saved and the jobs run on, see below).

```sh
kyro --rpc --unattended --untrusted --session-dir ~/chats/42 -c --mode bypass
```

### Options for a program

| Option | What it does |
| --- | --- |
| `--session-dir <folder>` | With `--rpc` or `-p`: the sessions are in this folder, not the project's list, so each of the program's conversations can have a folder of its own in one project. With `-c` it goes on with the folder's last conversation, or starts one when it has none. It never goes on in a copy: a conversation another Kyro Code has open is an error. `--resume` does not go with it. |
| `--unattended` | With `--rpc`: nobody is asked anything. Questions, permissions, plan approvals and a goal's criteria are answered as `-p` answers them, and no `ask` or `permission` event is sent: a call that needs a yes comes back to the model as not run, with why. Helpers in the background go on after the reply while the process runs; their reports come with the next message. |
| `--untrusted` | With `--rpc` or `-p` (not with `--trust` or `-w`): none of the folder's own configuration is read: not its `.kyro/` settings, rules, hooks, MCP servers, skills, commands, agents, guides or plugins, not `.agents/skills`, not its `KYRO.md`, `AGENTS.md` or `CLAUDE.md`, nor those of the folders above it or inside it, and no language server starts. The folder is never trusted and the trust list is not written, so a file the model writes there changes no later run. Your own `~/.kyro/KYRO.md`, settings, skills and MCP servers still count. |

`--agents <n>` holds a Kyro console's own number of helpers too: `--agents 1` runs one at a time on a model the console would give three.

### Commands

Each is one line of JSON with a `type`. Any command may carry an `id` of the program's own: what answers it carries it back.

| Command | What it does |
| --- | --- |
| `{"type":"prompt","id":"k-1","text":"...","headers":{...}}` | A message. It is answered at once with `started` (or `error` when a turn runs or the headers are refused), then the turn's events, then `done`. |
| `{"type":"steer","text":"..."}` | A message read at the turn's next step. |
| `{"type":"abort"}` | Stops the turn or the compaction; `done` says `stopped`. |
| `{"type":"compact","id":"c-1","focus":"...","headers":{...}}` | Compacts the conversation, like a turn; `compacted` when it ends. |
| `{"type":"new"}` | A new conversation, in a new session file; `new_session`. |
| `{"type":"get_messages"}`, `{"type":"get_state"}` | `messages` (the conversation's texts), `state` (model, context, running, mode, checks, effort, session). |
| `{"type":"answer","id":"q1","text":"..."}`, `{"type":"permission_answer","id":"p1","allow":true}` | The answer to an `ask` or `permission` event (never sent with `--unattended`). |

`headers` are request headers for the model server: every request made for that turn or compaction carries them (its own, a helper's started meanwhile, a compaction's, a side request's), and none once it ends, so a helper still at work after `done` sends none. At most 4; each name is `X-` and 1 to 64 letters, digits or dashes; each value 1 to 512 printable ASCII characters; never `Authorization`, `Cookie`, `Host`, `X-Api-Key` or a header Kyro sets itself. They are never logged, never written to the session and never sent on a redirect to another host.

### Events

| Event | Fields |
| --- | --- |
| `ready` | `model`, `messages` (in the conversation it goes on with), `session` (`id`, the file's name as `kyro sessions` shows it, and `path`) |
| `started` | `id`: the prompt was taken |
| `text`, `reasoning` | `text`: a piece of the reply, or of the model's reasoning |
| `reply_done` | a reply is whole (`refusal` when the model declined) |
| `draft` | the reply before the last was a draft: Kyro asked about the proof and the model wrote it again, whole; a program may fold or drop the draft |
| `tool_args` | `call_id`, `tool`, `summary` (its file, once named), `size`: a call still being written |
| `tool_start` | `call_id`, `tool`, `summary`, `args` (each string cut to 256 KiB; `args_cut` then), `flags`, `unasked` |
| `tool_progress` | `call_id`, `tool`, `text`: the latest line of a command, at most ten a second, for a status line |
| `tool_output` | `call_id`, `tool`, `text`: a command's output whole as it comes, in finished lines (blank ones too) with kept passwords hidden, up to 1 MiB a call |
| `tool_end` | `call_id`, `tool`, `summary`, `result`, `error`, `display`, `output` (the end kept, at most 1 MiB; `output_more` bytes left out before it), `diff` and `diff_more` (lines left out) for a change, `duration_ms`, `flags`, `unasked`; for `run_shell_command` also `exit_code` (null when it did not end by itself: stopped, timed out, a background job) and `ran` |
| `compaction` | `phase` (`start`, `end`, `failed`), `auto` (Kyro started it: the window filled), `tokens_before`, `tokens_after` (at the end), `error` |
| `job` | `id`, `label`, `state`, `running`, `text`, and `left` for a job an earlier Kyro Code left running: a shell job's start and end |
| `notice`, `goal` | a line from Kyro; a goal's change |
| `turn_end` | `checks`, `suggestion`, `changed` (each file the turn changed by any means: `path`, `added`, `removed`, `binary`) |
| `done` | `id`, `reply`, `refusal`, `error`, `stopped`, `tokens_in` (read afresh) and `tokens_out` of the turn, `calls` (the main agent's tool calls), `ms` |
| `compacted` | `id`, `nothing` (fewer than 4 messages), `tokens_before`, `tokens_after`, `ms`, `error` (the week's limit among them), `stopped` |
| `new_session`, `messages`, `state` | answers to `new`, `get_messages`, `get_state`; `new_session` and `state` with `session` |
| `ask`, `permission` | a question or a permission to answer (never with `--unattended`) |
| `error` | `error`, and the command's `id` |

An event from a helper has its role as `agent`. `reasoning`, `draft`, `tool_args`, `tool_progress`, `tool_output`, `compaction` and `job`, and the fields of `tool_start`, `tool_end` and `turn_end` after `summary`, `result` and `suggestion`, are for `--rpc` only: `--output stream-json` keeps its lines as they were. Pass over types and fields you do not know: more may come.

An MCP tool call carries the model's call id in its `_meta` as `kyro/call_id`, so a server that asks someone about a call can say which one. A server's `timeout_s` in `mcp_servers` (1 to 3600) is how long one call of its tools may take; 600 without it.

### Jobs that outlive the process

A stop request (SIGTERM, `kyro --kill`, `kyro stop`) leaves the shell jobs running, a server among them, and writes them to `~/.kyro/run/left/<project>.json`, or with `--session-dir` to that folder's own file, `~/.kyro/run/left/<project>.session-<hash of the folder>.json`, so a conversation's jobs stay its own when several conversations share one folder (each console chat of the kyro-agent service). The next Kyro Code in the project (with `--rpc` or the screen; with `--session-dir`, the next one in the same folder) takes those still running as its own: `jobs` lists them as left by an earlier session, reads their logs and can stop them, the stop check counts their processes as its own, and their logs stay through the scratch sweep. It never stops one at its own end, as it did not start it. A job is taken only while one of the processes it had runs in its group, so a process number used again by another program is never taken for it. Windows keeps a command's processes in a job object another process cannot take: there, nothing is written or taken.

## Examples

**Fix the lint errors in CI, and nothing else.** Ask mode with two rules: it can edit and run the linter.

```bash
kyro --trust -p "Fix what npm run lint reports. Change nothing else." \
  --allow "Kind(edit project)" --allow "run_shell_command(npm run lint*)" \
  --deny "edit(package*.json)" --deny "write_file(package*.json)" \
  --name "lint fix" || exit 1
kyro diff session > lint.patch
```

**Sort a new issue, with an answer a script can read.** `issue.schema.json`:

```json
{
  "type": "object",
  "properties": {
    "kind": {"enum": ["bug", "feature", "question"]},
    "files": {"type": "array", "items": {"type": "string"}, "maxItems": 5},
    "summary": {"type": "string", "maxLength": 200}
  },
  "required": ["kind", "files", "summary"],
  "additionalProperties": false
}
```

```bash
kyro -p "Read issue.md, find the code it is about and sort it." --schema issue.schema.json --no-save > issue.json
case $? in
  0) jq -r .kind issue.json ;;
  8) echo "no usable answer: sort it by hand" ;;
  *) exit 1 ;;
esac
```

**A report each night, in PowerShell.** House rules from a file, one more server, and no push whatever the model thinks of.

```powershell
$r = kyro -C D:\work\shop -p "Update the dependencies, run the tests and write what changed to docs/updates.md" `
  --mode auto --deny "run_shell_command(git push*)" --instructions nightly.md `
  --mcp nightly-mcp.json --allow "issues__list*" --output json | ConvertFrom-Json
if ($LASTEXITCODE -ne 0) { "Not done ($LASTEXITCODE): $($r.error) $($r.checks)" } else { $r.changed_files }
```

With `-C`, the files the options name are looked up in that folder.
