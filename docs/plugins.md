# Plugins

A plugin is a folder that bundles skills, commands, guides, hooks, MCP servers and themes, so they are installed, updated and shared as one piece.

```sh
kyro plugin add https://github.com/acme/kyro-changelog   # from git
kyro plugin add https://github.com/acme/tools/tree/v2/plugins/changelog   # a folder of a repository, at a ref
kyro plugin add acme/kyro-changelog --ref stable          # owner/repo at a branch, tag or commit
kyro plugin add ./changelog                               # from a folder
kyro plugin add ./changelog --project                     # into this project's .kyro/plugins
kyro plugin list                                          # what is installed and what each adds
kyro plugin update [name]                                 # one or all
kyro plugin disable changelog                             # off without removing it
kyro plugin remove changelog
```

Skills, Claude Code plugins and marketplaces, pi packages and DeepSeek Harness skills from other tools are added with `kyro skill add` (see [skills.md](skills.md)): each becomes a plugin folder too, with its hooks and MCP servers off until you turn them on.

Plugins load when Kyro starts and again on `/reload`. Inside, `/plugins` lists them with everything each adds, and `/settings` → Plugins turns one on or off (applied by `/reload` or the next start).

## Where they live

| Where | Used |
| --- | --- |
| `~/.kyro/plugins/<name>/` | In every project. `kyro plugin add` installs here. |
| `<project>/.kyro/plugins/<name>/` | In that project, once the folder is trusted. Commit it to share it with the team. |

A plugin is used unless your settings list its name in `"plugins_disabled"`. A project's plugin replaces one of yours with the same name. Kyro Desktop, when it shares with Kyro Code, also loads the imports in Kyro Code's `~/.kyro/plugins` (only those `kyro skill add` made); a plugin of Kyro Desktop's own with the same name is used instead.

## The folder

```
changelog/
  plugin.json
  skills/changelog-entry/SKILL.md     skills: a folder each, as in ~/.kyro/skills
  commands/changelog.md               commands: the file name is the command, as in ~/.kyro/commands
  guides/changelog.md                 guides: notes given at the right moment, as in ~/.kyro/guides
  themes/dusk.json                    themes
  scripts/check.sh                    anything the hooks or servers run
  README.md
```

### plugin.json

```json
{
  "name": "changelog",
  "version": "1.0.0",
  "description": "Changelog entries in the house style, and /changelog to add one.",
  "hooks": {
    "post_tool": [{"match": "edit|write_file", "command": "\"$KYRO_PLUGIN_DIR/scripts/check.sh\""}]
  },
  "mcp_servers": {
    "release-notes": {"command": "node", "args": ["${KYRO_PLUGIN_DIR}/server/index.js"], "env": {"NOTES_TOKEN": "${NOTES_TOKEN}"}}
  }
}
```

| Field | |
| --- | --- |
| `name` | Required. Letters, digits, `.`, `-` and `_`, at most 64. The installed folder's name, and the label on everything it adds (`plugin changelog`). |
| `version` | Shown by `list`, `add` and `update`. |
| `description` | One line for `list` and `/plugins`. |
| `hooks` | Exactly as in `settings.json`: `session_start`, `user_prompt`, `pre_tool`, `post_tool`, `tool_failed`, `pre_compact`, `agent_end`, `attention`, `stop`, `session_end`, each a list of `{"match", "command"}`. |
| `mcp_servers` | Exactly as in `settings.json`: by name, `{"command", "args", "env"}` or `{"url", "headers"}`, and `"enabled": false` to leave one off. |

`kyro plugin add` and `list` point out fields Kyro does not read, unknown hook events, hooks without a command and servers without a command or URL. A plugin whose `plugin.json` cannot be read, or has no usable name, is skipped with a notice at start and shown as "not loaded" with the reason.

### How the parts fit in

- **Skills** join the skill list, labelled `plugin <name>`. A skill of yours or the project's with the same name wins over a plugin's, which wins over a built-in one.
- **Commands** join the `/` menu. Yours and the project's win over a plugin's of the same name.
- **Guides** fire like your own (see [guides.md](guides.md)). Yours and the project's win over a plugin's of the same name.
- **Agents**: each `agents/<name>.md` is a custom agent, as in `~/.kyro/agents/`. Yours and the project's win over a plugin's of the same name.
- **Hooks** run after yours and the project's, in the project folder, with the event as JSON on stdin. They also get `KYRO_PLUGIN_DIR`, the plugin's folder, so `"$KYRO_PLUGIN_DIR/scripts/check.sh"` runs the plugin's own script. A `pre_tool` hook that exits with 2 blocks the call.
- **MCP servers** start with the others. `${KYRO_PLUGIN_DIR}` in the command, arguments, environment, URL or headers is replaced by the plugin's folder; `${NAME}` reads your environment, so keys never sit in the plugin. A server named like one of yours or the project's is left out, with a notice: yours is used.
- **Themes**: each `themes/<name>.json` is a theme in the same format as one in `~/.kyro/themes/`. `/settings` → Theme lists them after your own; a built-in theme or one of yours with the same name wins.

