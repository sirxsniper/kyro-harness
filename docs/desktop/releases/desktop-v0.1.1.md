Kyro Desktop 0.1.1 fixes what running it on real models showed. Every test of 0.1.0 used a fake model server. For this release the app's main paths ran in its real window against five real models on a llama.cpp-based server: Muse Glimmer 1.5 30B, Qwen3.8 Flash-Next, Qwen4-35B-A3B, Mistral 5 Nano and DeepSeek V4.1 Flash. They covered the first run, replies, tools with their permission cards, undo, Stop, plan first, Bypass with pictures, reasoning levels, an attached picture and two sessions at once. Everything they found is fixed below. A fix in the engine Kyro Desktop shares with Kyro Code fixes Kyro Code too.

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

**Updating from 0.1.0**
The installed 0.1.0 looks for a new version a minute after it starts and every two hours, or at once with Settings › Updates › Check now. When it finds 0.1.1, press Install and restart. Your sessions, your settings and the desktop shortcut are kept.

The portable app does not update itself. Download the new `KyroDesktop-x64.exe` and put it where the old one was. Its `Kyro Desktop Data` folder stays as it is.

**How to install**
1. Open https://kyro.skynest.uk/kyro-desktop and download `KyroDesktop-Setup-x64.exe`.
2. Run it. It needs no administrator rights: it installs for you only, into `%LOCALAPPDATA%\Programs\Kyro Desktop`, adds Kyro Desktop to the Start menu, asks whether you want a desktop shortcut, and adds "Open in Kyro Desktop" to folders in Explorer.
3. Windows SmartScreen may warn the first time, because the program is not signed yet: choose "More info", then "Run anyway".
4. Open Kyro Desktop. The first run helps you connect a model: sign in to the Kyro console, pick a cloud provider, enter the address of your own server, or import your Kyro Code settings (your Kyro Code folder is only read, never changed).

To remove it, use Settings › Apps › Installed apps › Kyro Desktop › Uninstall. Your sessions and settings in `%APPDATA%\Kyro Desktop` are kept unless you say to delete them.

For a silent install (for example from a script), run `KyroDesktop-Setup-x64.exe /S`. Add `/desktop` for a desktop shortcut.

`KyroDesktop-x64.exe` is the portable app: the whole app in one file that needs no install. It keeps everything in a `Kyro Desktop Data` folder beside itself, so put it in a folder you can write to.

**Updates**
This version still has no switch for updates in the window. To have updates installed on their own, or to stop the check, close Kyro Desktop and set `"updates"` to `"auto"` or `"off"` in `%APPDATA%\Kyro Desktop\desktop\prefs.json`. With `"off"`, it looks only when you press Check now. The download is checked against the release's SHA-256 list before it is installed, after your sessions have ended. The privacy policy, `docs/PRIVACY.md` in the repository, says what the check sends.

**Checking your download**
`checksums.txt` lists the SHA-256 of both files. In PowerShell: `Get-FileHash .\KyroDesktop-Setup-x64.exe`.

**Known limits**
- Windows 10 and 11 on x64 only for now. Linux comes later; there is no macOS build.
- It needs the Microsoft Edge WebView2 Runtime. Windows 11 always has it; on Windows 10 the installer tells you if it is missing and where to get it.
- The programs are not signed yet, so SmartScreen warns on the first run.
- It uses about 310 MB of memory with one idle session, and about 350 MB after a long reply. Each more open session adds about 60 MB.
- While a reply streams fast, it uses a quarter to a third of one CPU core (24 to 31 % while a 30B model wrote 260 to 440 tokens a second), mostly WebView2 drawing the page. While a turn waits with no words showing (a tool running, or the thinking folded), the spinners use about 5 to 7 %. Turning Motion off in Settings › Appearance lowers both.
- Idle with the window in front, it uses about 1 % of one core, because the status bar refreshes the machine's figures every two seconds. Minimised, it uses about 0.1 %.
- A few things are shown more simply than they will be. A background job shows as two rows in the conversation (its command and the job), and so does an agent the turn waits for. The bench's result is shown as text. "1 more waiting" behind a question is not counted yet.
- Taking back a queued message takes back all of them, not only the newest.
- A model server that refuses every request that offers tools gets an error on each turn; Kyro does not yet try again without tools.
- The Anthropic API is used directly only at api.anthropic.com; any other address is spoken to as an OpenAI-compatible server.
- Some screens of the design are not there yet: pictures size in Appearance, account name and role, a GPU list, remote control for new sessions, and screen capture and pasted pictures on Linux (Linux comes later anyway).
