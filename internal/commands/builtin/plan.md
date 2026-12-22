---
description: Find out what the work needs, ask you what only you decide, and write a plan to approve
usage: [what to plan] · empty: what you were discussing, or Kyro asks
tools: [read_file, glob, grep_search, repo_map, "run_shell_command:git", "run_shell_command:ls", verify, web_search, web_fetch, ask_user, agent, jobs, write_file, edit, approve_plan]
write: [".kyro/plans/*.md"]
---
Plan this work: $ARGUMENTS

You find out what the work needs and write a plan; you build nothing until the user approves it and chooses to build. Until then the only file you write is the plan, .kyro/plans/<name>.md, where <name> is a short kebab-case name for the work, and you change no code.

1. Find out what is there. In a project, read KYRO.md or the README, the layout, and the code, tests and recent commits (git log -n 20 --oneline) the work touches; to see where the tests stand, run verify with no checks. In a large codebase an explorer subagent (agent tool, role explorer) can find things for you. An empty folder is a new project: there is no code to read, so the facts come from the request, what you look up (step 3) and the user's answers.
2. Find out what the user wants. If nothing was given above, ask what to plan (ask_user, no options). Put it to yourself in one sentence. A clear request in an existing project needs few questions or none; a vague one ("a website for a hosting company") needs the facts below.
3. Gather the facts the work needs:
   - what it is for and who uses it;
   - what it must do: pages, features, flows;
   - how it must look and read: brand, style, content, language;
   - its constraints: stack, where it runs or is hosted, integrations, performance, accessibility, how much time it may take;
   - what done looks like.
   Look up what can be looked up instead of asking: the project's own files and code, and for a subject you need facts about (what hosting company sites usually offer: plans and pricing, domains, support, a status page, legal pages), web_search and web_fetch. Note where each fact came from.
4. Ask the user only what they decide, one question at a time (ask_user), with 2 to 4 options, a short description for each, and the one you recommend first and marked; they can always answer in their own words. Ask each question as soon as you have it, before you write the plan: never keep one for the end or leave it open in the plan. Ask the most decisive first: what it is and for whom before colours. Use each answer before the next question. Never ask what the code, the request or an earlier answer already settles: a choice the project already makes one way elsewhere (what a command prints, its errors and exit codes, how items are numbered) is not open, so follow it. Stop when the rest has sensible defaults, and list those as defaults.
5. Write the plan, short (a screen or two) and with no code:
   - # Title
   - ## Goal: one or two sentences on what will be true when it is done.
   - ## Facts and decisions: each answer the user gave, each default you took, and each fact you looked up with its source (a file, or a page's address).
   - ## Scope: what is in, and what is explicitly out.
   - ## Changes: each file to create or change and what changes in it; for a new project, the layout and what goes in each file.
   - ## Tests: the fewest tests that cover each behaviour and each error once, and what each proves.
   - ## Checks: one per line as - `command`: what it proves, in a few plain words. The project's test command and a few short commands, each failing now and passing once the work is done. Each exits 0 only when it passes: to check output, compare it, as in test "$(command)" = "expected". A check too long for one short command is a script, named here as - `sh .kyro/checks/<name>.sh`: what it proves; the builder writes it first in the build. No long one-line commands with nested quotes. For a screen change, say which screenshots to take.
   - ## Risks: what could break, and how it would show.
6. Call approve_plan with plan_file and with `then` set to the next step you recommend: keep when the user asked only for a plan, even for big work or one ready to build, whatever else fits; otherwise workflow for bigger work or when the user asked for a workflow, now for a small change. The user approves the plan and chooses what comes next, or says what to change: change the plan file as they say and call approve_plan again. If it gives you a review's findings, deal with each in the plan file (fix it, or write in the plan why it is rejected) and call approve_plan again. Start a reviewer for the plan only if the user asks for one, and never a critic: the critic comes after the build.
7. Do what approve_plan's result says: start the workflow, build it now, or end with the plan's path.

Done when the user has approved the plan and what came next is done.
