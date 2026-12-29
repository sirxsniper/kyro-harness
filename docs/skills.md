# Skills

A skill is a folder with a `SKILL.md`: a name, a one-line description, and instructions the model loads when a task needs them. Skills are guidance: the model reads one with the `skill` tool before it starts a matching task and uses what fits; your request, Kyro's instructions and its approvals always come first, and nothing in a skill runs by itself.

Kyro reads the Agent Skills format that Anthropic, Claude Code, pi and DeepSeek Harness share, so their skills work here as they are.

```sh
kyro skill add https://github.com/anthropics/skills/tree/main/skills/pdf   # one skill from a link
kyro skill add https://github.com/anthropics/skills --pick docx,pptx       # some skills of a collection
kyro skill add pi:anti-slop-repo                                           # one from pi on this computer
kyro skill list                                                            # every skill: on or off, where from
kyro skill off pdf                                                         # off without removing it
kyro skill update                                                          # bring imports up to date
kyro skill remove pdf
```

`kyro skills` is the same command. In a session, say "add this skill <link>" and Kyro installs it with the same preview and question; `/skills` and Kyro Desktop's Settings → Skills do the same with a picker.

## Where skills come from

| Where | Used |
| --- | --- |
| `<project>/.kyro/skills/<name>/` | In that project, once the folder is trusted. Wins over every other skill of the same name. |
| `~/.kyro/skills/<name>/` | Yours, in every project. |
| `~/.kyro/plugins/<bundle>/skills/<name>/` | Imports and plugins (`kyro skill add`, `kyro plugin add`). |
| `<project>/.agents/skills/<name>/` | The shared `.agents` folder of a trusted project. |
| Built in | `create-skill`, `create-command`, `create-guide`, `create-plugin`, `create-agent`, `git`. |
| `other_skills` folders | Other apps' skill folders used in place (`kyro skill link`); a skill of the same name anywhere else wins. |

## Adding skills from a link

`kyro skill add` takes:

- GitHub, GitLab and Codeberg repositories, their `tree/<ref>/<folder>`, `blob/…/SKILL.md` and raw links, `owner/repo`, `owner/repo@ref`, pi's `git:github.com/o/r@ref` and DeepSeek Harness's `github:o/r#<commit>` forms; any `https://…/x.git`, Azure DevOps `_git` links and gists. `git@github.com:o/r.git` is read as its https address: Kyro fetches over https only, never with a password or token in the link, before the host or in its `?query` (git uses the sign-in it has saved; Kyro never asks for one or opens a sign-in window).
- `https://skills.sh/<owner>/<repo>/<skill>`.
- `.zip`, `.skill` and `.tgz` files and links.
- `npm:<package>[@version]`, an npmjs.com or pi.dev package page.
- `name@marketplace` for a Claude Code marketplace on this computer (`frontend-design@claude-plugins-official`): the plugin comes from the marketplace's own repository, so updates follow it. Claude Code's own `claude-plugins-official` and Anthropic's `anthropic-agent-skills` (`document-skills@anthropic-agent-skills`) are known without Claude Code here, as are marketplaces Kyro imported before.
- A DeepSeek Harness plugin index (a `.json` link).
- A folder or a file on this computer, and `claude:`, `pi:`, `dsh:`, `agents:`, `codex:` with a skill's name.
- An install command pasted from a README (`npx skills add o/r --skill pdf`, `pi install npm:p`, `claude plugin install a@m`, `/plugin marketplace add o/r`, `dsh plugin add …`, `pnpm add …`, `git clone …`): Kyro reads the source out of it and never runs it.

What it finds is shown before anything is written: each skill with its description, what it needs (its `compatibility`, a `package.json`, a `requirements.txt`, the keys it names), its scripts, Claude's tool names it uses, the commands and agents converted to Kyro's form, MCP servers and hooks with their full commands, and what is not imported and why. A repository with several skills or plugins asks which (all, or choose); one with hooks or MCP servers asks whether to install them off or on. `-y` answers yes, with hooks and servers off unless `--with-programs` is given too.

| Option | |
| --- | --- |
| `--pick a,b` | Only these skills or plugins. |
| `--all` | Everything, without asking which. |
| `--ref <ref>` | A branch, tag or commit (a full commit pins it). |
| `--name <name>` | The bundle's name. |
| `--project` | This project's `.kyro/plugins` (a trusted folder only). |
| `--with-programs` | Turn its hooks and MCP servers on, after you saw them. |
| `-y`, `--yes` | Do not ask. |

