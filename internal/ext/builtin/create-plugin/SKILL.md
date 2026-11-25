---
name: create-plugin
description: Create or improve a Kyro plugin, a folder that bundles skills, commands, hooks, MCP servers and themes so they install and are shared as one. Use when the user asks for a plugin, wants related skills or commands packaged together, or wants to share their Kyro setup with others.
---

# Creating a Kyro plugin

A plugin is a folder Kyro installs as one piece: skills you load when a task needs them, commands the user types as `/name`, hooks that run around tool calls, MCP servers whose tools you can call, and themes. `kyro plugin add` installs one from a folder or a git address after showing the user exactly what it adds and runs; `/plugins` lists what is loaded. Write for two readers: the model that will use each part, and the person deciding whether to install it.

## Plugin or skill?

- One way of doing one kind of task, for this user or this project: make a skill instead (load `create-skill`). It needs no install and works at once.
- A plugin when several parts belong together and should travel together: a `/changelog` command with the skill that knows the house style; a hook that enforces a rule with the skill that explains the rule; an MCP server with the commands that use it. Or when the user wants to hand their setup to a team or publish it.
- Do not wrap a single skill in a plugin only to have one.

## Where it goes

- While you build it: its own folder, `<name>/`, where the user wants it (a sibling of the project, or their own projects folder). Ask only when it is really unclear. To share it through git, make the folder a repository (`git init`, then commit) so others can run `kyro plugin add <git URL>` once it is pushed; never push it yourself.
- For one repository's team: `.kyro/plugins/<name>/` inside it, committed with the code and used once the folder is trusted. `kyro plugin add <folder> --project` puts a copy there.
- `~/.kyro/plugins/<name>/` is where `kyro plugin add` installs it for the user. Do not write there yourself: installing shows the user what will run and asks first.

## The folder

```
<name>/
  plugin.json                  required
  skills/<skill>/SKILL.md      skills, each a folder (its other files beside it)
  commands/<command>.md        commands; the file name is the command
  themes/<theme>.json          themes
  scripts/                     programs the hooks or servers run (any name)
  README.md                    what it does, what it runs and why, how to install it
```

`plugin.json`, with every field (hooks and servers are optional and written exactly as in `settings.json`):

```json
{
  "name": "<letters, digits, . - _; becomes the installed folder's name>",
  "version": "1.0.0",
  "description": "<one line for kyro plugin list and /plugins>",
  "hooks": {
    "pre_tool":      [{"match": "<tool, glob or a|b>", "command": "<shell command>"}],
    "post_tool":     [{"match": "...", "command": "..."}],
    "session_start": [{"command": "..."}],
    "stop":          [{"command": "..."}]
  },
  "mcp_servers": {
    "<server>": {"command": "<program>", "args": ["..."], "env": {"KEY": "${KEY}"}, "enabled": true},
    "<server>": {"url": "https://…/mcp", "headers": {"Authorization": "Bearer ${TOKEN}"}}
  }
}
```

Leave out `hooks` and `mcp_servers` unless the plugin needs them; most plugins need neither. Bump `version` with every change worth an update: `kyro plugin update` shows it.

## Writing each part

**Skills.** Exactly like any other skill: load `create-skill` and follow it. The description decides whether a skill is ever used. A project's or the user's skill of the same name replaces a plugin's, so give each a specific name (`changelog-entry`, not `entry`).

**Commands.** Shape them like Kyro's built-in ones (they live inside Kyro, so there is no file to read): what to do with `$ARGUMENTS`, a few numbered steps, then "Done when …" naming what proves it is finished.

```markdown
---
description: <shown in the / menu>
flow: quick              # quick, tasks or workflow: how much the work needs planning
agent: reviewer          # optional: run in a subagent with a clean context (reviewer, critic, explorer)
tools: [read_file, glob, grep_search, edit, skill, verify, "run_shell_command:git"]   # optional: limit the tools
---
<what to do with $ARGUMENTS, what the user typed after the command; $TARGET is the same, or "the current changes" when nothing was typed>

1. <step>
2. <step>

Done when <what proves it is finished>.
```

`"run_shell_command:git"` allows only shell commands that start with `git`. A command that limits its tools must still list what its steps need: `skill` to load the plugin's skill, and `verify` when it changes files, since work is only done once verify passes. A user's or project's command of the same name wins over the plugin's.

