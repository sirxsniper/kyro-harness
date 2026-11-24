---
description: Commit from the diff
flow: quick
tools: [read_file, glob, grep_search, "run_shell_command:git"]
---
Commit the current changes. $ARGUMENTS

1. Run git status and git diff (staged and unstaged). Do not commit files that look like secrets, logs or build output; say which you left out.
2. Write the message: a short first line saying what changed and why it matters, then a few lines of detail if needed. Match the style of recent commits (git log -n 10 --oneline).
3. Stage the right files and commit. Do not push unless the user asked.

Done when the commit exists and you have shown its first line and hash.
