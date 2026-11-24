---
description: Plan first, no edits
flow: workflow
tools: [read_file, glob, grep_search, "run_shell_command:git", "run_shell_command:ls", web_search, web_fetch, ask_user, workflow, agent]
---
Plan this work: $ARGUMENTS

1. Start a workflow with the goal above (workflow action start).
2. Read only what you need: the files involved, how they are called, the tests that cover them. Make no edits.
3. Ask the user only what you cannot decide from the code or a sensible default (ask_user, one question at a time).
4. Write the plan:
   - Goal: one sentence on what will be true when it is done.
   - Files: each file to change or create, and what changes in it.
   - Steps: numbered, small enough to check one by one.
   - Risks: what could break and how you will know.
   - Checks: the commands and screenshots that will prove it works.
5. Advance the workflow to build with the plan as the result. The user approves it there.

Done when the plan is approved or the user asks for changes.
