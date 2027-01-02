# Workflows

A workflow builds an approved plan, for big or risky work. Planning comes first, as `/plan` does it: Kyro finds out what it needs, asks you what only you decide, writes the plan and has you approve it. The workflow then takes the plan through five steps, in this order:

1. **Build.** The builder makes the changes the plan lists, with the tests that prove them. The build is finished when verify passes after the last change (the plan's checks, the project's own and the new tests), with a screenshot when a changed file draws a screen.
2. **Critique.** The critic compares the result with the plan and **proposes** changes: the approach, the design, gaps against the plan, quality, and what breaks it. Each proposal has its reason and, where it can, its evidence. The critic changes nothing.
3. **Review.** The reviewer **decides**. It judges every proposal of the critique: confirmed only with evidence (a failing test, an exact trace, a plan item not met), otherwise rejected with a reason. It adds the real defects it finds itself (correctness, regressions), and it runs the plan's locked check scripts and the tests: every check that fails goes on the same list. The review ends with **one confirmed list**; nothing unconfirmed goes on it. It changes nothing.
4. **Fix.** The only fix of the workflow, one pass that applies the confirmed list and nothing else, each item with a test. Kyro reads the list from the reviewer's report itself and gives it to the builder, so a proposal the review rejected never reaches the fix. When nothing is confirmed there is no fix: the workflow goes straight to the final checks, and the panel shows Fix as passed over.
5. **Final checks.** Verify only, never fix. The locked check scripts and the tests run once. A seeded state to picture (data a page shows) is seeded in a copy of the project under `$KYRO_TMP`, never in its own files. When everything passes the workflow is **done**. When anything fails, the workflow stops as **checks failed** and the model shows you exactly what failed: no fix in this phase and no loop. You decide what comes next. A verify stopped before a check failed (Esc) is no failure: the workflow stays in its final checks.

Each step must finish before the next one starts: the critique needs a passing verify after the last change, the workflow waits for the agents a step started, and done needs final checks that passed after the last change. While a workflow runs, files change only in the build and the fix; the critique, the review and the final checks change nothing. Kyro holds them to it: `write_file` and `edit` are refused there, a command that changes project files there is told so with each file named, a critic's or reviewer's such command fails and its report tells the main agent which files, and done compares the files' content with how they were as the final checks began (see [proof.md](proof.md)): a file made and deleted again or put back is no change, nor is the project's data a command changed as the program at work (not data it wrote by name).

With subagents, each step goes to an agent in the background (the builder, the critic, the reviewer), and the main agent stays free for you. Kyro adds the workflow's goal, the plan, its checks and where to see the change to each agent's task, the critique's proposals to the reviewer's, and the confirmed list to the fix's builder. Without subagents (`/agents 0`), the main agent does every step itself and passes the confirmed list when it leaves the review.

For a big build, setup or fix, the plan also carries a locked checklist: Kyro drafts it with the plan, you see it in the plan box, and approving the plan locks it. Its commands that may run without asking join the workflow's checks, so every verify proves them; the rest is checked once the workflow is done. See [the locked checklist](checklist.md).

## The reviewer's confirmed list

The reviewer ends its report with:

```text
## Confirmed
- Name the flag --tag: plan item 2 says --tag, and tags_test.go fails with --tags.

## Rejected
- Rewrite the parser in Rust: out of the plan's scope.
```

A first line such as `None` or `Nothing holds.` under Confirmed means nothing holds, and points listed under an item are part of it. When no reviewer's report has the list (no subagent ran the review), the model gives it as `confirmed` when it leaves the review, `[]` when nothing holds. A check of the workflow that the review saw failing, in the project or a fresh copy of it, goes on the list either way.

## Where you see it

The panel above the input, the sidebar and the work view (Tab) show the five steps in this order, what each is doing and how long it took. Every figure there counts from the workflow's own start: its time, its tokens, its agents and its steps' times. A new workflow starts with a clean agents list; the agents of earlier workflows and turns stay in `/jobs` and in the session log.

## Reopened sessions

`kyro -c` and `/resume` take a running workflow back in the phase it was in. A workflow kept by an earlier Kyro, whose review came before the critique and which had up to three fix rounds, goes on in this order: in its review or its critique it goes on at the critique, which the review now follows; in its fix, with what that review and critique found as its confirmed list; its fix rounds are let go.

## In Bypass

Bypass skips the permission prompts of a workflow's tool calls, its agents' included. The decisions a workflow puts to you (approving its plan, a check that cannot work as written, a question, stopping it) are asked as in Auto; see [permissions.md](permissions.md).

## With -p

No one can be asked in a headless run, so a change of the checks that drops or replaces one is refused, and the model says which check is wrong and why. Checks that only add to those verify runs make them stricter and are taken: a corrected copy of a check script a builder wrote (`greeting-2.sh`) joins the one it corrects. The fix's builder is told so with its task, and when a write to a locked script is refused. The closing summary says the checks were changed without asking: a corrected copy in Kyro's own words (a corrected copy of the script, which still runs as agreed), any other added check with the reason given.

When the fix wrote no test file and no check script, the closing summary is told that nothing Kyro runs proves the confirmed items, and names each; nothing is held back for it.
