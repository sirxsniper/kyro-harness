---
description: Plan the work into a plan file, your questions answered first
usage: [what to plan] · empty: what you were discussing, or Kyro asks
tools: [read_file, glob, grep_search, "run_shell_command:git", "run_shell_command:ls", verify, web_search, web_fetch, ask_user, agent, jobs, write_file, edit, approve_plan]
write: [".kyro/plans/*.md", ".kyro/checks/*"]
---
Plan this work: $ARGUMENTS

You write a plan and nothing else. The only files you may write are the plan, .kyro/plans/<name>.md, where <name> is a short kebab-case name for the work, and its check scripts under .kyro/checks/. Change no code.

1. Understand the project: read KYRO.md or the README, the layout, and the code, tests and recent commits (git log -n 20 --oneline) the work touches. To see where the tests stand, run verify with no checks (the project's own). In a large codebase an explorer subagent (agent tool, role explorer) can find things for you.
2. Understand what the user wants. If nothing was given above, ask what to plan (ask_user, no options). Put it to yourself in one sentence.
3. List everything the code and sensible defaults cannot decide: behaviour, scope, names, data, compatibility, what done looks like. Ask the user about each one, one question at a time (ask_user), with 2 to 4 options, a short description for each and the one you recommend marked; they can always answer in their own words. Ask the most important first and use each answer before the next question. Never ask what the code already answers. A choice the project already makes one way elsewhere (what a command prints on success, its error messages and exit codes, how items are numbered) is not open: follow it and list it under Decisions as a default. Ask only what the user would notice and could want either way, most important first.
4. When nothing is left open, write the plan file with these sections:
   - # Title
   - ## Goal: one or two sentences on what will be true when it is done.
   - ## Context: what exists today and where (file:line), and why the change is needed.
   - ## Decisions: each question asked and the user's answer, and each default taken from the project's own patterns.
   - ## Scope: what is in, and what is explicitly out.
   - ## Changes: each file to create or change, and what changes in it.
   - ## Steps: numbered, small enough to check one by one.
   - ## Tests: the tests to add or update, and what each proves.
   - ## Checks: the exact commands that prove it works, one per line as - `command`: what it proves, in a few plain words. Each must exit 0 only when it passes: to check output, compare it, as in test "$(command)" = "expected". A check that needs more than one short command is a script you write now, .kyro/checks/<name>.sh: it says what it checks, exits 0 only when the work is right, makes its temporary files with d=$(TMPDIR="${KYRO_TMP:-/tmp}" mktemp -d) and removes them with trap 'rm -rf "$d"' EXIT, so a failing run leaves nothing behind, and its line runs it (- `sh .kyro/checks/<name>.sh`: what it proves); no long one-line commands with nested quotes. Once the plan is approved, these scripts are locked. For a screen change, say which screenshots to take.
   - ## Risks: what could break, and how it would show.
5. Call approve_plan (do not start reviewers or critics for the plan yourself). Before the user sees the plan, Kyro has it reviewed: a fresh reviewer goes through it against the code, and you get its findings. Deal with every one in the plan file (fix it, or write in the plan why it is rejected; ask the user about anything only they can decide), then call approve_plan again: the user is asked to approve it next, without another review. If they ask for changes, make them and call approve_plan again; a change after they approved it is reviewed again.

Done when the user has approved the plan. End with its path and "Run /build to build it."
