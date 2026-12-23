# Changes on screen, and /diff

## In the conversation

Every call that changes a file (`edit`, `write_file`, on a host too) ends in one line and the change under it, the way Claude Code shows it:

- **The line**: the tool (`Edit`, `Write`), the path, then the change: `+12 −3` for an edit or a file written over (the lines added, green, and removed, red), `new, +42 lines` for a file created, every line of it new. After the path it also says where the change happened (`in handleLogin`, `removes legacyLogin and 1 more`) and what the formatter and the language server did.
- **The diff**: only the changed parts, with three lines of the file around each (`diffContext`), numbered as the file is now; removed lines on a red band, added lines on a green one, in the code's own colours, with the words that changed inside a line lit stronger; a `…` row between parts far apart, and a last row counting the changed lines left out past 80. A file written over shows the diff against what was there, never the new file whole. A new file shows its first lines as code, numbered, with a green mark and no band: its line already says that all of it is new.
- **Folded**: an edit's block shows the first 20 lines of its diff, a new file's the first 8, then a row `… N more lines · ctrl+o`. `ctrl+o` opens the output viewer (every line on its band, long lines wrapped onto `↳` rows, `← →` for other outputs) on the last output, in the full window on the newest folded block in view; there a click on that row opens that block's output. While a box is open (a question, a permission) neither does anything.
- **Colours**: true colour where the terminal has it, Windows' own console, Windows Terminal and ConPTY terminals (the Claude desktop app's terminal, VS Code) included; on 256 colours the nearest shades; on 16 colours there are no bands, so a removed line is red and an added one green whole, as git draws them, with the changed words reversed. `NO_COLOR` turns every colour off: the `−` and `+` signs and the line numbers still tell the lines apart. `kyro doctor` says how many colours Kyro found and why.
- A change made by a command (`sed`, a formatter, a script) has no diff on its line: the turn's closing line counts the file among those changed, with its lines added and removed, and `/diff` shows it. A subagent's changes stay in the work view (`tab`) and its report; `kyro -p` prints a line per call (`▸ edit src/a.py · +2 -1`) and no diff; the remote control page gets the whole diff as numbered text with its counts.

## /diff

`/diff` shows what changed, on a screen of its own that only looks: the files on the left with their line counts, the chosen file's changes on the right, with the same colours and lit words as the edits in the conversation. In a window narrower than 80 columns the list is above the changes.

| Command | Shows |
| --- | --- |
| `/diff` | This turn: the latest one, also while Kyro still works on it (`r` reads it again). |
| `/diff earlier` | The turns of the session, to choose one from. |
| `/diff session` | Everything the session changed, from before its first turn to how Kyro last left the files. |
| `/diff uncommitted` | What git has not committed: `git diff HEAD` and the files git does not know yet. |

| Key | Does |
| --- | --- |
| `←` `→` (or `tab`, `shift+tab`) | The file before or after. |
| `n`, `p` | The next or previous change, on into the next file. |
| `↑` `↓`, `pgup` `pgdn`, `home` `end`, the wheel | Scroll. A click in the list shows a file. |
| `t` `e` `s` `u` | This turn, an earlier turn, the session, uncommitted. |
| `r` | Reads the changes again. |
| `esc` | Back to the conversation. |

## Where the changes come from

A turn and a session are read from Kyro's own snapshots of the project, so they work in a folder without git history; git must be installed and snapshots on. Changes made by commands count, not only edits. What is not in the snapshots is not here either: files git ignores, and the files of another machine in host mode (a line says so).

- **Your own changes.** What you change between two turns is not shown as Kyro's: a turn ends where Kyro left the files. In the session, a file only you changed is left out, and one you both changed says so. What you change while Kyro works cannot be told apart by the snapshots, and the screen says that in one line.
- **An undone turn** still shows what it had changed, with a line that says it was undone. The session shows only what is still there.
- **Sessions from before this version** have no such record: `/diff` starts with the next message. A fork starts its own.

A file's changes are shown up to 3,000 lines, long lines up to 2,000 bytes, the list up to 1,000 files; what is left out is counted on the screen. Binary files are named, not shown.

## kyro diff

`kyro diff [turn|session|uncommitted]` prints the same change as a plain patch, all of it, for the latest session in the folder: `kyro diff session > changes.patch`. The patch alone goes to stdout; notes and messages go to stderr.

| Exit code | Means |
| --- | --- |
| 0 | A patch was printed. |
| 1 | The changes could not be read: snapshots are off, the folder is not in git (`uncommitted`), or the word is not one of the three. |
| 6 | Nothing changed. |
| 7 | The folder has no session, or the latest one has no turn with a snapshot. |

## Remote control

From the console page, `/diff` answers with text there: the files with their line counts, then the patch (up to 2 MB; it says when it is cut). `/diff earlier` asks which turn on the page. No screen opens on the PC, only a line that says what was asked.