Git fetches only what is needed: the trees of one commit, then the manifests and every `SKILL.md` to list the skills, then only the folders you picked; a skill from a 500 MB repository costs a few MB. No git hook, submodule, link or line-ending change ever applies, and nothing in an import runs when it is installed (no `npm install`, no scripts, no `` !`command` `` lines, no hooks, no MCP servers). Files that hold keys (`.env`, `*.pem`, `id_rsa`, `auth.json`, `.npmrc`, text with a key in it) are left out and named; Markdown that shows an example key is kept and named. An import stops past 100 MB, 5000 files, a file of more than 20 MB, or 3 minutes. A marketplace or index on the internet can name only sources on the internet (https), and its commits and refs are plain refs, never git options.

When the model installs one in a chat, a link you typed is installed after one question (none in Bypass for a single skill with no hooks or servers); a link the model found itself is always asked about, Bypass too: first whether Kyro may look at it (nothing is fetched before that yes), then the install, and the question says the model found it. Subagents and read-only turns never install.

## Where an import goes

Each import is a plugin folder, a bundle, in `~/.kyro/plugins/<bundle>/`:

```
pdf/
  plugin.json             name, version, description
  .kyro-source.json       where it came from: source, ref, folder, commit, every file's sha256
  skills/pdf/...          the skill, byte for byte as upstream
  commands/<name>.md      Claude commands and pi prompts, in Kyro's form
  agents/<name>.md        Claude and pi agents, in Kyro's form
  .kyro-import/programs.json  its MCP servers and hooks (off until you say yes)
  .kyro-import/original/  the upstream files that were converted, keys taken out
  .kyro-import/report.txt what the preview said
```

One skill makes a bundle named after it; a collection is named after its repository (`<owner>-<repo>` for one called `skills`); a marketplace plugin after the plugin. The same link again installs nothing new, or adds the newly picked skills to the bundle. A bundle of the same name from somewhere else asks: install as `<name>-2`, replace it, or not.

What is converted:

