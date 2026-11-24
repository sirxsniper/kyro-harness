---
description: Tests, lint, visual check
flow: quick
tools: [verify, screenshot, read_file, glob, grep_search, run_shell_command]
---
Check the current state of the work: $ARGUMENTS

1. Run the verify tool (build, tests, lint, types).
2. If a changed file draws a screen, start the app if needed (run_shell_command with is_background) and take screenshots at 1280×800 and 390×844. Look at them and say what is right and wrong.
3. Report pass or fail per check, with the failing output.

Done when you have reported every check. Do not fix anything unless asked.
