Kyro Desktop 0.1.0 is the first release of Kyro Desktop: the Kyro coding agent in its own window on Windows. It runs the same engine as Kyro Code, the terminal app, so it can do everything Kyro Code does, shown as a desktop app with buttons, panels and menus instead of a terminal screen. Kyro Code is not changed by it and keeps its own settings.

**What it does**
- Talks with your model about your code: replies with formatting and highlighted code, thinking you can fold open, tool rows for each file written, edit made and command run, with their output and a viewer for long output.
- Works on any model server: Kyro console, OpenAI-compatible servers (llama.cpp, vLLM, LM Studio, Ollama and the like) and cloud providers, with or without tool calling, reasoning or pictures. A model that cannot see pictures gets them described by your vision model.
- Asks before it acts, as Kyro Code does: Ask, Auto and Bypass modes, "don't ask again" rules, and the changes that are asked every time in every mode (Kyro's own files, user accounts, keys and clicks on your desktop, stopping programs it did not start).
- Plans, goals and workflows: plan first and approve the plan, set a goal with agreed checks and let Kyro keep going until it is met, task lists, subagents, background jobs and servers, and the bench.
- Shows the work: a Changes view with all changes, this turn's or a file's, word-level highlights, undo and redo of a turn, copy as a patch; a Work view with agents, jobs and their live output; pictures Kyro took as proof; a sessions view with timeline, search, rewind, fork, export and resume.
- Several sessions in several projects at once, each in its own process; sessions you are not looking at end on their own once idle, and come back with their conversation.
- A command palette (Ctrl Shift P) with every Kyro Code command, keyboard paths for everything, and shortcuts you can change.
- Settings for models and servers, safety, extensions (MCP servers, plugins, skills, hooks, agents), instructions and memory, appearance (dark and light, three palettes, motion, text size), remote control from the Kyro console, and updates.
- Light when idle: no timers or animations run while nothing happens, and sessions start only when you open them.

**How to install**
1. Open https://kyro.skynest.uk/kyro-desktop and download `KyroDesktop-Setup-x64.exe`.
2. Run it. It needs no administrator rights: it installs for you only, into `%LOCALAPPDATA%\Programs\Kyro Desktop`, adds Kyro Desktop to the Start menu, asks whether you want a desktop shortcut, and adds "Open in Kyro Desktop" to folders in Explorer and `kyro-desktop` to Win+R. Its first box lists all of this before it changes anything, and has a **Check for updates** tick (see Updates below).
3. Windows SmartScreen may warn the first time, because the program is not signed yet: choose "More info", then "Run anyway".
4. Open Kyro Desktop. The first run helps you connect a model: sign in to the Kyro console, pick a cloud provider, enter the address of your own server, or import your Kyro Code settings (your Kyro Code folder is only read, never changed).

To remove it, use Settings › Apps › Installed apps › Kyro Desktop › Uninstall. Your sessions and settings in `%APPDATA%\Kyro Desktop` are kept unless you say to delete them.

For a silent install (for example from a script), run `KyroDesktop-Setup-x64.exe /S`; add `/desktop` for a desktop shortcut, and `/noupdates` to turn the update check off.

**The portable app**
`KyroDesktop-x64.exe` is the whole app in one file that needs no install. It keeps everything in a `Kyro Desktop Data` folder beside itself, so put it in a folder you can write to (a USB stick works). The portable app does not update itself: download the new file instead.

**Updates**
The installed app asks GitHub for a newer Kyro Desktop a minute after it starts and every two hours, and tells you in Settings › Updates and about. The download is checked against the release's SHA-256 list before it is installed, after your sessions have ended. Settings › Updates and about › Updates chooses what it does: **Tell me** (the default), **Install on their own** (downloads a new version and installs it when you quit), or **Off** (it looks only when you press Check now). You can also turn the check off in the installer's first box, and an update over your install keeps your choice. The first run's welcome says this too. The privacy policy, `docs/PRIVACY.md` in the repository, says what the check sends.

**Checking your download**
`checksums.txt` lists the SHA-256 of both files. In PowerShell: `Get-FileHash .\KyroDesktop-Setup-x64.exe`.

**Known limits**
- Windows 10 and 11 on x64 only for now. Linux comes later; there is no macOS build.
- It needs the Microsoft Edge WebView2 Runtime. Windows 11 always has it; on Windows 10 the installer tells you if it is missing and where to get it.
- The programs are not signed yet, so SmartScreen warns on the first run.
- It uses about 300 MB of memory with one idle session, and each more open session adds about 60 MB. While a reply streams very fast it can use about a third of one CPU core; turning Motion off in Settings › Appearance lowers that.
- While minimised, WebView2 still wakes up briefly every few seconds (about 0.3 % of one core).
- A few things are shown more simply than they will be: a background job shows as two rows in the conversation (its command and the job), as does an agent the turn waits for; the bench's result is shown as text; "1 more waiting" behind a question is not counted yet.
- Taking back a queued message takes back all of them, not only the newest.
- A model server that refuses every request that offers tools gets an error on each turn; Kyro does not yet try again without tools.
- The Anthropic API is used directly only at api.anthropic.com; any other address is spoken to as an OpenAI-compatible server.
- Some screens of the design are not there yet: pictures size in Appearance, account name and role, a GPU list, remote control for new sessions, and screen capture and pasted pictures on Linux (Linux comes later anyway).
