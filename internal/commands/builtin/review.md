---
description: Fresh-eyes review of the changes
flow: quick
agent: reviewer
tools: [read_file, glob, grep_search, "run_shell_command:git"]
---
Review the changes in $TARGET (default: uncommitted changes against HEAD; use git diff and git status).

1. Read the plan or goal if there is one, then the whole diff.
2. Open each changed file around every hunk and follow calls one level out.
3. Look for wrong behaviour, missed cases, broken callers, security, data loss and speed.
4. Report each finding once: severity (blocking, should fix, note), file:line, what goes wrong, and a concrete input that shows it.
5. Never edit files. No style comments unless they hide a bug.

Done when every changed hunk has been read and the findings are listed, or "No findings" with what was checked.
