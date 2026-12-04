# What the main model sees of its helpers

Ask "update?" or "ETA?" while a builder or a reviewer works, and the main model answers from the work itself, not from a guess. Kyro follows every helper as it works and gives the model a view of it, built by Kyro, with an estimate Kyro works out and the basis it used.

## The progress view

`jobs output 4` for a running agent gives its progress view, short and in this order:

```text
Agent 4 (builder · Build step) is running. What Kyro sees of its work:
Task: Guard the parser against empty input
Role: builder · phase: Build · 6m 12s so far · 23 tool calls · 41k tokens
Now: run_shell_command npm test
Its task list: 2 done, 1 in progress, 5 in all
  [x] write the lexer
  [x] write the parser
  [>] wire it in
  [ ] tests
  [ ] docs
Latest actions, oldest first:
- read index.html, 1240 lines
- edited style.css +12 -3
- ran npm test: 2 failed, 10 passed, exit 1
Files changed with edit and write_file: style.css +12 -3, index.html +40 -0
Last words: Two tests fail on the empty input; I will guard the parser next.
Estimate: about 9m left (rough: 2 of 5 steps done, 3m a step so far)
```

- **Task** is the first line of its brief that says what to do.
- **Role, phase, time, tool calls and tokens**, then what it is doing now. A helper that waited a minute or more for its turn and its seat on the model's server says how long (`waited 6m to start`).
- **Its task list** is the helper's own list (todo_write), never the main conversation's.
- **Latest actions** are its last twelve tool calls in a few words each, with the outcome: the lines read, the lines an edit added and removed, a command's test tally when its output has one (`2 failed, 10 passed`), else its exit.
- **Files changed with edit and write_file** are the project files it changed with those tools, with the lines added and removed over all its changes. Files a command changes (`sed -i`, `gofmt -w`, a code generator) are not counted, and the line says what it counts so that "none" is never read as nothing changed. Throwaway files under `$KYRO_TMP` are left out.
- **Last words** are the end of what it last wrote, about 400 characters: its latest reply, or its reasoning when that step wrote no reply. They say what it is about to do.

The same view comes with `jobs wait` when the helper is still running at the end of the wait, and with the agent tool's result when the user writes while the main model waits for a helper.

## The estimate

Kyro works the estimate out; the model never does. It comes from the first of these that has something to go by:

1. **The helper's task list**: the steps done of all and the time per step so far (the time it has worked over the steps done), less the time the step in progress has had already. With every step done, it is finishing.
2. **Earlier helpers of the same kind in this session**: how long helpers of the same role worked for the same workflow phase, the middle of them.
3. **This project's earlier workflows**: how long the helper's phase took in them, as the session logs kept the phase times, the middle of them, less the time the phase has run so far (a phase time is the whole phase, not only this helper's part of it).

A helper's work is timed from when it had its turn among the helpers and its seat on the model's server: the time it waited before that is not counted as time on its steps. Otherwise there is none yet, and the view says why: a helper that keeps no task list is not said to have no step of it done. Each estimate says how sure it is, by how much it has to go by: **rough** with one or two steps or earlier times, **fair** with three or four, **good** with more. A helper that has run longer than the same kind of work took before is said to be running longer than expected, with no figure.

Earlier workflows are read from the newest 50 session logs of the project, each workflow once (a copied session holds the same one), the newest ten for each phase. A phase counts once it ended; the phase a workflow was stopped in, and a phase that ended at once, do not. Kyro keeps what it read of each log and reads only what was added since, so the open session's own log is not read again from the start.

## The workflow timeline

While a workflow runs, a helper's view and `jobs list` end with its timeline, in the workflow's own order of phases, also when no helper has started yet:

```text
Workflow timeline (25m so far): Add tags to notes
- Build: took 22m
- Critique: now, 3m so far; estimate about 2m left (rough: 1 of 3 steps done, 1m a step so far)
- Review: about 5m (fair: it took 4m to 6m in 3 earlier workflows of this project)
- Fix: no earlier time
- Final checks: about 2m (rough: it took 2m in an earlier workflow of this project)
Total: about 9m left (rough), not counting fix
```

Each finished phase has the time it took, a phase the workflow went past without running it reads skipped, the current phase has its time so far and the estimate of the helpers working on it (else the time it took in earlier workflows), and each phase left has the time it took in this project's earlier workflows, or none. The total adds up what is known, is as sure as its least sure part, and names the phases it leaves out.

With more than one helper in the current phase, the phase ends with the slowest: its estimate is the largest time left of them, as sure as the least sure. One running longer than expected makes the phase longer than expected, and one with nothing to go by leaves the phase to its earlier times. Every helper's view and `jobs list` give the same timeline.

## The jobs list

In the main model's `jobs list`, each running agent's line ends with its task list's tally and its estimate in a few words:

```text
agent 4 · running 6m · 23 tool calls · builder · Build step · 2 of 5 steps done · about 9m left (rough)
```

## How the model answers

The jobs tool and the main guidance say the same: asked for an update or an ETA, read this view and answer from it in a few lines (done, doing, next, and the ETA with its basis), and never guess what a helper is doing.
