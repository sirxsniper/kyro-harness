# Guidance

Instructions in a system prompt are read once, at the start. Fifty messages later, in the middle of a long task, a model has often lost them. Kyro does what a good colleague does instead: it watches the work and says one short thing at the moment it matters.

Your own guides work the same way, for the rules of your projects.

## Kyro's own guidance

Kyro's own guidance is built in. It covers the pitfalls that cost a coding agent the most: repeating what already failed, searching in the wrong place, writing a placeholder instead of the code, quietly changing a test to make it pass, losing sight of the request in a long task, finishing with work left open. When Kyro sees one, the model gets a short note: what Kyro saw and one thing to do.

- **At the right moment, in the right place.** A note comes at the end of the latest tool result, so the model reads it with what it is working on, and its reasoning and the server's prompt cache are kept.
- **Rare.** Each note fires once, and only a few can come in a task. When the model is finishing, only work it left open can hold it back.
- **Visible.** Each one shows as a quiet line in the conversation (`✦ guidance · the same command failed twice`), and `/guides` counts them for the session.
- **Measured.** A note stays only if the bench shows it helps: one that cost steps on tasks the model was finishing anyway was taken out. Compaction keeps the task list and the workflow's phase, so the plan survives it.

It is part of Kyro, not a setting: it cannot be changed or turned off.

## Your own guides

A guide is a Markdown file with a short front matter, in `~/.kyro/guides/` (every project), the project's `.kyro/guides/` (used once the folder is trusted), or a plugin's `guides/` folder. A project guide replaces one of yours with the same name.

```markdown
---
when: files
paths: ["**/migrations/**"]
---
Never edit a migration that is already committed: the production database has run it. Add a new one with the next number.
```

| `when` | Fires when | Needs |
| --- | --- | --- |
| `prompt` | your message contains one of `match` | `match` |
| `files` | a file matching `paths` is read, edited or written | `paths` |
| `command` | a shell command containing one of `match` runs | `match` |
| `failure` | a tool call fails; with `match`, only when the error contains one of them | |
| `phase` | a workflow phase named in `match` starts; without `match`, every phase | |
| `finish` | the model is about to finish; with `paths`, only when a matching file changed in the task | |

- `match`: words (any case; part of a word counts) or `/regular expressions/` (`/…/i` for any case), as a list `[a, b]`, a YAML list, or `a, b`.
- `paths`: globs relative to the project (`**/*.sql`, `src/api/**`); a glob without a slash matches the file's name in any folder.
- `once: session` gives it once a session instead of once a task. `name:` is optional (default: the file name).
- Keep a guide to a few sentences: the first 1,200 characters are given. Say what to do and why, as a fact about the project.

`/guides` lists the built-in guides and yours, with any problem found in a file. The easiest way to write one is to ask: Kyro's built-in `create-guide` skill knows when a guide beats a line in KYRO.md, a skill or a hook, and how to word one.

## The `user_prompt` hook

A hook that runs when you send a message. It gets `{"event": "user_prompt", "prompt": "…", "root": "…"}` on stdin, and what it prints goes to the model with your message, as context. Useful for things the model should always know fresh: the branch and what changed, today's ticket, the state of a service.

```json
"hooks": {
  "user_prompt": [{"command": "git status --short | head -20"}]
}
```

## Compacting when idle

When nothing has happened for 10 minutes and the conversation fills at least 15% of the context window, Kyro compacts it, as `/compact` does: older turns are summarised, the latest ones (about 20,000 tokens) stay word for word, and the task list and workflow phase are carried over. Your next message then starts from a lean context, which is faster and keeps the model's attention on what matters. Nothing happens while a menu, a question or text in the input box is open; a message you send meanwhile waits for it, and Esc stops it without changing anything. `/settings` → Compact when idle sets the minutes (or off) and the share of the context.

## Proving it helps

Every note costs a little attention, so each one has to earn its place. `kyro bench run --guides off` runs the bench without Kyro's notes; compare it with a normal run. The report lists the notes each task got. Four bench tasks tempt the mistakes guidance is there to catch.
