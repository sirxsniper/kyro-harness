---
description: Fresh-eyes review: verdict, findings by severity, fixes
usage: [what to review] · empty: the current changes
agent: reviewer
tools: [read_file, glob, grep_search, repo_map, verify, "run_shell_command:git"]
---
Review $TARGET.

What to review: what is named above (a range such as main..feature, a branch or files). With nothing named, the uncommitted changes against HEAD (git status, git diff HEAD), or the last commit (git show HEAD) when nothing is uncommitted.

1. Read the plan or goal if there is one (.kyro/plans/), then the whole diff.
2. Open each changed file around every hunk and follow the calls one level out: the callers of what changed, and what it calls.
3. Run the project's checks with verify (it runs the project's own commands) and use the result as evidence.
4. Check that it does what it should with the input it will really get: missed cases (empty, huge, missing, concurrent, failing), broken callers, security (input, secrets, permissions), data loss, error handling, speed, and whether the tests cover the change.
5. Report in this shape:
   Verdict: Ready, Ready after fixes, or Not ready, and one line on why.
   Findings, the most severe first, each with:
   - Severity and kind: blocking, should fix or minor; bug, security, data, performance, tests, design or docs.
   - Where: file:line.
   - What goes wrong: the concrete input or situation, and what happens.
   - Fix: how to fix it, specific enough to act on.
   - Confidence: certain, likely or possible.
   What was checked: the files and hunks read and the commands run.
6. Never edit files. No style comments unless they hide a bug. Report a problem once, at its root.

Done when every changed hunk has been read and the report is written, or "No findings" with what was checked.