**Hooks.** Each runs through the shell in the user's project folder, gets the event as JSON on stdin (`event`, `root`, `tool`, `args`, and `result` after a tool) and has 30 seconds. The environment has `KYRO_HOOK_EVENT`, `KYRO_TOOL`, `KYRO_PROJECT_DIR` and `KYRO_PLUGIN_DIR`, the plugin's own folder.
- `pre_tool` exit code 2 blocks the call; what it prints on stderr is the reason the model reads, so say what to do instead.
- `post_tool` output is added to the tool's result for the model; `session_start` output joins the instructions; `stop` runs when a turn ends and its output is shown to the user. Any other failing exit code is reported and ignored.
- `match` names tools: `run_shell_command`, `edit`, `write_file`, `read_file`, `glob`, `grep_search`, `web_fetch`, MCP tools as `<server>__<tool>`; `"edit|write_file"` for several, empty for all.
- Run the plugin's own scripts as `"$KYRO_PLUGIN_DIR/scripts/check.sh"`, quoted and never by a relative path: hooks run in the user's project. Keep them fast (they run on every matching call), executable and plain `sh` that works on macOS and Linux.

**MCP servers.** A command Kyro starts in the project folder, or a URL. `${KYRO_PLUGIN_DIR}` in the command, arguments, environment, URL or headers becomes the plugin's folder; `${NAME}` reads the user's environment variable `NAME`, which is how keys stay out of the plugin. A server named like one the user or project already has is left out, so pick a distinctive name. Its tools appear as `<server>__<tool>`.

**Themes.** `themes/<name>.json` in the format of a theme in `~/.kyro/themes/`: a `description` and `colours`, each role (`accent`, `text`, `dim`, `ok`, `bad`, `warn`, `user_bg`, …) with a `light` and a `dark` shade as `#rrggbb`; roles left out come from the default theme. `/settings` → Theme lists them after the user's own, and a built-in or user theme of the same name wins.

## Safety

- Hooks and servers run with the user's permissions, every session, without asking. Add them only when the plugin cannot work without them; a skill or a command runs nothing by itself.
- Keep each hook and server small enough to read in a minute, and say in README.md what each runs and why. The install screen shows the commands, so make them speak for themselves.
- Never put secrets, tokens, private hosts or personal paths in any file. Use `${NAME}` and name the variable in README.md.
- No network calls, and no writes outside the project, from a hook unless that is its purpose and README.md says so.

## Test it

1. Validate: `kyro plugin add ./<name>` shows what it adds and any problem with `plugin.json`, then asks before installing. Run from your shell tool it has no terminal to ask on, so it shows everything and stops without installing: that is the way to check a plugin. Install it (`-y`) only when the user asked you to, and say what it runs; otherwise give them the command. Add `--project` for a project plugin.
2. Plugins load when Kyro starts, or when the user types `/reload`: `/plugins` then shows each part, warnings and each server's state; `/skills`, `/hooks` and `/mcp` show them among the rest.
3. Try every part: type the command (or `kyro --trust -p "/<command> …"`), ask for a task the skill should catch, make a tool call the hook matches, call a server's tool.
4. After changing the folder, `kyro plugin update <name>` copies the change in; it asks again when the hooks, the servers or the files they run changed.

## Examples to adapt, not to copy

A changelog plugin: a command and the skill it relies on, nothing that runs by itself.

```
changelog/
  plugin.json                       {"name": "changelog", "version": "1.0.0", "description": "Changelog entries in the house style, and /changelog to add one."}
  commands/changelog.md             reads the changes since the last tag, loads the changelog-entry skill, adds the entry, shows it
  skills/changelog-entry/SKILL.md   the house style: newest first, Added/Changed/Fixed, one line per change in the reader's words, why it matters
```

A guard plugin: a rule enforced by a hook, and a skill so the model knows the rule before it trips over it.

```json
{
  "name": "no-push",
  "version": "1.0.0",
  "description": "Pushing is done by hand: blocks git push and explains why.",
  "hooks": {"pre_tool": [{"match": "run_shell_command", "command": "\"$KYRO_PLUGIN_DIR/scripts/no-push.sh\""}]}
}
```

`scripts/no-push.sh` reads the call from stdin, exits 0 unless the command contains `git push`, and otherwise prints "Pushing is done by hand here; commit and tell the user it is ready." to stderr and exits 2. Its skill says the same up front, so the model plans for it.

What they share: each part does one job, the skill carries the reasons, and anything that runs is small, explained and justified.

## After writing it

- Read `plugin.json` and every part as the person about to install it: is it clear what runs, and why?
- Run the checks above that are safe and cheap here.
- Tell the user where the folder is, what each part does, what runs on their computer, and the exact command to install it.
