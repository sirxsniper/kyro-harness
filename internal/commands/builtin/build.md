---
description: Build a plan from .kyro/plans/ with a workflow: build, critique, review, fix, final checks
usage: [plan name] · empty: the latest plan in .kyro/plans/
---
Build: $ARGUMENTS

1. Find the plan: the one named above (a name or a path under .kyro/plans/), or else the most recent file in .kyro/plans/. If there is none, ask the user whether to plan it now (ask_user: "Plan it now", recommended, or "Stop"); to plan it, call workflow action start with only the goal (no plan_file, no checks): Kyro gives you the steps of /plan. Follow them; approve_plan's result says what comes next, and once it has you start the workflow, go on at step 5.
2. Read the plan, then the code it names, and check that it is complete and still true:
   - the goal says what will be true when it is done;
   - every decision is made: nothing marked TBD, open or to decide;
   - each change names a file, and the files and code it describes are still as it says;
   - it names the tests to add or update and the commands that prove it works.
3. Ask the user about each gap, one question at a time (ask_user, with options and your recommendation), and write each answer into the plan. Never fill a gap with a guess.
4. Call approve_plan with plan_file and `then` set to workflow; it says so when the user already approved the plan as it is. Then do what its result says: to build it with a workflow, workflow action start with plan_file.
5. Work through the phases as the workflow tells you at each one: build (with its tests, until verify passes), critique (proposals), review (one confirmed list), fix (only the confirmed list; none when nothing is confirmed), final checks, done; a failing final check stops the workflow as checks failed, with no fix after it. Build what the plan says and nothing more; if building shows the plan is wrong, stop and ask the user before going another way.
6. At done, add a ## Result section to the plan file: what was built, the checks that passed, the confirmed items fixed and the proposals rejected with why, and anything not done.

Done when the workflow reaches done with every check passing, or when you are blocked and have said exactly why.
