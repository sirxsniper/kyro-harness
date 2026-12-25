# Permission modes

Kyro has three modes: Shift+Tab cycles them, `/mode` picks one, and `kyro --mode ask|auto|bypass` starts a session in one.

| Mode | What it does |
| --- | --- |
| **Ask** | Reads freely; asks before every edit and any command that can change something. Your decisions are put to you. |
| **Auto** | A free hand; asks before deleting, pushing, stopping and system changes. Your decisions are put to you. |
| **Bypass** | Runs tools and commands unasked; its questions and plans still come to you. |

Ask or Auto can be saved as the default; Bypass is for one session at a time and is never saved, so a new session never starts without permission prompts. Choosing it (Shift+Tab, `/mode bypass` or `--mode bypass`) leaves the default as the Ask or Auto it was, and /settings offers only Ask and Auto as the default mode.

## Bypass skips tool prompts and nothing else

Bypass skips the permission prompts for tool calls: commands, edits, deletes, pushes, MCP and web tools, background jobs. A call that changes something, in a reply that ends on a question to you, runs too: its prompt is a tool prompt.

Every decision Kyro puts to you is asked exactly as in Auto, on the screen and with `--rpc`: its questions (`ask_user`, who to commit as), approving a plan and what comes next, a goal's success criteria, a change to a workflow's checks, stopping a workflow, and a turn of a goal whose reply ends on a question, which waits for your answer. Headless runs (`-p` and `/bench`) keep their own defaults: no one can be asked there, so a plan is approved and criteria are recorded as they are, in every mode.

Still asked in Bypass:

- **Kyro's own files.** A change to `KYRO.md`, to what is under `.kyro/` (but the plans and the check scripts their builds write) or to what is under `~/.kyro/` is asked every time, in every mode, and deleting one is refused. `kyro update`, which puts another version of Kyro in place, and `kyro mcp add`, `remove`, `login` and `logout`, which change its settings or your sign-ins, are asked every time too. So are `kyro uninstall`, `kyro login`, `kyro logout` and the `kyro plugin` commands that add, remove, update or switch a plugin. `kyro worktree remove` and `merge` are judged as deleting files and as writing outside the project.
- **Kyro's sign-ins and keys.** Reading what is under the `signin` folder of Kyro's own folder (`~/.kyro/signin`, or wherever `KYRO_HOME` puts it) or its `keys.json` is asked every time, in every mode, with no "don't ask again". So is a command that reads Windows Credential Manager, where the keys are on Windows. So is reading all of a folder that holds them, such as Kyro's own folder, the home folder or `/` (searching or copying `~/.kyro` or `~`, for example), and a pattern that can match them (`cat ~/.kyro/*.json`). Headless runs refuse it.
- **Stopping a program Kyro did not start.** A command that stops a process it names written out, a PID or a program's name (`taskkill /PID`, `/IM` or `/FI`, `tskill`, `kill`, `pkill`, `killall`, `Stop-Process` and its aliases, `Get-Process php | Stop-Process`, `wmic process ... delete`, `Invoke-CimMethod -MethodName Terminate`, `Remove-CimInstance` of a `Win32_Process`, `.Kill()` of a process named by its ID or name), is checked against the processes that run. A process that runs as you, in your sign-in session, and started after this Kyro did (or was started by it) is Kyro's own: stopping it is left to the mode, as before. Stopping any other, a service's, another user's or one that ran before Kyro started, is asked every time, in every mode, with what it is: `Stop ssh.exe (PID 23844), which Kyro did not start? It belongs to another program.` A name that matches only Kyro's own processes runs as before; one that matches any other process is asked, naming each. A `taskkill /FI` filter on what the process list does not show (`SESSION eq 0`, `USERNAME`, `WINDOWTITLE`) may stop any process, and is asked. A target Kyro cannot read (`$pid`, `$!`, `$(...)`, a pipe from `netstat` or `lsof`, `pkill -P $$`), a PID that does not run and a service (`Stop-Service`, `sc stop`) are left to the mode. In Git Bash, `kill` takes Git Bash's own PIDs, not Windows': only `kill -f` and `-W` are checked; where Kyro's shell is PowerShell (Windows without Git Bash), `kill` is `Stop-Process` and is checked. Where the processes cannot be listed, every stop is left to the mode.
- **Running a program as another user or with more rights.** `schtasks /create` or `/change` with `/ru`, `/rp`, `/rl highest` or `/xml`, `runas`, `Start-Process -Verb RunAs` or `-Credential`, `Register-ScheduledTask` or `Set-ScheduledTask` with `-User`, `-RunLevel Highest` or a principal of another user, `psexec -s`, `-u` or `-h` (also in a group, `-sid`), and `gsudo` (as an administrator, or with `-s`, `--ti` or `-u` as SYSTEM, TrustedInstaller or another user) are asked every time, in every mode, with what would run and as whom: `Run "taskkill /PID 23844 /F" as SYSTEM, from a scheduled task?` A task's command (`/tr`) is judged too, as it will run. A task that runs as you, with your rights, changes the system, which is left to the mode.
- **Your saved "ask" rules.**

