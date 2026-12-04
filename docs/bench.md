# Eval bench

`kyro bench` runs Kyro on small tasks that a script can check, so a change to Kyro shows up as a number.

```sh
kyro bench list                                # the tasks
kyro bench run --parallel 2                    # every task; results in bench/results/
kyro bench run --tasks go-pages,py-median --model local/qwen3.8-27b
kyro bench report                              # the latest result, compared with the one before
kyro bench run --guides off                    # the same without guidance notes, to compare
scripts/measure.sh                             # start-up, memory and prompt size against the targets
```

Run it from the repository folder. Each task runs headless inside a fresh git copy (in the system temp folder, or `--work` / `KYRO_BENCH_WORK`), in Bypass mode (full) unless its `meta.json` says otherwise, using the model from your settings. A run records pass or fail, steps, tool calls and tool errors, tool calls read from text, arguments that were not valid JSON, how often the project's checks failed and went back to the model, the guidance notes given (and which), whether it ended verified, tokens and time. It writes `bench/results/<time>.json` and a Markdown report beside it, compared with the previous result on the tasks both share, and exits with 1 when that pass rate dropped. Results name the model only, never the server.

To add a task, make a folder `bench/tasks/<name>/`:

| File | What |
| --- | --- |
| `task.md` | the request, sent as the user's message |
| `files/` | the starting project |
| `check.sh` | exit 0 means passed; runs in the project copy after the agent. It gets `$TASK_DIR` (the task folder), `$ANSWER` (a file with the agent's last reply), `$BENCH_BASE` (the starting commit), `$BENCH_VERIFIED`, `$BENCH_CHANGED` and `$BENCH_GATES` |
| `meta.json` | `{"category": "bugfix-go", "max_steps": 30, "timeout_sec": 240, "mode": "full"}` |
| `setup.sh` | optional: makes large files in the copy before the run |
| `hidden/` | optional: tests and files only `check.sh` uses |
| `solution/`, `solution.sh`, `solution-answer.txt` | a reference solution: `go test ./internal/bench` proves `check.sh` fails on the starting files and passes on it |

Keep tasks small, checks strict and the same on every run (no network, no clock).

## Speed and footprint

`scripts/measure.sh` (or `kyro bench speed`) times start-up and the first screen, reads idle memory and counts the tokens of the system prompt and tool definitions. Targets: start-up and first screen under 50 ms, idle memory under 40 MB, tool definitions under 2,000 tokens.

## /bench in the screen

`/bench` measures Kyro on the kind of work you do, one test at a time, while you go on in the conversation. A test is only a prompt: the model gets no instructions of the test's own, and Kyro and the model do everything as they would for you.

- `/bench` opens a picker: the ready-made tests by kind, then yours under **Your tests**, then **Type your own prompt**, which puts `/bench ` in the input for your words.
- `/bench <prompt>` runs those words at once. The same words make the same test, so a second run is compared with the first.
- `/bench rate <1-10> [note]` keeps your own score, and a note, on the last run: see [Your own score](#your-own-score).

The ready-made tests, each only a prompt:

| Kind | Test | It asks for |
| --- | --- | --- |
| Web design | Landing page | a landing page for an AI solutions specialist, every section named, light and dark, fast, accessible |
| Web design | Chef demo | a premium demo site for a private chef, with menus, supper-club dates and a booking form that checks itself |
| Apps | Seating planner | a wedding seating planner with rules, drag and drop, automatic seating, undo, print and 200 guests |
| Apps | Sudoku | a Sudoku game with four levels of unique puzzles, pencil marks, hints that explain, and a solver |
| Games | Sand physics | a falling-sand simulation of eight materials that react to each other, smooth with the screen full |
| Games | Dungeon crawler | an original turn-based roguelike with fresh floors, monsters that behave differently, saves and a boss |
| Homelab | Homelab dashboard | a live dashboard of machines and services from one settings file, with history and alerts |
| Bug fix | Failing tests | on a copy of the project: find why its tests fail and fix it |
| Servers | Server hardening | a script that hardens Debian 12 without ever locking you out, and says how to undo each change |
| Research | Backups compared | Proxmox Backup Server against restic for LXCs on a NAS, with a choice and sources |

Each run gets a fresh folder, `~/.kyro/bench/runs/<date>-<time>-<short name>/`, kept after the run so you can open what it made; it is never the project and never swept as scratch. The bug-fix test runs instead on a copy of the project's files as they are, changed or not, with their modification times (so make or cargo sees in the copy what it sees in the project), without `.git`; links into the project lead into the copy, by whatever path they name it, and a link to a folder that holds the project is left out, so the project is never touched. The run uses the session's model, reasoning level, vision model and context limit, and your own permission rules from `~/.kyro/settings.json` hold as in a session (Ultracode and the filter of a Kyro console stay at the model's defaults, for the run and its judge, so scores compare whatever the conversation uses): a command you deny is blocked, one you set to ask is refused. It runs in Auto, with no one to answer: a question gets the sensible default and an action that needs approval is refused and counted. It runs in the background. The sidebar, `/jobs` and the work view (Tab) show it and its steps live; `/jobs stop bench`, or `s` twice in the work view, stops it. One runs at a time in a Kyro window, and each run has a scratch folder of its own (`$KYRO_TMP`), removed when it ends, so benches in two windows never meet.

When it ends, a card in the conversation gives the outcome (finished, stopped, or failed with the reason), its score, the time (the work, the checks, and the judging apart: "judged in 1m 20s", or "the judge 2.0s" when it gave no judgement), model and tool calls, tokens read and written, questions answered with a default, actions refused for want of approval, tool errors, the files it made (or for the copy, made or changed), the folder, the result of the folder's checks when Kyro finds any (its KYRO.md list, or the tests and build of its files; stopping the run while they run stops them too), how to try what it made, its report, and the difference in time and tokens from the last run of the same test (for a test on a copy of the project, the last on this project), with that run's scores. In a short window the card leaves out the prompt, and while it is the last thing in the conversation one still taller than the window shows from its title, the rest a PgDn away. Every run adds a line to `~/.kyro/bench/history.jsonl`; session logs go to `~/.kyro/bench/logs/`.

### The score

After every run that did its work (a typed prompt too; not one you stopped), a judge with a clean context, part of the same bench job, gets the prompt, the run folder and the run's last reply word for word (the answer itself, for a test that asks a question). It has the reviewer's rules (it changes nothing in the folder, its throwaway files go under its own `$KYRO_TMP`, and it is refused what needs an approval) and the screenshot tool, and it runs on the subagent model as every helper does (the session's model when none is set), at the session's reasoning level. It turns the prompt into a checklist of every requirement it states, one short line each and none invented, and marks each met, partial or missing with one line of evidence: a file and what is in it, a command and what it printed, a screenshot, or what the reply says. It also says whether the work runs: it opens or starts without errors, its page has no script errors, its own tests pass if it has any, and nothing breaks at phone width. For a page Kyro pictures it itself at 1280x800 and 390x844 (the phone picture in a frame 390 wide, since a headless browser window is never narrower than 500 pixels, so the page is laid out at phone width from the start), keeps the pictures in the run folder (`shot-1280x800.png`, `shot-390x844.png`) and tells the judge what its console said; for a server the run wrote, Kyro starts it for the judge and stops it after. A script error Kyro saw, a server that would not start or one of Kyro's checks that failed counts whatever the judge says. An answer Kyro cannot read is asked for once more; after that the card says the run was not judged, and why.

Kyro does the sums, out of 100:

- **Requirements, 60:** 60 x (met + partial / 2) / all of them.
- **Works, 25:** 25, less 25 for a crash or a start that fails, 10 for script errors, 10 for failing tests and 5 for a broken phone layout, at least 0.
- **Efficiency, 15:** on a first run, 15 with no refused actions and no tool errors, less 2 for each refused action and 1 for each tool error, at least 0. On later runs of the same test (the same words, on the same start) it is also scaled by time and tokens against the fastest time and the fewest tokens of the earlier runs that finished: that figure x (best time / this time + fewest tokens / these tokens) / 2, neither part above 1. When that takes points off, the report says how far it was scaled and names the fastest earlier time and the fewest earlier tokens.

The card says it in a line, `Score 82 · requirements 13 of 16 · works · efficiency 11 of 15`, and the history keeps the checklist, the score and its parts.

### Trying what it made

With /settings → Open bench results in the browser on (the default; `"bench_open_browser": false` turns it off), what the run made opens for you once it is judged:

- An `index.html` in the folder a build wrote (`dist/`, `build/`, `out/`, `_site/`) opens as it is, and one at the top of the run folder does when neither a `package.json` script nor a server the run wrote serves it.
- A project with a `start`, `dev` or `preview` script in its `package.json` (run with the package manager its lock file names), or a server it wrote (`node server.js`, `python3 app.py`, `go run .`), is started by Kyro as a job in `/jobs`, and its address opens once it answers; the report then links to it and the history keeps it. Its address is the first one it prints, or else the port its code names (as in `listen(3000)` or `--port` with `default=8137`); when another program already listens at that port, only the address it prints counts, so another program's answer is never taken for its own, and one that ends within a second of an answer did not give it. Python writes what it prints at once in these jobs, so its address reaches the job's output. Until then, or when it does not answer, the report says the command to start it. `/jobs stop <number>` stops it, as do the next bench and quitting Kyro.
- Anything else, a script or a command-line tool, opens the folder in the file manager, and the card says the command to run it.

Then `report.html` in the run folder opens in a second tab: the score and its parts, the checklist with its evidence, the pictures, the time, tokens and calls, the questions answered with a default, the refused actions and the errors, the run's last reply, the earlier runs of the test, your own score when there is one, and a link to open the result. It is one file with its style inside, the pictures beside it, in Kyro's colours, light or dark as your system is, and it reads on a phone. A run that made a `report.html` of its own keeps it, and Kyro's is `bench-report.html`.

Kyro opens them with the system's own opener, each given the path or address as one argument and never through a shell: `xdg-open` on Linux, `open` on macOS, and the shell's handler for files and addresses (`rundll32 url.dll,FileProtocolHandler`) on Windows. Over SSH (`SSH_CONNECTION` set), or on Linux with no `DISPLAY` or `WAYLAND_DISPLAY`, nothing opens and the card shows where they are.

### Your own score

`/bench rate 7 clean design, slow to load` keeps your score, 1 to 10, and the note on the last run that ended in this window (else the latest in the history): its line in the history is updated and its `report.html` written again. Its card, and later runs set against it, show both scores: `Kyro 82 · you 7/10`. `/bench rate` alone, or followed by anything but a whole number from 1 to 10, says how to use it; a prompt of your own that starts with rate runs from a test file (see [Your own tests](#your-own-tests)).

### Your own tests

Your own tests are Markdown files in the project's `.kyro/bench/` or in `~/.kyro/bench/`. The front matter is optional; the body is the prompt:

```markdown
---
name: API health
category: Ops
start: project
---
Check every endpoint of the notes API answers, and list the slow ones.
```

`name` defaults to the file's name and `category` shows beside the prompt in the picker. `start: project` runs the test on a copy of the project, as the bug-fix test does; without it the run starts in an empty folder.