## Installing, updating, removing

`kyro plugin add` takes a git address (`https://…`, `git@host:…`, `ssh://…`, `file://…`, or a path ending in `.git`) or a local folder. A git plugin is cloned with `--depth 1`; a folder is copied as plain files, leaving out `.git` and links. A GitHub, GitLab or Codeberg `tree/<ref>/<folder>` link, `owner/repo`, `--ref <ref>`, an archive or an npm package goes through the import engine instead: only that folder is fetched (no `.git` kept), at that ref, and `kyro plugin update` fetches the same ref and folder again. Before anything is installed it shows the name, version and description, every skill and command, every hook with its full command, every MCP server with its command or URL, and the themes, then asks. Hooks and servers run programs on your computer with your permissions, so read them. `-y` skips the question, for scripts.

`--project` installs into the project's `.kyro/plugins`. A plugin from git is then kept without its `.git` folder, so the project's own repository can hold it.

`kyro plugin update` brings plugins up to date from where they came from:

- a git plugin in `~/.kyro/plugins` is fetched and moved to the newest commit, as `git pull` would; one with changes of its own is left alone;
- a project's git plugin is cloned again and compared file by file;
- a plugin added from a folder is compared with that folder and copied again.

It lists the files that changed and the hooks and servers added, changed or removed. When the hooks or servers changed, or a file they may run (anything but Markdown and themes), it asks again before applying the update.

`kyro plugin remove <name>` deletes the plugin's folder (`--project` for a project's plugin). Where a plugin came from is kept in `.kyro-source.json` inside its folder: its source, ref, folder and commit; for an import (`kyro skill add`) also what it was (`format`), the app it was written for and every file's sha256, so an update can tell your own changes from upstream's.

## Imports

A plugin `kyro skill add` made is an import: its record says so. Its hooks and MCP servers are not loaded until its name is in `"plugin_programs_on"` (`kyro skill programs on <name>`, or "Install with them on" when it was added), since they came from someone else; its skills, commands and agents load at once. `/plugins` shows "programs off" and the command that turns them on, `kyro mcp list` shows its servers "off until kyro skill programs on <name>", and `kyro mcp doctor` never starts them until then, even named. Plugins added with `kyro plugin add` keep running theirs, as you saw and confirmed them when you added it.

`kyro plugin update` leaves an import to `kyro skill update` and says so (its source is a Claude Code plugin or a skills folder, not a Kyro plugin). `kyro plugin remove` removes an import as `kyro skill remove` does, its yes to its programs included. `kyro plugin add` of a Claude Code plugin, a marketplace, a pi package or a skills folder says what it is: `kyro skill add` imports it.

## Making one

Ask Kyro: "make a plugin with a /changelog command and a skill for writing entries". Its built-in `create-plugin` guidance covers when a plugin is better than a single skill, the folder and every field, how to write each part to fit how Kyro works, keeping hooks and servers small and explained, and testing it. To try a plugin while you work on it:

```sh
kyro plugin add ./changelog      # validates it and shows what it adds
kyro                             # a new session loads it; /plugins shows it
kyro plugin update changelog     # after each change to the folder
```

### Example: a command and its skill

Nothing in it runs by itself, so it is safe to share widely.

```
changelog/
  plugin.json                       {"name": "changelog", "version": "1.0.0", "description": "Changelog entries in the house style, and /changelog to add one."}
  commands/changelog.md
  skills/changelog-entry/SKILL.md
```

`commands/changelog.md`:

```markdown
---
description: Add a changelog entry for the current changes
tools: [read_file, glob, grep_search, edit, skill, verify, "run_shell_command:git"]
---
Add a changelog entry for $TARGET.

1. Read the commits since the last tag (git log) and the current diff.
2. Load the changelog-entry skill and write the entry the way it says.
3. Show the entry and where it went.

Done when CHANGELOG.md has the new entry at the top.
```

A command that limits its `tools` must list what its steps use: `skill` to load a skill, and `verify` when it changes files, because work is only done once verify passes.

### Example: a rule enforced by a hook

```json
{
  "name": "no-push",
  "version": "1.0.0",
  "description": "Pushing is done by hand: blocks git push and says why.",
  "hooks": {"pre_tool": [{"match": "run_shell_command", "command": "\"$KYRO_PLUGIN_DIR/scripts/no-push.sh\""}]}
}
```

`scripts/no-push.sh`:

```sh
#!/bin/sh
# Blocks git push; the model reads the reason and tells the user instead.
if grep -q 'git push'; then
  echo "Pushing is done by hand here: commit, then tell the user it is ready." >&2
  exit 2
fi
```