Both checks look wherever a command runs: inside `bash -c`, `cmd /c`, `powershell -c`, `start` and `Start-Process`, `eval` and `Invoke-Expression` of a text written out, `sudo` and `gsudo`, a task's `/tr`, and a PowerShell or cmd script Kyro reads in pieces where it is not written as bash is (`& taskkill ...`, `if (...) { Stop-Process ... }`). A `.bat`, `.cmd`, `.ps1` or shell script of at most 64 KB in the project or `$KYRO_TMP` that the line runs (`./k.bat`, `cmd /c k.bat`, `bash k.sh`, `powershell -File k.ps1`, a task's `/tr`) is read for both too; nothing else in it changes how the line is judged.

No rule lets a stop of a program Kyro did not start, or a run as another user, go unasked, and neither offers "don't ask again"; a `--deny` rule still refuses both. A headless run (`-p`, `/bench`) refuses both, and the model is told why and what to do instead: for a stop, `ssh.exe (PID 23844) was not started by Kyro: leave it running. A port it holds is taken: use another port.` With `--rpc`, the `permission` event carries the question as `ask`.

Plans an earlier version approved in Bypass in your place are not approvals, in any mode: a workflow built from one goes no further, and its builder does not start, until the plan is approved again with `approve_plan`, which asks you as for any plan (a headless run, where no one can be asked, approves it as it does every plan).

## How Bypass looks

- The message box's border runs orange, pink and purple. It flows slowly while a turn runs and holds still while Kyro waits for you; the prompt mark is `»`.
- The status bar shows **BYPASS** on an orange to pink fill, which brightens once each time a call runs unasked, and on its right how many calls ran unasked this session (those Auto would have asked about).
- Turning it on shows a toast above the message box for about four seconds (`◆ Bypass on · this session · tools run unasked`), and keeps one faint line in the conversation: `· Bypass on`. Turning it off keeps `· Bypass off`.
- A call that ran unasked has an **UNASKED** chip at the end of its line, and a ⚑ before its icon.

Without true colour or 256 colours the colours are solid and nothing moves.

## Danger flags

In every mode, a call whose permission check found a risky kind is flagged at the end of its line, each kind once, in this order:

| Kind | Flag |
| --- | --- |
| deletes files | **DELETES** |
| sends something off this computer (git push, uploads) | **SENDS OUT** |
| stops a process or service | **STOPS** |
| changes the system, or writes outside the project | **SYSTEM** |
| throws away work | **DISCARDS** |
| reads a secret, or uses a password you typed | **SECRETS** |
| could destroy the system (runs only in Bypass with the block off) | **DISASTER** |

A `curl` that posts, uploads or deletes only on this computer (`localhost`, `127.0.0.1` or `[::1]`, its port written out or `$KYRO_PORT`) sends nothing out: a test of the agent's own server is not flagged, nor asked about in Auto. One that may reach another computer is: another address, a user before the host, a proxy, `--resolve` or `--connect-to`, a redirect followed (`-L`), a socket.

A ⚑ before the call's icon marks the row, so risky calls stand out down the left edge. In Bypass the **UNASKED** chip comes first. The flags come from the permission check's own findings, the same in Ask, Auto and Bypass and in helpers' calls, and show in the conversation, the work view and the full output (ctrl+o), and in a reopened session. With `--rpc`, `tool_start` and `tool_end` events carry `flags` (`delete`, `leave`, `stop`, `system`, `discard`, `secrets`, `disaster`) and `unasked`; the session log keeps them with each call.

## Servers and ports

