---
description: Fix findings, then verify
flow: tasks
---
Fix these findings: $ARGUMENTS (default: the findings from the last review or critique).

1. Make a task list: one item per finding you will fix. Say which findings you reject and why.
2. For each: read the code, make the smallest correct fix, and add or update a test that fails without it.
3. Run verify. Take a screenshot if a changed file draws a screen.

Done when every accepted finding is fixed and verify passes.
