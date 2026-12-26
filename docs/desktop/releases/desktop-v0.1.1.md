Kyro Desktop 0.1.1 fixes what running it on real models showed, brings the window close to its design, adds themes of your own, and puts the update check in your hands.

Every test of 0.1.0 used a fake model server. For this release the app's main paths ran in its real window against five real models on a llama.cpp-based server: Muse Glimmer 1.5 30B, Qwen3.8 Flash-Next, Qwen4-35B-A3B, Mistral 5 Nano and DeepSeek V4.1 Flash. They covered the first run, replies, tools with their permission cards, undo, Stop, plan first, Bypass with pictures, reasoning levels, an attached picture and two sessions at once. Everything they found is fixed below. A fix in the engine Kyro Desktop shares with Kyro Code fixes Kyro Code too.

**Connecting to your server**
- Some servers keep one model loaded at a time and say which one (llama.cpp's router, Kyro's engine). Kyro Desktop now reads that correctly. The model list marks the loaded model and picks it. A request for a model that is not loaded, or is still loading, is held back. Before, all the models looked the same, and picking another one made the server switch models without asking you.
- The model's own default reasoning level is read from the server as well, so Options says, for example, "Default · xhigh".
- The number of chats such a server runs at once is read from its model list. Before, a model that runs four chats was taken to run one. Now the Context popover says "4 at once" and subagents run side by side.
- On the first run, "Any server by address" can take the key from an environment variable: type `$NAME` or `${NAME}` in the key field. Kyro reads the key from that variable each time it starts and never stores it. If the variable is not set, or the address is plain http outside your local network, the field stays open and says why.

**The conversation**
- A turn no longer ends in silence when the model puts its whole answer in its thinking. The conversation says "*model* ended its turn with no reply, only its thinking: Ctrl T shows it.", and the thinking shows folded under it, however short it is. A reply of only blank lines no longer draws an empty block with a Copy button.
- Sometimes Kyro asks the model for its reply again (for its proof, its pictures or an approval) and the model writes its whole summary a second time. The summary no longer shows twice: the first copy folds to one line, "A first draft of the reply below: Kyro asked for it again", which opens when clicked.
- The message box no longer offers a suggested next message that only says there is none ("nothing else to do", "nothing — answer only", "N/A") to send with Tab. Real suggestions are still offered.
- Stop is said once. The "Stopping…" line goes away when the turn has stopped. Before, "Stopping…", "Stopped" and "Stopped. Tell Kyro what to do differently." all stayed.
- Messages you take back before Kyro reads them (with Take back, Alt Up, or given back to the message box by a Stop) leave the conversation instead of staying there as if sent. The notice says "Taken back into the message box".
- The writing speed counts tokens, not the pieces the server sends them in. With a server that sends two or three tokens per piece, the speed showed about half the real figure (39.2 tok/s while the model wrote at 74.8).
- A tool row with a long result shortens the result, not the tool's own summary. The whole result shows on hover.
- A turn's proof that lists many pictures wraps under its "Checked" label instead of squeezing the check icon to a dot.
- Kyro's checks (verify) on pages that were already pictured and reviewed since the last change now run the given file checks and say the pictures prove the pages. Before, they kept asking for the same pictures again until the model gave up ("verify failed 3 times").

**The window**
- In the Changes view, after Undo this turn, the button says Redo this turn. Before, it still said Undo this turn, and a second click undid the turn before it while the view still showed "This turn". The button is disabled, and says why, when an earlier turn has been undone since. The toast's Redo updates the view.
- A token count reads the same everywhere. The status bar, the message box and the Session tab all say, for example, 7.5k / 1M. Before, they said 8k / 1M, 7.5k / 1M and 7.5k of 1.05M.
- Options says "Reading the model's levels…" until the session has started. Before, it said "This model has no reasoning levels" for a model that has them.
- Pressing Shift Tab twice quickly goes from Ask to Bypass every time. Before, it could stop at Auto.
- The window is lighter while a reply streams. Its moving decorations (the working spinners, the shimmer and the glows) rest while words arrive, and move again once the words stop. Each one kept the screen redrawing at its full rate: on a 240 Hz screen that was 240 draws a second, and it is about 31 now.

**The polish round**
About 175 small fixes make the window match its design, and the reviewers' last findings are fixed too. In short:
- **Conversation.** Tool rows stand at one even pitch. A background job, a subagent or a task list shows as one row, not two. A changed setting or mode is a quiet one-line note. A failed command says its failure once. Your message shows as you wrote it, with pasted text and files as chips. The newest turn stays at the bottom while a reply streams. A question reads in order, with your answer under it. Find shows which result you are on.
- **Message box and popovers.** Options, Attach, Context and the history line up with the message box at any width. They open with no see-through frame and fade out whole. The @ list shows file sizes. Files dragged over the window get the whole column as the drop zone.
- **Cards and dialogs.** Show all lines pages a long permission preview in place instead of growing the card past the window. A subagent's card names the agent. In the plan card only the Recommended tag recommends. Quit, Close session, the folder's trust and the MCP sign-in use the design's words and buttons. Picker rows keep their height. Rewind offers its five choices.
- **Work and changes.** Ended jobs are listed under Just ended. A job shows the last 5,000 lines of its output. The bench is a card with its steps and its result, not a block of text. The work view can open in its own window, and the header's Work count matches it. The Changes view never sticks on "Reading the changes…" and says plainly when there is nothing to show.
- **Sessions.** A session started with a command is named after its task. Turn and file counts leave out rewound turns. "Needs you" shows only when Kyro waits for your answer. A fork is named as a fork in the rail.
- **Settings.** The design's missing rows are there: On start, Compact when idle, your own formatters, pictures in the conversation and their size, taskbar progress, Add a rule, the tools in the model's list, remote control for new sessions and this computer's name. Settings Kyro Code keeps only in its settings file can be changed here too. A change says Saved on its own row without moving the control, and lists no longer flash empty while they load again.
- **First run.** The steps read as the design has them (Welcome, Connect a server, and on). The import says when it is done. A long provider list shows that it scrolls.
- **Look.** Mono and Ember colour the whole window, not only the accent. Scrollbars are the design's thin ones. Code no longer joins characters (`--` stays two). Token counts and context sizes are written one way everywhere (7.4k, 128k). Toasts no longer cover the message box. The This computer popover lists every GPU.