- **What a command leaves running is Kyro's job.** Kyro holds every process a command starts, the programs those start too, also once the one that started them has ended: a job object on Windows, the command's process group elsewhere. A program the command leaves running when it ends, a server started with `&`, `nohup`, `start`, `cmd /c start /b` or `Start-Process`, becomes a background job: the command's result says so (`Left running when the command ended: php.exe (PID 27024, port 8123). It is background job 3 now`), and `/jobs`, the sidebar and `jobs list` show it with the ports it listens on. A job started with `is_background` runs as long as what its command left does. `/jobs stop 3` or the model's jobs tool (action stop, id 3) ends it, and its result says whether the job's PID ended with all it started and the ports it listened on; Kyro stops its jobs when it exits; a headless run stops them when it ends and says which ([headless.md](headless.md#output)). A turn that ends with one still running names it: `◈ Still working: job 3 (port 8123)`. What a `verify` or `try_checks` check leaves running is ended when the check ends. A program the command opened for you is yours and runs on, no job: on Windows a windowed program that listens on no port (`start index.html`, `Start-Process`, `code .` opening a browser or an editor), elsewhere what `xdg-open`, `open`, `gio` or `code` started. A program that leaves the group on purpose (`setsid`, a daemon) is not seen. Kyro only ever ends what it holds: never a process it did not start.
- **A port for the model's servers.** Each agent gets a free port of its own, from 8100 to 8999, as `$KYRO_PORT` in every command, job and check; a browser address, a picture and a `jobs wait` URL take `$KYRO_PORT` too. A job's start says the ports it listens on. A check that writes a port of this computer as a number where `$KYRO_PORT` belongs (one from 8100 to 8999, which may be another agent's, or one the check starts its own server on), in its words or in a script written to check that it runs (a shell script, or one under `.kyro/checks/` or `$KYRO_TMP`), runs, and `verify` and `try_checks` say to write `$KYRO_PORT` instead; the agent's own port and its jobs' ports are its to name. A goal's criteria and a workflow's new checks, which every agent of the work runs with its own port, are not taken with one: `workflow` action `agree` or `checks` says so and records nothing.
- **A port another program holds is taken.** A server is not started on a port a program Kyro did not start listens on (as the stop check tells them apart), whatever the mode: `Not run: port 8080 is held by php.exe (PID 27024), which Kyro did not start: leave it running. A port it holds is taken: use another port, such as $KYRO_PORT (8123).` A port Kyro's own program holds is left to the command, which may stop it first; when the command fails, the model is told which job holds it, to use it or stop it with the jobs tool. A call of the jobs tool typed as a shell command (`jobs stop 13; git status`), which the shell's own `jobs` would do nothing with, is called as the jobs tool when the command starts with it, with `|| true` after it or not (a stop waiting for the review of pictures as the tool's does, see [proof.md](proof.md#looking-at-the-pictures)), and the rest runs after it; one after another command, or piped, is refused with the call to make. The command is read as bash reads it, so `jobs list` in quoted text or a here-document (a commit message, notes written to a file) is no call. Servers are read from `php -S`, `python -m http.server`, `manage.py runserver`, `PORT=` and the port flags of common dev servers (`vite --port`, `gunicorn -b`, `http-server -p` and the like).
- **Reserved ports.** `"reserved_ports": [8080, "8090-8092", 8888, 18080]` in `~/.kyro/settings.json` (yours only; none by default) keeps Kyro off those ports in every mode: a command that starts a server on one, or reaches one (`curl`, `wget`, `nc`, `Invoke-WebRequest`, any `http://localhost:8080` but in a command that only reads text, such as `grep`), is not run, nor one that runs a script naming one (`sh .kyro/checks/02-vote.sh`, `python "$KYRO_TMP/t.py"`), nor a browser address, a picture, a `jobs wait` URL or a check on one (the project's and the workflow's checks too); a check script is not written with one; the model is told to use another port. A process Kyro started that listens on one anyway (its port set in a file) is ended when its command ends or as its job starts. An entry that is not a port or a range such as `"8090-8092"` stops Kyro at the start, saying which.

## Always

Disasters such as `rm -rf /` or wiping a disk are blocked in every mode (in Bypass, /settings can turn the block off). With git installed, every turn is snapshotted, so `/undo` and `/rewind` work in every mode.

The sandbox, when you turn it on, comes after these checks and changes none of their answers: see [sandbox.md](sandbox.md). A command that asks to run outside it is asked every time, with no "don't ask again", and refused in Bypass and headless runs.
