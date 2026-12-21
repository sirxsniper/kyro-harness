# /diff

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