**Themes of your own**
Settings › Appearance › Theme has two new choices beside Kyro, Mono and Ember:
- **Your own…** imports a Kyro Desktop or Kyro Code theme file, or starts from the colours on screen. You can then change each colour role: page, rail, cards, messages, lines, text, accent, primary, good, warning and bad. A colour you leave alone keeps Kyro's. The theme shows at once, in dark and light.
- **From plugins** lists the themes your plugins bring. One click uses one.

**Updating from 0.1.0**
The installed 0.1.0 looks for a new version a minute after it starts and every two hours, or at once with Settings › Updates › Check now. When it finds 0.1.1, press Install and restart. Your sessions, your settings and the desktop shortcut are kept.

The portable app does not update itself. Download the new `KyroDesktop-x64.exe` and put it where the old one was. Its `Kyro Desktop Data` folder stays as it is.

**How to install**
1. Open https://kyro.skynest.uk/kyro-desktop and download `KyroDesktop-Setup-x64.exe`.
2. Run it. It needs no administrator rights: it installs for you only, into `%LOCALAPPDATA%\Programs\Kyro Desktop`, adds Kyro Desktop to the Start menu, asks whether you want a desktop shortcut, and adds "Open in Kyro Desktop" to folders in Explorer and `kyro-desktop` to Win+R. Its first box lists all of this before it changes anything, and has a **Check for updates** tick (see Updates below).
3. Windows SmartScreen may warn the first time, because the program is not signed yet: choose "More info", then "Run anyway".
4. Open Kyro Desktop. The first run helps you connect a model: sign in to the Kyro console, pick a cloud provider, enter the address of your own server, or import your Kyro Code settings (your Kyro Code folder is only read, never changed).

To remove it, use Settings › Apps › Installed apps › Kyro Desktop › Uninstall. Your sessions and settings in `%APPDATA%\Kyro Desktop` are kept unless you say to delete them.

For a silent install (for example from a script), run `KyroDesktop-Setup-x64.exe /S`. Add `/desktop` for a desktop shortcut, and `/noupdates` to turn the update check off.

`KyroDesktop-x64.exe` is the portable app: the whole app in one file that needs no install. It keeps everything in a `Kyro Desktop Data` folder beside itself, so put it in a folder you can write to.

**Updates**
The update check is now yours to set, in the window and in the installer:
- Settings › Updates and about › **Updates** chooses what the installed app does. **Tell me** (the default) asks GitHub for a newer version a minute after it starts and every two hours, and tells you. **Install on their own** also downloads it and installs it when you quit. **Off** looks only when you press Check now. The row links the privacy policy, which says what the check sends. The portable app shows Updates as not applicable: it never checks.
- The installer's first box lists what it changes (the Start menu entry, a desktop shortcut if you want one, the Explorer folder menu, Win+R and the Settings › Apps entry), says the app checks GitHub, links the privacy policy, and has a **Check for updates** tick. `/noupdates` does the same for a silent install. An update over your install keeps your choice.
- The first run's welcome has one line on the check and how to turn it off.
- **Install a version…** and **Go back to the previous version** install another release, checked the same way as an update.
- You no longer need to edit `prefs.json` by hand for any of this.

Every download is checked against the release's SHA-256 list before it is installed, after your sessions have ended.

**Checking your download**
`checksums.txt` lists the SHA-256 of both files. In PowerShell: `Get-FileHash .\KyroDesktop-Setup-x64.exe`.

**Known limits**
- Windows 10 and 11 on x64 only for now. Linux comes later; there is no macOS build.
- It needs the Microsoft Edge WebView2 Runtime. Windows 11 always has it; on Windows 10 the installer tells you if it is missing and where to get it.
- The programs are not signed. Code signing is prepared, not applied for yet, so SmartScreen warns on the first run.
- It uses about 310 MB of memory with one idle session, and about 350 MB after a long reply. Each more open session adds about 60 MB.
- While a reply streams, it uses an eighth to a third of one CPU core, more the faster the model writes (13 % at 160 tokens a second, 24 to 31 % at 260 to 440, with a 30B model), mostly WebView2 drawing the page. While a turn waits with no words showing (a tool running, or the thinking folded), the spinners use about 5 to 7 %. Turning Motion off in Settings › Appearance lowers both.
- Idle with the window in front, it uses up to about 1 % of one core (0.1 to 0.7 % in the last runs), because the status bar refreshes the machine's figures every two seconds. Minimised, it uses about 0.1 %.
- When several cards wait at once, the one shown does not yet say "1 more waiting".
- Taking back a queued message takes back all of them, not only the newest.
- A model server that refuses every request that offers tools gets an error on each turn; Kyro does not yet try again without tools.
- The Anthropic API is used directly only at api.anthropic.com; any other address is spoken to as an OpenAI-compatible server.
- A few screens of the design are not there yet: the account's name and role, and screen capture and pasted pictures on Linux (Linux comes later anyway).
