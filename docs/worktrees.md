# Worktree sessions

Two sessions in one folder overwrite each other's files. `kyro -w` starts a session in a git worktree instead: a second checkout of the project, in a folder of its own and on a branch of its own. It needs git and a project with at least one commit.

```
kyro -w fix-login
  New worktree fix-login on branch kyro/fix-login, cut from main, in C:\Users\me\.kyro-worktrees\app-1f2e3d4c\fix-login.
  2 changed files in the project folder are not committed, so they are not in here.
```

| Command | Does |
| --- | --- |
| `kyro -w` | A new worktree with a short name Kyro picks. |
| `kyro -w <name>` (`--worktree <name>`) | The one of that name: made when there is none, else gone back into. |
| `kyro -w <name> "task"` | The same, starting on that task. |
| `kyro worktree list` | This project's worktrees and how they stand; `--all` for every project's. |
| `kyro worktree merge [name] [-m "message"]` | Merges one into the branch it was cut from. In its folder it needs no name. |
| `kyro worktree remove <name>` | Removes one and its branch. |
| `/worktree new [name]`, `list`, `merge [name]`, `remove <name>` | The same in a session. |

The word right after `-w` is the name; a message with a space in it is a message. For a first message of one word, give the name too: `kyro -w fix-login continue`.

`-w` goes with `--mode`, `--model`, `-p`, `--rpc`, `--rc` and the other start options, not with `--host` or `--kill`. With `--continue`, or `--resume <n, id or name>`, the session goes on with the worktree's own conversation when it has one, else with a copy of the project's; the conversation in the project folder stays as it is, and so do its workflow and its goal.

## What is in it

- **The last commit, nothing else.** Changes not committed in the project folder are not in a new worktree; Kyro says how many files that is.
- **No ignored files.** `.env`, `node_modules`, build output and `.kyro/settings.local.json` are not copied: set up in the worktree what it needs. Submodules are not checked out either.
- **The project's trust.** Kyro trusts a worktree it made itself for as long as the project folder is trusted. That does not reach back: from the worktree, the project folder is outside the session's folder like any other, and a write there gets the same check.
- **The project's memory and its rules.** Memory notes are shared with the project. Its ask and deny rules count here too, those of `settings.local.json` included; its allow rules only when they are in the worktree's own files.
- **Conversations, snapshots and approvals of its own.** `/undo` and `/diff` see only this worktree.

Worktrees are in `~/.kyro-worktrees/<project>/<name>`, outside of the project, so nothing searches, indexes or commits them by accident. `kyro uninstall` leaves them there.

## /worktree new

A session's folder is fixed when it starts, and with it the conversations, snapshots, language servers and permissions. So a running session does not move: `/worktree new` asks, saves this session and closes it, and a new one in the same terminal goes on in the worktree from a copy of the conversation, with the same mode, model and reasoning level. Work in the background and remote control of the old session end with it.

## When the session ends

When you leave a worktree session in the terminal, Kyro asks: keep it, merge it or remove it. `esc` keeps it.

- **Merge** goes into the branch the worktree was cut from. Files not committed are listed first, and committed only with your yes and your message. The project folder must have that branch checked out with nothing changed in it, new files included. When both sides changed the same lines, nothing is merged: Kyro names the files and leaves both sides as they were. To settle it, have Kyro merge that branch into the worktree's own in its session, then merge again.
- **Remove** deletes the folder and the branch `kyro/<name>`. With work in it that is nowhere else, not committed or not merged, Kyro asks a second time. What git ignores in it goes too, and is named. The conversations stay in Kyro's files and come back with a worktree of the same name.

A worktree another Kyro Code works in is never removed.

`-p`, `--rpc` and background sessions never ask: the worktree stays, and Kyro prints where it is. Without a terminal, `kyro worktree merge` needs `-m` for files not committed, and `kyro worktree remove` needs `--lose-work` when work would be lost.

## Remote control

`kyro --rc -w fix-login` runs the session in its worktree in the background, and the page shows that folder and branch. `/worktree` and the question at the end are for the terminal only, so a session on the page never waits for them.
