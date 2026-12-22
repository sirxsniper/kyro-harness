# Calls side by side

A reply often holds several calls that only look: two screenshots, one at desktop width and one at phone width, three pages to fetch, or a few files to read and search. Kyro runs such calls at the same time, so the step takes as long as the slowest call rather than all of them added up.

## Which calls

Calls next to each other in one reply run side by side, at most four at once, when each of them:

- only looks: `read_file`, `glob`, `grep_search`, `repo_map`, `lsp`, `web_search`, `web_fetch`, `screenshot`, `session_search`, `mcp_search` or `skill`;
- runs without asking you: the permission mode and your rules allow it as it is. A read of a secret file, or a fetch in Ask mode, is asked about first and runs on its own.

Any other call ends the group and runs in order, as before: a write or an edit, a command, a question (`ask_user`), a decision (`approve_plan`, `workflow`, `verify`, `try_checks`) or an agent. The calls after it can form a new group.

```text
read_file  ┐
grep_search├ side by side
read_file  ┘
edit         on its own, after them
glob       ┐
web_fetch  ┘ side by side, after the edit
```

## What stays the same

- **Order.** Results go back to the model in the order the calls were made, which Qwen's chat template relies on.
- **The screen.** The tool rows appear in call order, each when its call ends, and the working line names the first call still running, as if they ran one after another.
- **Checks.** Each call's checks are made before any of the group runs, in order, and a call that a check or a hook refuses gets its refusal, in its place.
- **A question in the reply.** When the reply asks you something in its text, the calls that only look still run, side by side too, and every other call in that step waits for your approval (in Bypass it runs unasked, as every tool prompt is skipped there).
- **Esc.** Esc stops every call of the group that is running; those that have not started yet are not run, and the model is told so.

Several `agent` calls in one reply still run side by side up to the subagent limit, and builders one after another.