- Claude commands become Kyro commands: `argument-hint` is the usage, `allowed-tools` is dropped (Kyro never pre-approves a tool), and `args: claude0` or `args: claude1` says how `$0`/`$1` count (see [Commands](#commands-arguments)). A command named like one of Kyro's own (`/review`) is named `/<bundle>-review`.
- pi prompts become Kyro commands with `args: pi`.
- Claude and pi agents become Kyro agents: tools mapped (`Read` = `read_file`, `Bash` = `run_shell_command`…), `maxTurns` as `max_steps`, Claude's model words dropped.
- `.mcp.json` servers and Claude hooks go into `.kyro-import/programs.json`, **off**, never into `plugin.json`: an older Kyro Code (0.1.80) or Kyro Desktop (0.1.2) on the same folder runs every `plugin.json`'s hooks with no yes, and never reads this file. Keys in a server's settings become `${NAME}`, read from your environment; the originals kept for updates have them taken out too. A hook whose command holds a key keeps it (it needs it to run), and the preview says so with the key shown as `[hidden]`.
- Not imported, each said: language servers, output styles, Claude themes, workflows, hooks of type http, prompt or agent, JavaScript hook modules, pi extensions and DeepSeek Harness program code.

## Hooks and MCP servers of an import

They run programs on your computer, so an import's stay off until you say yes: "Install with them on", or later

```sh
kyro skill programs on hookify     # shows each command, then asks
kyro skill programs off hookify
```

In a session, `/settings` → Plugins and `p` on the import do the same (the question shows each hook's command and each
server); `/plugins` says whether an import's programs run and where it came from. Programs turned on or off start or
stop at `/reload` or the next start, not in the middle of a turn.

(`plugin_programs_on` in your settings). A Claude Code plugin's hooks run with Claude's input on stdin (`hook_event_name`, `tool_name`, `tool_input`…), `CLAUDE_PLUGIN_ROOT` and `CLAUDE_PROJECT_DIR`, and their JSON answer is read (`"decision": "block"` blocks a call). What an import's `session_start` hook prints goes on the conversation's first message, never into the system prompt. An update that changes what they run turns them off again: the hooks or servers themselves, or any file of the bundle that is not documentation (a hook's script, a server's code behind the same command). Going back with `kyro skill rollback` does the same.

## In a session: /skills, or just the link

`/skills` lists every skill Kyro loads here, grouped by where it came from: installed from links, yours, this
project's, plugins, other tools' folders, built into Kyro. `●` is on, `○` off, `◐` yours to start with
`/skill:<name>`; enter turns the skill on or off, `d` shows its folder, where it came from and its licence. The first
rows add more:

- **+ Add from a link** (or `/skills add <link>`, `--project` for this project): a GitHub or GitLab link to a repo, a
  folder or a `SKILL.md`, `owner/repo`, an install command from a README, a `.zip` or `.skill`, `npm:<package>`, a
  folder, or `claude:`/`pi:`/`dsh:` and a name. Kyro shows what it adds above one question; a collection first asks
  which: all of them, a list where space or enter ticks a row, or Only some with their names typed. A choice can be
  typed too (its words or its number); anything else is asked again.
- **Found on this computer**: the skills of Claude Code, pi, DeepSeek Harness, `~/.agents`, Codex and the other Kyro app
  here (Kyro Desktop's in Kyro Code, Kyro Code's in Kyro Desktop, but not the plugins Kyro Desktop shares and loads
  already); enter copies one in, or uses that app's folders in place.
- **Other apps' skill folders**: the folders used in place (`other_skills`); add one by its path, or stop using one.

Or say it in the chat: "add this skill https://github.com/anthropics/skills/tree/main/skills/pdf". The model installs
it with the skill tool, the same preview and question come up, and it can load the new skill at once; a link the model
found itself (a web search, a page) is always asked about, in Bypass too: first whether Kyro may look at it, then the
install, and the question says so. A change made in the session is loaded again at once when Kyro is idle, else when
it finishes. `/settings` → Connections has the same list (Skills) and the folders (Other apps' skill folders);
`/settings` → Plugins turns a whole import on or off, and `p` its programs.

## On and off

`kyro skill off <name>` turns a skill off (it leaves the prompt's list and the skill tool refuses it); `kyro skill on <name>` turns it back on. A skill of that name wins over a bundle of the same name; a name that is only a bundle turns the whole bundle off (its skills, commands, agents and hooks); `--bundle` always means the bundle. A skill with `disable-model-invocation: true` is yours to start with `/skill:<name>`, never listed for the model.

The list of skills is part of the start of every conversation, kept the same from chat to chat: a change (an install, an update, on or off, here or in another terminal or in Kyro Desktop) applies at the next new conversation; a running one gets a short note naming what changed.

## Updating, removing, going back

```sh
kyro skill update [bundle] [--check] [--ref main]
kyro skill remove <name|bundle>
kyro skill rollback <bundle>
```

`update` fetches the same source, ref and folder, and shows the changed files, descriptions, hooks and servers; one question covers every import that changed. A bundle pinned to a commit stays there (`--ref main` follows main). Files you changed since the install are named in the same question: update (your version is kept in `.prev/<bundle>`), keep yours, or not. The version before the last update is kept in `~/.kyro/plugins/.prev/<bundle>`; `rollback` swaps it back. `remove` of a skill that is its bundle's only one removes the bundle; of a bigger bundle, it asks.

On Windows a bundle whose MCP server another program runs (Kyro Desktop, another session) cannot be replaced: Kyro tries once more after 2 seconds, then says which and changes nothing.

## Other tools on this computer

```sh
kyro skill find [claude|pi|dsh|agents|codex]   # their skills, prompts and agents
kyro skill add pi:anti-slop-repo               # copy one in (update copies it again)
kyro skill link pi                             # use pi's folders in place (other_skills)
kyro skill unlink pi
```

Kyro reads only their skill folders: Claude Code's `~/.claude/skills`, the plugins it installed and its cloned marketplaces; pi's `~/.pi/agent/skills`, the folders its settings name, its packages, prompts and agents; DeepSeek Harness's `~/.dsh/skills`; `~/.agents/skills`; `~/.codex/skills`; a trusted project's `.claude/skills`, `.pi/skills`, `.dsh/skills`. Never their sign-ins, sessions or settings beyond the skill folders.

## Commands' arguments

Every command fills `$ARGUMENTS` and `$TARGET`, and `${ARGUMENTS:-default}`. A command whose front matter has `args:` also takes positional arguments (split as a shell does, quotes keep words together):

| `args:` | |
| --- | --- |
| `pi` | `$1`…`$9` (`$1` is the first), `$@`, `${1:-default}`, `${@:-default}`, `${@:2}`, `${@:2:3}`; a missing one is empty. |
| `claude0` | `$0`…`$9` (`$0` is the first, Claude Code's rule today), `$ARGUMENTS[0]`; a missing one stays as written; with no placeholder the arguments are added as `ARGUMENTS: …`. |
| `claude1` | As `claude0`, but `$1` is the first (older Claude commands). |

A `$` right after a letter, a digit, `$` or `\` is never a placeholder (`$B$2` stays), and `\$` gives `$`. A command without `args:` keeps `$1` as written, so `awk '{print $1}'` in it is safe.
