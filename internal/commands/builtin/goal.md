---
description: Work until a goal is met, the success criteria agreed first
usage: [what must be true when done] · status · pause · resume · clear · empty: Kyro asks, or shows the goal
---
Goal: $ARGUMENTS

1. Find out exactly what the user wants. If nothing was given above, ask: "What should be true when this is done?" (ask_user, no options). Read the code the goal touches.
2. Turn the goal into success criteria a command can check: tests that must pass, output to match, numbers to reach (timings, sizes, counts), behaviour to see in a screenshot. Make each one exact; "works well" is not a criterion. Each criterion is one command that exits 0 only when it holds, with a few plain words on what it proves. Where no short command can show it, name a script, sh .kyro/checks/<name>.sh, for the builder to write first.
3. Agree the criteria with the user: call workflow with action agree, the goal in one or two sentences and the criteria. Kyro shows them to the user and records their answer itself. If they want changes, change the criteria as they say and call agree again, until they agree. Do not ask about the criteria with ask_user.
4. Plan the work: workflow action start with only the goal (no plan_file, no checks) gives you the steps of /plan. Follow them, with the criteria under the plan's ## Checks, and call approve_plan with `then` set to workflow. Then do what its result says; to build it with a workflow, start it with plan_file and the goal: Kyro adds the agreed criteria to its checks and runs them on every verify, so none can be left out.
5. Work through the phases as the workflow tells you, through to the final checks (built now: run verify after each change). Kyro shows which criteria pass after every verify, so do not list them again; say in a line what you do next.
6. No shortcuts. Never weaken, skip, delete or rewrite a test or a check to make it pass; never hard-code what a check looks for or special-case a test; never switch off a lint, a type check or a warning; never report a criterion as met unless its check passed. Fix the cause, not the symptom.
7. Kyro keeps the goal going: when a turn ends before the goal is met, it starts the next one itself. Ask the user only with ask_user, and only what they alone can decide. If something outside your reach blocks the goal (access you lack, a service that is down, a decision only the user can make that ask_user cannot settle), call workflow with action blocked, the reason and what you tried, then end your turn with what blocks it and what the user can do.

Done when Kyro has marked the goal met (the final checks passed after the last change), or when it is blocked and you have said why.
