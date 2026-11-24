---
description: Work until a goal is met
flow: workflow
---
Goal: $ARGUMENTS

1. Turn the goal into checks that prove it: commands that must pass, behaviour to see in a screenshot, numbers to reach. Show them to the user with ask_user if any is unclear.
2. Run it as a workflow (plan, build, verify, review, critique, fix) and keep going round fix and verify until every check passes.
3. After each round, report in one line which checks pass and which do not.
4. If you are blocked (missing access, a decision only the user can make, three fix rounds without progress), stop and say exactly what blocks you.

Done when every check passes, or when you are blocked and have said why.
