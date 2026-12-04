# Permission modes

Kyro has three modes: Shift+Tab cycles them, `/mode` picks one, and `kyro --mode ask|auto|bypass` starts a session in one.

| Mode | What it does |
| --- | --- |
| **Ask** | Reads freely; asks before every edit and any command that can change something. Your decisions are put to you. |
| **Auto** | A free hand; asks before deleting, pushing, stopping and system changes. Your decisions are put to you. |
| **Bypass** | Runs commands, edits and decisions unasked; tells you what it decided. |

Ask or Auto can be saved as the default; Bypass is for one session at a time and is never saved, so a new session never starts without permission prompts.

## In Bypass the main model decides

In Bypass you are not the one who decides: the main model makes, in your place, every decision Kyro would otherwise put to you:

- its own questions (`ask_user` answers it with "decide this yourself from the request, the plan and the code; state your decision and why", and the model gives the question back with its decision and why), and a question it writes in its reply, which waits for no one;
- approving a plan and what comes next (build it with a workflow, build it now, or keep it for later);
- a workflow's checks, and a corrected check script in place of one that tests the wrong thing;
- a goal's success criteria, and a change to them with the checks;
- what only you would decide among a plan review's findings, and anything else a workflow's step would ask you, each given with its decision and why;
- stopping a workflow.

Nothing waits for you. Each decision shows as one line in the conversation, what was decided and why:

```text
Decided in Bypass: approved .kyro/plans/tags.md, workflow next. Why: it is small and its checks prove it.
Decided in Bypass: Plain text or Markdown? Markdown. Why: the notes need headings.
```

Each one also goes to the session log, and `/context` lists the last 20 under **Decided in Bypass**, so you can read them afterwards.

### What is still asked in Bypass

- **What your own message asks for.** "Ask me", "tell me if you have questions", "show me the plan first", "just a plan, do not build": the model is told to honour it, and its questions and the plan box come to you as in Ask. It holds through the turns Kyro starts itself (for work that ended, or a goal) until you write again.
- **Kyro's own files.** A change to `KYRO.md`, to what is under `.kyro/` (but the plans and the check scripts their builds write) or to what is under `~/.kyro/` is asked every time, in every mode.
- **Who to commit as.** Kyro never picks a name and email: in Bypass the commit is left undone, and you are told to set them.

### A decision in Bypass counts in Bypass only

A plan Kyro approved in Bypass is kept as approved by Kyro, not by you. Switch to Ask or Auto and you are asked about it again: a workflow does not start from it, and one already running from it does not go on, until you approve it. Ask and Auto behave as they always have. Headless runs (`-p` and `/bench`) keep their own defaults: no one can be asked there, so a plan is approved and criteria are recorded as they are. With `--rpc` the program answers Kyro's questions, so Bypass there is as on the screen.

## Always

Disasters such as `rm -rf /` or wiping a disk are blocked in every mode (in Bypass, /settings can turn the block off). With git installed, every turn is snapshotted, so `/undo` and `/rewind` work in every mode.
