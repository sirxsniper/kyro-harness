---
name: create-skill
description: Create or improve a Kyro skill, a folder with a SKILL.md that Kyro loads for one kind of task. Use when the user asks for a new skill, wants a way of working turned into one, or a skill does not trigger or work well.
---

# Creating a Kyro skill

A skill teaches you how to do one kind of task the way this user or project wants it done. Kyro lists every skill by its name and description in your instructions; when a task matches, you load it with the `skill` tool and use what fits as guidance, with your usual tools. It is guidance, not a script: the user's request and Kyro's approvals still come first, and nothing in a skill runs by itself. Write for that reader: a capable model working in Kyro, not a person ticking boxes.

## Where it goes

- `.kyro/skills/<name>/SKILL.md` in the project: this repository's conventions. Used once the folder is trusted. (Skills in a project's shared `.agents/skills` load too.)
- `~/.kyro/skills/<name>/SKILL.md`: the user's own habits, in every project.
- `<plugin>/skills/<name>/SKILL.md`: inside a plugin, when the skill belongs with commands, hooks or servers that are installed and shared together (load `create-plugin` for the rest of it).

Pick the one the request implies and ask only when it is really unclear. The user is asked before you write the file. `<name>` is short kebab-case and matches the `name` field. A project skill replaces a user skill of the same name, and either replaces a built-in one.

## The file

```markdown
---
name: <kebab-case name>
description: <what it does, and when to use it>
---
<the instructions>
```

- The description is all you see before the skill is loaded, so it decides whether the skill is ever used. Say what it does and the situations and words that should bring it in ("Use when …"). One or two sentences; the list shows at most 500 characters of it. A `when_to_use:` line (Claude Code's form; `whenToUse:` is DeepSeek Harness's) is joined to it as "Use when: …", inside the same 500.
- `disable-model-invocation: true` makes a skill the user's to start (`/skill:<name>`): it is left out of your list and the `skill` tool will not load it for you. `user-invocable: false` keeps it out of the user's `/` menu. Other front matter (`allowed-tools`, `model`) is kept in the file and ignored: a skill never grants a tool or an approval.
- Other files in the folder (scripts, templates, reference notes) are listed when the skill loads. Point to them by relative path and read them with `read_file` only when a step needs them. Keep SKILL.md under about 150 lines and move long reference material into such files.

## Writing the instructions

- Start from how the user really works: read the code, configs, recent commits and docs that show it, and what they said; ask about what is missing. A skill that captures real conventions beats a generic one.
- Give the goal and the reason behind each rule, so the model can handle cases the skill did not foresee. "Keep the changelog newest first so a release reads from the top" carries further than a bare "ALWAYS".
- Give the decisions and the order that matters, not keystrokes. Say how to prove it worked: the commands `verify` should run, what to look for in a screenshot.
- Fit Kyro's way of working: `todo_write` for a few steps or `workflow` for bigger work, `run_shell_command` for builds and scripts (background for servers), the project's checks (Kyro runs them when a change is finished; say which commands prove the work), `ask_user` for choices only the user can make.
- Examples show the shape of good results. Present them as examples to adapt, never as text to copy.
- Leave out what any model already knows (how to write Go, what git is). Put in what only this user or project knows.
- Never put secrets, keys or private hosts in a skill; name the environment variable instead.

## Examples to adapt, not to copy

A project skill for releases:

```markdown
---
name: release
description: Cut a release of this service. Use when the user asks to release, ship, tag or publish a version.
---
Releases go out from main only. The version follows what changed since the last tag (fixes: patch; new options: minor; anything that breaks callers: major), because customers pin minor versions.

1. Find the last tag and read the commits since. Propose the version and a changelog entry grouped as Added, Changed, Fixed, and confirm both with the user.
2. Update CHANGELOG.md (newest first) and the version in internal/version/version.go.
3. Run the checks from KYRO.md with verify; a release never goes out with a failing check.
4. Commit as "Release vX.Y.Z" and tag it, then stop before pushing: pushing is the user's call.
```

A user skill for a habit:

```markdown
---
name: pr-description
description: Write a pull request description in the user's style. Use when asked for a PR description, PR text or a summary of a branch for review.
---
Reviewers read these on their phones, so keep them short and easy to scan: one line on the outcome, then what changed and why in a few bullets, then how it was tested with the exact commands. Link the issue when the branch name or commits mention one. No heading over a one-line section, and no filler such as "This PR …".
```

What they share: a description that names its triggers, the reason behind each rule, the checks that prove the result, and the points where the user decides.

## After writing it

- Read it again as the model that will load it. Is anything vague, generic, or true only for the case in front of you?
- Load it with the `skill` tool to check it is found and reads well. For a skill that changes files, try it on a small real case when that is cheap and safe.
- Tell the user where it is and what will bring it in. The `skill` tool finds it by name at once; the list in your instructions shows it from the next new conversation (`/new`, or `/reload` now), so the start of this one stays as it was. The user turns any skill off or on again with `/skills` (or `kyro skill off <name>`), without deleting it.
