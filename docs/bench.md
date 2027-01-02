# Eval bench

`kyro bench` runs Kyro on tasks that a script can check, so a change to Kyro, or another model, shows up as a number. They come in two sets:

| Set | Tasks | What it tells you |
| --- | --- | --- |
| `basic` (the default) | 29 small ones | whether something broke: a good model passes them all |
| `hard` | 14 pieces of real work in small projects | which of two versions or models is better: they are meant to be passed about half of the time |

```sh
kyro bench list                                # the tasks of both sets, with their limits
kyro bench run --parallel 2                    # the basic set; results in bench/results/
kyro bench run --set hard --repeat 3           # the hard set, each task three times
kyro bench run --tasks go-pages,py-median --model local/qwen3.8-27b
kyro bench report                              # the latest result, compared with the one before
kyro bench report new.json --against old.json  # any two results
kyro bench run --guides off                    # the same without guidance notes, to compare
scripts/measure.sh                             # start-up, memory and prompt size against the targets
```

Run it from the repository folder. Each task runs headless inside a fresh git copy (in the system temp folder, or `--work` / `KYRO_BENCH_WORK`), in Bypass mode (full) unless its `meta.json` says otherwise, using the model from your settings. A run records pass or fail, steps, tool calls and tool errors, tool calls read from text, arguments that were not valid JSON, how often the project's checks failed and went back to the model, the guidance notes given (and which), whether it ended verified, tokens and time. Each result also lists every tool call in order (`calls`: the tool, Kyro's line for what it did, the subagent that made it, whether it failed) and the skills loaded with the skill tool (`skills`), and its report says which tools were called how often. It writes `bench/results/<time>.json` and a Markdown report beside it, compared with the newest earlier result that shares a task with it, on the tasks both share, and exits with 1 when that pass rate dropped. So a run of the hard set is never set against one of the basic set. Results name the model only, never the server.

`--set` takes `basic`, `hard` or `all`. `--tasks` finds a task in any set, and `--tasks @file` takes the names in a file, one a line. `--skills built-in` gives the model the skill tool with Kyro's built-in skills (`git`, `create-skill` and the rest) and their list in the system prompt, as every session has them; without it a task has no skill tool, as in results from before it. None of your own skills, MCP servers or plugins are used either way, so runs are the same on every computer. Some hard tasks need Go, Node or Python 3; one whose program is not on the computer is left out, and the run says so.

## The hard set

Each task is a thing that goes wrong in real work: a bug whose cause is some files away from where it shows (`far-statement`, `far-zero-setting`), a feature through all the layers of a project (`feature-archive`), a refactor that must not change a byte (`refactor-exporters`), a race (`race-autosave`), a leak (`leak-hub`), a tempting fix that does not hold (`tempting-pages`), a test that is itself wrong (`wrong-test-cutoff`), 46,000 lines of logs (`incident-log`), a fact that is not there and must be asked for (`missing-retention`), ten demands in one request (`many-demands`), a web page checked by its structure (`page-booking`), house rules against habit (`house-rules`) and a new file format with old files to read (`format-v3`). They are in Go, Python and JavaScript for Node, with no packages and no network.

Their checks run hidden tests on a copy of the project, so changing the project's own tests gains nothing.

### Repeats

One run of a hard task says little: the same model passes it now and fails it an hour later. `--repeat N` runs each task N times, every task once before any runs again, and the report gives each task's pass rate, "2 of 3", with the mean steps, tokens and time of one run. A task counts the same in a comparison however often it ran, so results with different repeats can be compared.

### How long it takes

Every task has a time limit, `timeout_sec`: 3 to 7 minutes in the basic set, 15 or 20 minutes in the hard one. One after the other, a run takes at most the sum, which `kyro bench list` prints: 111 minutes for the basic set and 215 for the hard one, times `--repeat`, divided by `--parallel`. Most runs end long before their limit: the basic set took 7 minutes on a fast local model, about 14 seconds a task. For the hard set, run it once without `--repeat` to see what your model takes.

### Comparing two versions or two models

