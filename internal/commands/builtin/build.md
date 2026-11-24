---
description: Run a plan as a workflow
flow: workflow
---
Build this: $ARGUMENTS

Run it as a workflow: plan, build, verify, review, critique, fix, done.
- If no plan is approved yet, start the workflow and plan first (read-only), then advance to build with the plan; the user approves it.
- Build: make the changes in the plan, nothing more. Keep edits small and read each file before changing it.
- Verify: run the verify tool; take a screenshot at 1280 and 390 wide when a changed file draws a screen.
- Review: use the agent tool with role reviewer. Give it the goal, the plan and the list of changed files.
- Critique: use the agent tool with role critic. Give it the same, and ask it to break the change.
- Fix: fix the findings you accept (say which ones you reject and why), then verify again. At most 3 rounds.
- Done: summarise what changed, the checks that passed, and anything not done.

Done when the workflow reaches done with every check passing.
