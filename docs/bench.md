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

