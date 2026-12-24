# The mouse and links

In the full window the mouse is Kyro's. It selects and copies text in the conversation, scrolls it, and opens links. Everything works the same on macOS, Linux and Windows (Windows Terminal and the classic console).

## Selecting and copying

- **Drag** in the conversation to select. Kyro draws the selection itself, on its selection colour, and it covers only the conversation: the sidebar beside it is never part of it, even when the drag goes over it.
- **Let go** and the selection is copied as plain text: no colours, no spaces left at the ends of lines. It goes to the system clipboard where Kyro can reach it (`pbcopy` on macOS, the Windows clipboard, `wl-copy`, `xclip` or `xsel` on Linux) and otherwise through the terminal's clipboard sequence (OSC 52), as `/copy` does. The empty input box says how many lines were copied.
- **Hold the drag past the top or the bottom** of the conversation and it scrolls a line at a time, selecting on into what comes into view.
- A click that does not move selects nothing and clears the selection. A new layout of the conversation (another window width) clears it too.

The terminal's own selection still works with its modifier held (Shift, or Option in iTerm2 and fn in Terminal on a Mac; `/help` shows yours). It takes the whole width of the window, sidebar and all.

## Scrolling

| What | Scrolls |
| --- | --- |
| The wheel | three lines |
| Alt and the wheel | fifteen lines |
| A click on the scrollbar | to that point of the conversation |
| A click on a block's `… N more lines · ctrl+o` row | opens the output viewer on that block's whole output ([diff.md](diff.md#in-the-conversation)) |
| A drag of the scrollbar | with the pointer; at the bottom the view follows the end again |
| PgUp, PgDn, Shift+↑, Shift+↓, Ctrl+Home, Ctrl+End | as before |

## Links

Kyro writes these as terminal hyperlinks (OSC 8):

- web addresses in replies, and the address of a Markdown link;
- web addresses in tool lines and tool output, in the conversation and in the output viewer (Ctrl+O);
- the address a running job's server says it answers at, such as `http://localhost:5173/`, read from what the job prints: a row of its own under the job in the sidebar, or in place of its last line in the panel above the input;
- the picture the screenshot tool saved, on the tool's line;
- each file in the list of changed files, under a turn and in the sidebar.

In the full window a click on a link opens it with the system's opener (`open` on macOS, the shell's handler on Windows, `xdg-open` on Linux): an address in the browser, a file in the program the system opens it with. A file the opener would run rather than show is never opened, and the input box says so: on Windows a program, a script, a shortcut or an installer (`.exe`, `.bat`, `.cmd`, `.js`, `.vbs`, `.ps1`, `.py`, `.lnk`, `.msi` and the like, and whatever `PATHEXT` names), on macOS an app, a `.command`, `.tool` or `.workflow`, on Linux a `.desktop` launcher, a Java archive anywhere, and on macOS and Linux any file that may be run. Over SSH, or on Linux with no display, nothing opens and the input box says why. A drag that starts on a link selects and does not open it. In the classic layout the terminal opens links itself where it supports them, usually with Cmd or Ctrl held.

A link's marks take no room on the screen: rows are measured and cut by their text alone, and a link that wraps onto the next row is closed at the end of each row and opened again on the next, so nothing beside it (the scrollbar, the sidebar, the next cell of a table) is part of it. Links are never written when the output is not a terminal or `TERM` is `dumb`. A terminal that does not draw hyperlinks shows the text as it is, and in the full window a click still opens it.
