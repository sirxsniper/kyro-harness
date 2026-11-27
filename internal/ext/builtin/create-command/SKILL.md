---
name: create-command
description: Create or change one of the user's own slash commands, a Markdown file that becomes /name in Kyro. Use when the user wants a prompt they repeat turned into a command, or a command changed.
---

# Creating a Kyro command

A command is a prompt the user runs by name: `/release 1.4.0`. Kyro sends its body as the user's message, with what was typed after the name put in.

## Where it goes

- `.kyro/commands/<name>.md` in the project. Used once the folder is trusted.
- `~/.kyro/commands/<name>.md`: the user's own, in every project.

The file name is the command (`release.md` is `/release`). A project command replaces the user's of the same name, and either replaces a built-in one. The user is asked before you write the file; `/reload` loads a new one.

## The file

```markdown
---
description: <one line shown in the / menu>
usage: <what to type after it> · empty: <what it does with nothing>
---
<the prompt; $ARGUMENTS is what was typed after the name>
```

Optional lines, each only when the command needs it:
- `agent: reviewer` (or critic, explorer, or one of the user's agents): it runs in that subagent with a clean context.
- `tools: [read_file, grep_search, "run_shell_command:git"]`: the only tools it may use; `run_shell_command:git` allows only commands starting with git.
- `write: [CHANGELOG.md, docs/*.md]`: the only files it may write or edit.

## Writing it

- Write the body as the request the user would type, complete: what to do, in what order, how to know it is done. Use `$ARGUMENTS` where their words go, and say what to do when it is empty.
- Keep it to one job. Point to a skill (`load the release skill`) for long conventions instead of repeating them.

## Example to adapt, not to copy

```markdown
---
description: Write the changelog entry for a version from the commits since the last tag
usage: <version> · empty: the next patch version
write: [CHANGELOG.md]
---
Write the CHANGELOG.md entry for version $ARGUMENTS (with nothing given, the next patch version after the latest tag). Read the commits since the latest tag (git log $(git describe --tags --abbrev=0)..HEAD), group them under Added, Changed and Fixed, one plain line each, newest version at the top. Change nothing else.
```
