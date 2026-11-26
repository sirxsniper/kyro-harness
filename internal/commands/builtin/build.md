---
description: Build an approved plan from .kyro/plans/
usage: [plan name] · empty: the latest plan in .kyro/plans/
---
Build: $ARGUMENTS

1. Find the plan: the one named above (a name or a path under .kyro/plans/), or else the most recent file in .kyro/plans/. If there is none, ask the user whether to plan it now (ask_user: "Plan it now", recommended, or "Stop"); to plan it, follow the steps of /plan (understand the project, ask one question at a time, write .kyro/plans/<name>.md, approve_plan), then go on.
2. Read the plan, then the code it names, and check that it is complete and still true:
   - the goal says what will be true when it is done;
   - every decision is made: nothing marked TBD, open or to decide;
   - each change names a file, and the files and code it describes are still as it says;
   - it names the tests to add or update and the commands that prove it works.
3. Ask the user about each gap, one question at a time (ask_user, with options and your recommendation), and write each answer into the plan. Never fill a gap with a guess.
4. Start the workflow: workflow action start with plan_file and checks (the commands under the plan's Checks). Kyro asks the user to approve the plan again only if it changed since they did.
5. Work through the phases as the workflow tells you at each one: build (with its tests, until verify passes), review, critique, fix, final checks, done; a failing final check goes back to fix, at most 3 rounds. Build what the plan says and nothing more; if building shows the plan is wrong, stop and ask the user before going another way.
6. At done, add a ## Result section to the plan file: what was built, the checks that passed, the findings fixed and the ones rejected with why, and anything not done.

Done when the workflow reaches done with every check passing, or when you are blocked and have said exactly why.
