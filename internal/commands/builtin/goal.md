---
description: Work until a goal is met, the success criteria agreed first
usage: [what must be true when done] · empty: Kyro asks
---
Goal: $ARGUMENTS

1. Find out exactly what the user wants. If nothing was given above, ask: "What should be true when this is done?" (ask_user, no options). Read the code the goal touches.
2. Turn the goal into success criteria a command can check: tests that must pass, output to match, numbers to reach (timings, sizes, counts), behaviour to see in a screenshot. Make each one exact; "works well" is not a criterion.
3. Show the criteria to the user with ask_user: list them in the question, with one option, "Yes, these are right" (recommended), and other set to "Change them" so the user can say what to change. Change them as the user says and ask again until they agree.
4. Start the workflow with the goal and checks: the commands for the criteria. Kyro runs them on every verify, so none can be left out.
5. Work through the phases as the workflow tells you, through to the final test. After every verify, say in one line which criteria pass and which do not.
6. No shortcuts. Never weaken, skip, delete or rewrite a test or a check to make it pass; never hard-code what a check looks for or special-case a test; never switch off a lint, a type check or a warning; never report a criterion as met unless its check passed. Fix the cause, not the symptom.
7. If you are blocked (missing access, a decision only the user can make, three fix rounds without progress), stop and say exactly what blocks you and what you tried.

Done when every criterion passes, or when you are blocked and have said why.
