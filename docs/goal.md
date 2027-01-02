# /goal

`/goal` works until something you agree on is true. You say what should be true when it is done; Kyro turns that into exact success criteria, each a command that exits 0 only when it holds, and asks you to agree them before any work starts. Then it plans the work with the criteria as its checks and keeps going, turn after turn, until every criterion passes in the final checks after the last change. What the model says about its work never ends a goal: the commands Kyro runs do.

```text
/goal go test ./... passes and notes list --tag shows only the notes with that tag
```

## How it goes

1. **What should be true.** With nothing after `/goal`, Kyro asks. It reads the code the goal touches.
2. **The criteria.** Each is a command and what it proves, at most 12. A check longer than a short command is a script under `.kyro/checks/` that the builder writes first. Kyro shows them to you; **Yes, these are right** records them, **Change them** says what to change, and you are asked again. Esc leaves them unagreed: your next message carries on agreeing them. They are asked in every mode, Bypass included ([permissions.md](permissions.md)).
3. **The plan.** The work is planned as `/plan` plans it, with the criteria under the plan's checks, and you approve it: build it with a workflow, build it now, or keep it for later (which pauses the goal). With `-p`, where no one can be asked, a plan is never kept for later under a goal: it is built with a workflow.
4. **The work.** A workflow builds it (build, critique, review, fix, final checks; see [workflow.md](workflow.md)). Every verify runs the criteria, whether the plan lists them or not (a plan approved again keeps them too), and a check script stays as agreed: changing a check needs your approval, in every mode (with `-p`, where no one can be asked, checks are only added, which makes them stricter), and the change carries over to the criteria. The goal's workflow is the one started while it is active; one started while it is paused is other work, and its end does not end the goal.
5. **Turn after turn.** When a turn ends before the goal is met, Kyro starts the next one itself, telling the model which criteria pass, which fail and which have not run since the last change. While an agent of the goal is at work, Kyro waits for its report instead. A turn whose reply ends on a question to you waits for your answer, in every mode: the goal stays active, and your next message carries it on. The step limit of a turn, three cut replies and checks that still fail after three tries do not end a goal: Kyro carries on.

The goal ends when:

- **met**: every criterion passed after the last change, and its workflow, when it has one, reached done (which needs the final checks to pass after the last change);
- **not met**: its workflow's final checks failed, which stops the workflow as checks failed (there is no fix after the final checks);
- **stopped**: you stopped its workflow;
- **blocked**: something outside the model's reach blocks it (access it lacks, a service that is down, a decision only you can make). The model marks it blocked with the reason and what it tried; `/goal resume` tries again once that is fixed.

When the work is a big build, setup or fix, the goal's plan gets a locked checklist too, and the goal is met only when its criteria pass **and** every must item of the list is proven. A blocked item blocks the goal; open items go on in its automatic turns. See [the locked checklist](checklist.md).

## Commands

| Command | What it does |
| --- | --- |
| `/goal <what must be true>` | Sets a goal. With one active, paused or blocked, Kyro asks before it replaces it, in every mode; one whose criteria are still being agreed is replaced without a question. At most 4,000 characters: put the detail in a file and name it. Refused while a workflow of other work runs. |
| `/goal`, `/goal status` | The goal, how it stands, each criterion (✓ passed, ✗ failed, ○ not run since the last change), its workflow and the tokens it used. Once a goal has ended, `/goal` alone asks what should be true, as with none set; `/goal status` still shows the one that ended. |
| `/goal pause` | Holds it: Kyro starts no more turns for it, and the reports of agents still at work wait for your next message or command. A turn running stops, as Esc does. |
| `/goal resume` | Carries a paused or blocked goal on at once, its automatic turns counted afresh. Refused while a workflow of other work runs. |
| `/goal clear` | Ends it, and stops its workflow; the files stay as they are. `stop`, `off`, `reset`, `none` and `cancel` do the same. |

Only one of these words, alone, is a command: `/goal stop the crash` sets a goal. Status, pause and clear work while Kyro works; Esc pauses the goal. The sidebar's GOAL section and the status bar's chip show it as it goes, and the conversation has a line for each turn Kyro starts and a card when it is met. `/new` ends the goal with the conversation.

## Guards

- **20 automatic turns** at most since you last wrote; then the goal pauses. Each can take up to 200 steps. A message of yours counts them afresh; a turn for an agent's report does not count. `"goal_turns"` in `~/.kyro/settings.json` changes it (`0`: Kyro never starts a turn for a goal itself; each `/goal resume` gives it one turn, which is yours and not counted), and `--goal-turns` for one `-p` run.
- **2 quiet turns**: two automatic turns in a row with no tool call, or ending with the same reply, pause it, and the pause says which (or that they made no progress, when one was each).
- **One fix**, as in every workflow: the final checks only verify, and when they fail the goal is not met.
- **The weekly limit**, a model stopped on the server and a conversation that no longer fits the context pause it at once.

## Retries

After the server's own quick tries, a model server that still fails is tried again after 1, 5 and 15 minutes (each with up to a fifth more), then the goal pauses. Each new try is an automatic turn: with none left, or with `goal_turns` at 0, the goal pauses at once with the failure. A message from you ends a wait early; Esc pauses the goal (Ctrl+C without the screen). Nothing clears the agreed criteria: `/goal resume` carries on once the server is back.

## Reopened sessions

`kyro -c` and `/resume` bring an active, paused or blocked goal back with a notice, its automatic turns counted afresh; one whose criteria were still being agreed comes back as it was, with no notice, and your next message carries on agreeing them. No turn starts by itself: your next message carries it on, or `/goal resume`. A copy of a session open in another Kyro window does not take its goal: the copy says the goal is still set there, and the model is told not to work towards it unless you ask. Once both have closed, `kyro -c` goes back to the session with the goal. A criterion that passed before the last change comes back as not run since, and so does every criterion of a goal whose work was not verified whole (another check failing, or a screenshot due), so the goal is met only after a verify that passes. A compaction keeps the goal and how its criteria stand.

## Without the screen

`kyro -p "/goal …"` runs the whole goal in one run: the criteria are recorded without asking (no one can answer), a plan is built with a workflow, and Kyro waits for the goal's agents and retries the model server within the run. Each turn it starts says so on stderr. No one is asked before a new goal replaces one that is active, paused or blocked: the run replaces it and says so on stderr, and it is refused while a workflow of other work runs. Ctrl+C pauses the goal; `kyro -c -p "/goal resume"` carries it on. With `--rpc`, a `steer` sent while Kyro waits for the goal's agents is answered at once, as a message of yours, and the wait goes on after it.

The run exits with 4 when it worked on the goal (a new goal, a goal it agreed, a message while one is active, or `/goal resume`) and the goal is not met at its end (paused, blocked, not met or stopped), after 3 for the weekly limit and 5 when the model declined to answer, and before 2 for failing checks. `/goal status`, `pause` and `clear` only read or hold the goal, and end with 0. `--output json` adds `"goal"`: its text, status, why, each criterion with `"result"` (`pass`, `fail` or `not_run`), turns, automatic turns (every one Kyro started for it, across each `/goal resume`), tokens and seconds. `--output stream-json` and `--rpc` send a `{"type":"goal", ...}` line at each change.
