---
name: create-guide
description: Create or improve a Kyro guide, a short note Kyro gives you at the moment it applies (a file touched, a command run, a failure, a workflow phase, before finishing). Use when the user wants a rule remembered at the right moment, or asks for a guide or guidance.
---

# Creating a Kyro guide

A guide is a short note Kyro adds at the end of a tool result, or to the user's message, when its trigger fires: "when you touch a migration, …", "when the build fails with …, …", "before finishing, …". It fires once per task (or once per session), so it reaches you exactly when it matters instead of sitting in the instructions, read once at the start and forgotten 50 messages later.

Pick the right tool for the rule:
- Always true for the project, short: a line in KYRO.md.
- Only true at a certain moment (certain files, a command, a failure, a phase, the end of a task): a guide.
- A whole way of doing one kind of task, several steps: a skill (load `create-skill`).
- Something that must be enforced, not just said: a hook (a `pre_tool` hook can refuse a call).

## Where it goes

- `.kyro/guides/<name>.md` in the project: this repository's rules (used once the folder is trusted).
- `~/.kyro/guides/<name>.md`: the user's own, in every project.
- `<plugin>/guides/<name>.md`: inside a plugin (load `create-plugin`).

A project guide replaces a user guide of the same name.

## The file

```markdown
---
when: files
paths: ["**/migrations/**"]
---
Never edit a migration that is already committed: the production database has run it. Add a new migration instead, named with the next number.
```

`when` is the trigger:

| when | fires when | needs |
| --- | --- | --- |
| `prompt` | the user's message contains one of `match` | `match` |
| `files` | a file matching `paths` is read, edited or written | `paths` |
| `command` | a shell command containing one of `match` runs | `match` |
| `failure` | a tool call fails; with `match`, only if the error contains one of them | |
| `phase` | a workflow phase named in `match` starts (plan, build, review, critique, fix, final_checks, done); without `match`, every phase | |
| `finish` | you are about to finish; with `paths`, only when a matching file changed in this task | |

- `match` is a list of words (any case, part of a word counts) or `/regular expressions/` (`/…/i` for any case).
- `paths` are globs relative to the project: `**/*.sql`, `src/api/**`; a glob without a slash matches the file name in any folder (`*.proto`).
- `once: session` gives it once a session instead of once a task. Optional `name:` (default: the file name).

## Writing the note

- One to four sentences. Kyro gives at most the first 1,200 characters, and a short note is followed better.
- Say what to do and why, as a fact about this project: "Run `make generate` after changing a .proto file: the Go code is generated from it and CI checks it is up to date." The reason lets the model handle cases the guide did not foresee.
- Write it for the moment it fires. A `files` guide is read right after the file is opened or changed; a `finish` guide right before the final reply, so it should say what to check or do before finishing.
- Make the trigger narrow. A guide that fires on every task becomes noise; `finish` without `paths` costs an extra step on every task, so keep those for checks that really apply every time.
- Never put secrets, keys or private hosts in a guide.

## Examples to adapt, not to copy

```markdown
---
when: command
match: ["git push", "npm publish"]
---
Releases go out from main only, after the changelog is updated. If this is not on main, stop and tell the user.
```

```markdown
---
when: failure
match: ["ECONNREFUSED", "connection refused"]
---
The local services run in Docker. If a connection is refused, check `docker compose ps` and start them with `docker compose up -d` before changing code.
```

```markdown
---
when: finish
paths: ["src/api/**"]
---
An API change needs docs/api.md updated in the same change: check the endpoints you touched are described there.
```

## After writing it

- Guides are read when Kyro starts: `/reload` loads a new or changed one. Read the file back once to check its front matter: a guide with a mistake in it is skipped.
- Tell the user where it is and what makes it fire.