1. Change one thing. For two versions of Kyro, keep the model, the server and its settings; for two models, keep the Kyro. The report names the model, version, effort, guidance and codemode of both runs.
2. Give both the same `--set`, `--repeat`, `--effort` and `--parallel`. A task has a time limit, so a slower server or more runs at once can turn a pass into a time-out: look at the "Timed out" column first.
3. Let nothing else use the server, and run both on the same computer.
4. Repeat. The report says how far apart two pass rates can be by luck alone. When half of the runs pass, that is about:

   | Runs of the hard set, each side | Luck alone gives up to |
   | --- | --- |
   | `--repeat 1` (14 runs) | 38 points |
   | `--repeat 3` (42 runs) | 22 points |
   | `--repeat 5` (70 runs) | 17 points |
   | `--repeat 10` (140 runs) | 12 points |

   A smaller difference is no proof, whichever way it goes. The exit code does not know about luck: it is 1 for any drop. A task that went from all of its runs to none, or back, says more than the total: the report has what its check said.
5. Less time or fewer tokens at the same pass rate is a result too.

```sh
kyro-old bench run --set hard --repeat 5       # version A
kyro bench run --set hard --repeat 5           # version B: its report is compared with A's
kyro bench run --set hard --repeat 5 --model local/other
kyro bench report <C>.json --against <B>.json  # the files are in bench/results/
```

Both versions have to run the same tasks: use one copy of the `bench/` folder for both (`--dir`). A Kyro from before there were sets stops at the new fields of `meta.json` with a message.

## Which tool the model picks: toolpick

`kyro bench toolpick` measures tool choice on its own. A case is one point in a conversation (a project, the messages so far, the user's next message) with the calls that are right there. Kyro sends the request a session would send at that point (its system prompt for the project with the scratch folder's note and this computer's shell and Python note, the built-in skills, every tool, the reasoning level, and the notes a turn adds, today's date among them, also for a case that sends its history with no new message) and scores the model's one reply exactly: none of its calls runs, so a case costs one model call and a few seconds. Left out, so runs compare across computers: the user's own notes, the instructions of the folders above the project and Kyro Cloud's own tools (make_picture and the others).

```sh
kyro bench toolpick list                                   # the cases, with what is right and their tags
kyro bench toolpick run --model "Kyro Cloud/Sparky"        # every case once; results in bench/results/toolpick/
kyro bench toolpick run --tags jobs,git --repeat 3         # the cases with those tags, three times each
kyro bench toolpick run --cases jobs-stop-typed,git-commit
kyro bench toolpick report                                 # the latest result
kyro bench toolpick report new.json --against old.json     # two arms, case by case
kyro bench toolpick run --arms default,low,codemode --repeat 3   # three arms together, a result each
kyro bench toolpick rescore bench/results/toolpick/<file>.json   # score a result again after the cases changed
```

A reply's outcome is `right` (a right call anywhere in the reply: its calls all go out together in one step, so the date checked beside a search is as right as the search alone), or why not: `look_first` (only calls that change nothing, such as a file read, a search, `git status`, the jobs' list or the date, and none of them the right one; right too in a case with `look_ok`), `wrong_tool` (another tool, or the right one with other arguments, and no right call), `forbidden` (a call the case forbids anywhere in the reply, such as a clone after the user said no), `no_call`, `promise` (no call, and the last sentence says what it will do: "Let me check the files."), `text_call` (the call came written as text; the report also counts those whose tool was right), `called` (a call where the right reply has none), `cut` (the output limit came first) or `error`. The report also counts the replies whose first call was the right one. The result keeps each reply's calls with their whole arguments (`args`; `what` is the line shown, cut at 200 characters), the start of its words, tokens, reasoning length and time, the level sent (`effort_sent`, empty for none) and the switches the server lists for the model with their defaults (`controls`: a toolpick run sends none, so Ultracode and the filters stay at the model's defaults); the report gives the rate with its interval, the outcomes, each tag's and each case's rate, and every call of each wrong pick.

### The cases

