---
description: Try to break it
flow: quick
agent: critic
tools: [read_file, glob, grep_search, run_shell_command]
---
Try to break the changes in $TARGET (default: uncommitted changes against HEAD).

1. Read the diff and the code around it.
2. Think like someone who wants it to fail: empty and huge input, wrong types, missing files, slow or failing network, concurrent use, permissions, injection, off-by-one, time zones, unicode.
3. Where you can, prove a problem by running a command or a small test (never edit project files; write throwaway files only under the system temp folder).
4. Report each problem: severity, file:line, the input that breaks it, what happens, and a failing test that would catch it.

Done when you have tried the main ways it could fail and listed what broke, or "Could not break it" with what you tried.