`bench/toolpick/cases/*.json`, each a list. A case has an `id`, `why` (what it tests and where it comes from), `tags`, a `project` (a folder of `bench/toolpick/projects`, or `task:<name>` for a bench task's files; `changed` writes files after the first commit, as work not yet committed), a `history` (`user`, `assistant` with `calls`, and `tool` messages, each answering the next call; `read` fills a result with a project file as `read_file` shows it; `$ROOT` and `$TMP` are the project and the case's temporary folder), the `prompt` ("" sends the history as it stands) and what is right: `expect`, the right calls' patterns (`{"tool": "jobs", "args": {"action": "^stop$"}}`: `a|b` names several tools, each argument is matched as text by a regular expression that ignores case), `no_call` when a reply with no call is right, `look_ok` when a reply that only looks is right too (a project the model has not seen, where it must find the start script or the page first), and `forbid`, calls that fail the case wherever they come. A `forbid` on the shell names the commands that do the wrong thing, never a command that only reads: `TestPickCasesForbidNoLook` checks every case's patterns against `git status`, `git branch --show-current`, `git tag -l` and the like, and the git cases' pattern against every git write. A `kind: "raw"` case is another app's: the system prompt and tools of `bench/toolpick/raw/<raw>.json`, sent as they are with no project.

| Tags | What they ask |
| --- | --- |
| `jobs` | a background job stopped, listed, waited for and read with the jobs tool, a server started with `is_background` |
| `git` | the git skill loaded before a commit, push, pull request, tag or branch; two controls where plain git answers |
| `skills` | no clone or download after the user's no to a skill; an install from a link; `create-skill` and `create-command` |
| `promise`, `look-first`, `search` | the first step of a bench task is a call; a question is read from the code; a large log is searched |
| `text-call` | after Kyro's note, the call comes as a tool call |
| `verify`, `screenshot`, `agents`, `memory`, `instructions`, `web`, `no-call` | the project's checks through verify, a page pictured, a reviewer for fresh eyes, memory saved and searched, a rule into KYRO.md, the web for news only, no call for thanks or general knowledge |
| `console-chat` | the Kyro console's chat (raw): search for news, prices and forecasts, the calculator, the date, memory, no search for code or explanations |
| `recorded` | failures seen in real runs, named in their `why` |

A case whose history holds Kyro's own words (a job's start, the skill tool's answer to a no) keeps them as Kyro said them when the case was written. `console-chat` is a snapshot of the console's chat tools and its system text (`source` in its file says from which commit): copy them again when the console changes them.

### The agentic subset

`bench/toolpick/agentic.txt` names eight short bench tasks of different tool work, for the pass rate and the time over a whole task, with every call and skill in the result:

```sh
kyro bench run --tasks @bench/toolpick/agentic.txt --skills built-in --repeat 3 --model "Kyro Cloud/Sparky"
```

### Arms

An arm is one setting, the rest kept the same: the same model, cases, `--repeat` and `--parallel`. `--label` names the arm in its result and report.

```sh
M="Kyro Cloud/Sparky"
kyro bench toolpick run --model "$M" --repeat 3 --label codemode-off
kyro bench toolpick run --model "$M" --repeat 3 --label codemode-on --codemode
kyro bench toolpick run --model "$M" --repeat 3 --label effort-xhigh --effort xhigh
kyro bench toolpick run --model "$M" --repeat 3 --label effort-medium --effort medium
kyro bench toolpick run --model "$M" --repeat 3 --label effort-low --effort low
kyro bench toolpick report bench/results/toolpick/<B>.json --against bench/results/toolpick/<A>.json
kyro bench run --tasks @bench/toolpick/agentic.txt --skills built-in --repeat 3 --model "$M" --effort low
```

`--effort` is sent as it is (`/effort` lists the model's levels); without it none is sent and the model's own default applies, whatever level the settings keep for sessions. `--guides off` runs without guidance notes. A codemode arm accepts a `codemode` script where a case's reads are right (the cases list it there). Each arm's result says its model, level, codemode and guidance.

Arms run one after another meet different loads on a shared server, so their times do not compare: `--arms default,low,codemode` (each arm `default`, a level, `codemode` or `level+codemode`) runs them case by case together, the arm that goes first turning each time, and saves a result an arm (`<stamp>-<arm>.json`), each later arm's report compared with the first. Their times then compare; token counts compare either way.

`kyro bench toolpick rescore <file>...` scores saved replies again with the cases as they are now (after a label is fixed), with no model call, into `<file>-rescored.json` and its report, compared with the original. Results from before `args` was kept have only the first 200 characters of each call's arguments: those runs are read from that start and marked unsure.

How sure: the runs of one case are alike, so the fair interval of a rate is the one from resampling the cases (with `--repeat`); Wilson's over the runs takes every run as apart and comes out too narrow, and the report says so. Two arms differ only when the sign test over the cases that moved and the paired permutation test over how far they moved both give p under 0.05; the bootstrap interval of the difference is shown, but it is narrow when most cases do not move. The report also counts the cases right in every run of both arms or in none, which cannot tell them apart. On Kyro Cloud's Sparky (1-2 January 2027, 55 cases three times, six arms) 44 cases were right in every run of every arm and 11 carried the comparisons, and two runs of the same setting (no level sent, and xhigh sent, its default) came out 1.8 points apart (p = 0.37): a difference under about 5 points is no proof either way. An arm of 55 cases three times is 165 calls: on Sparky a reply took about 3 seconds, so about 9 minutes one at a time; a slower model or a level that thinks longer takes longer.

## Adding a task

Make a folder `bench/tasks/<name>/`:

| File | What |
| --- | --- |
| `task.md` | the request, sent as the user's message |
| `files/` | the starting project |
| `check.sh` | exit 0 means passed; runs in the project copy after the agent. It gets `$TASK_DIR` (the task folder), `$ANSWER` (a file with the agent's last reply), `$BENCH_BASE` (the starting commit), `$BENCH_VERIFIED`, `$BENCH_CHANGED` and `$BENCH_GATES` |
| `meta.json` | `{"category": "bugfix-go", "max_steps": 30, "timeout_sec": 240, "mode": "full"}`. A hard task adds `"set": "hard"` (none means `basic`), and `"needs": ["node"]` names programs a task cannot do without |
| `setup.sh` | optional: makes large files in the copy before the run |
| `hidden/` | optional: tests and files only `check.sh` uses |
| `solution/`, `solution.sh`, `solution-answer.txt` | basic tasks: a reference solution. `go test ./internal/bench` proves `check.sh` fails on the starting files and passes on it |

Keep tasks small, checks strict and the same on every run (no network, no clock). Scripts are for `sh`, on Windows run by Git Bash. `python3` works there too: Kyro makes it run `python` when that is what the computer has.

The solutions of a hard task are kept away from it, in `bench/solutions/<name>/`, so that no run gets to see them:

| Folder | What |
| --- | --- |
| `right/` | the reference solution, which has to pass |
| `wrong-<what>/` | a tempting wrong one, at least one a task, which has to fail with the text in its `fails-with.txt` |

Each holds `files/` (copied over the project), `apply.sh` (run in the project after that) and `answer.txt` (the reply), whichever it needs. `go test ./internal/bench -run TestHardTasksAreFair` proves all of it without a model, in about a minute.

`bench/lib.sh` has what the checks of hard tasks share, with a comment on each function: `unchanged` for files the task says to leave alone, `go_hidden`, `py_hidden` and `js_hidden` for the hidden tests, `go_tests_catch` for a task that asks for a test, `no` for a fault and `finish` at the end. A check names every fault, not only the first, since the report shows them.

A hard task is fair when each thing its check wants can be found in the request, the project's documents or its code. Nothing in `bench/` goes into the `kyro` program or its release files.

## Speed and footprint

`scripts/measure.sh` (or `kyro bench speed`) times start-up and the first screen, reads idle memory and counts the tokens of the system prompt and tool definitions. Targets: start-up and first screen under 50 ms, idle memory under 40 MB, tool definitions under 2,000 tokens. The screen runs in a pseudo-terminal made by the `script` command, or in a pseudo console (ConPTY) on Windows, so both are measured on every system.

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

