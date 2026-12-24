# Bubble Tea v1.3.10, patched for Kyro

A copy of github.com/charmbracelet/bubbletea v1.3.10 (MIT, see LICENSE)
with one file removed, `tea_init.go`, and these changes: `FillWindow`, the
hang-up signal, the Shift+Enter keys, Windows pastes, Windows input waited
for instead of polled, Windows keys sent as
escape sequences, escape sequences cut between reads, lines measured and cut as terminals draw them, frames drawn
in full, pictures, and `Frames`.

The removed file: That file asked the terminal
for its background colour while the program loads, before any Kyro code runs;
a terminal that never answers held every start for five seconds and lost what
was typed meanwhile. Kyro asks once itself, with a short wait, just before
the screen starts (`internal/tui/termbg.go`).

`FillWindow` (`screen.go`, `standard_renderer.go`). It makes
the normal-screen output fill the window: what the window shows moves into the
scrollback, output starts on the top row, and blank lines above the view keep
its last line on the bottom row until the printed lines fill the window. The
renderer works the blank lines out when it draws, from the lines it is about
to print and the rows above the view, so the view never jumps or scrolls a
printed line away. A printed line counts as the fewest rows terminals may
draw it in (`CellRange`): counted too many, the view would end above the
bottom row until the window filled; counted too few, the terminal's scroll
puts the view's last line back on the bottom row. A view can mark with `FillPoint` where the blank lines
go, so its live part sits under the printed lines and the rest at the bottom. `fill_test.go` is Kyro's test for it.

The hang-up signal (`tea.go`, unix only). The program also quits on
SIGHUP, as it does on SIGINT and SIGTERM, so a closed window or a dropped SSH
connection ends it the normal way and Kyro's own clean-up runs (it stops the
jobs it started) instead of the process being killed.

The Shift+Enter keys (`key.go`). Terminals that tell Shift+Enter and
Ctrl+Enter apart from Enter send `ESC [13;2u` and `ESC [27;2;13~` (Shift)
or `ESC [13;5u` and `ESC [27;5;13~` (Ctrl); all four read as alt+enter, which
Kyro takes as a new line. Nothing here turns those key reports on.

Windows pastes (`key_windows.go`). Windows sends pasted or dropped text as
key presses, one console record a character, and never marks a paste. Each
read takes up to 512 records, and `batchMsgs` turns text that arrives together
into one paste (a `KeyMsg` with `Paste` set): text with an Enter or a Tab
inside, three characters or more, or text followed within 30 ms by more.
Text that may be part of a paste (those, a last Enter, or a full read) waits
up to 30 ms for more, and again after every piece that comes, so a paste
longer than one read and the Enter it ends with are one paste. An Enter
with nothing after it is still a key press, so typing ahead sends. The
console reports every move of the pointer over the window, so mouse moves
with no button held do not end the text; they are sent after it. Any other
key, mouse or window record read while waiting ends the paste there and is
read after it, against the mouse buttons and window size of the records
before. Key releases and modifier keys on their own give no
message, AltGr characters are typed without alt, and Shift+Enter and
Ctrl+Enter read as alt+enter. `batch_windows_test.go` and
`newline_keys_test.go` are Kyro's tests for these; `mouse_windows_test.go`
checks that a drag reads from console records as from a terminal's reports,
also straight after a wheel turn, whose state holds the turn in its high word
(`mouseEventButton` reads the buttons only).

Windows input waited for instead of polled (`inputreader_windows.go`,
`key_windows.go`). The console reader looked for records every 16 ms while
nothing happened (and every 5 ms while a paste might go on): about 62
wake-ups a second of an idle Kyro, and up to 16 ms added to every key. It
now waits in the system (`WaitForMultipleObjects`) on the console input
handle, which is signalled while records wait in it, and on a manual-reset
event that `Cancel` sets, so it wakes for a key, a click or the end and for
nothing else; a paste's 30 ms and a cut sequence's 15 ms are the same wait
with a time limit. The event replaces `CancelIo`, which does not reliably
end a console read, and is closed with the reader. Without the event (none
could be made), or when the wait itself fails, the reader sleeps and looks
again as before, so it never spins.
`wait_windows_test.go` is Kyro's test for the wait.

Windows keys sent as escape sequences (`vtkeys.go`, `key_windows.go`). A
console in VT input mode gives a key as the characters of the escape
sequence a terminal sends for it, one key record a character with no
virtual key code: the left arrow as ESC, `[` and `D`. Read record by record
they were an ESC and then letters, so the arrows did nothing. From a record
whose character is ESC and whose virtual key code is none, `joinVT` takes
the characters that follow it (waiting 15 ms for the rest when the read ends
part way through, 100 ms inside a bracketed paste) and reads them with the
ANSI reader's own `detectOneMsg` and `seqUnfinished`, so they are the same
keys as from a terminal: the arrows with their modifiers, Home, End, Delete,
PgUp, PgDn, the F keys, mouse and focus reports and bracketed pastes. An ESC
with nothing after it is the Esc key, ESC and a letter is alt and the letter,
and the records after the sequence are read as before. The Esc key on a
console not in VT input mode has its virtual key code and is read at once,
as before. `joinVT` knows nothing of console records, so `vtkeys_test.go`
tests it on every system; `batch_windows_test.go` tests the records.

Escape sequences cut between reads (`key.go`, `key_sequences.go`). A
trackpad swipe sends hundreds of wheel reports; while the program is busy
they pile up and are read 256 bytes at a time, and a report cut at the end
of a read came out as alt+[ and letters typed into the input, such as
`<65;54;25M`. An escape sequence (CSI, OSC, DCS, APC, SS3, a bracketed
paste) or a UTF-8 character that the data read so far starts but does not
finish is now kept and joined with the next read. The rest is waited for up
to `seqWait` (40 ms), by a read in the background so the wait can end; it
is there at once after a full buffer, and only when nothing comes is what
was kept read as it is, so a lone ESC is still the Esc key. A read that
ends on a whole message waits for nothing. An OSC, DCS or APC string, such
as a late answer to the background colour question, is one message and not
keys; focus reports are read anywhere in a read, not only alone; the SGR
mouse pattern matches only at the start of a report; ESC ESC and the start
of a sequence with no alt form in the table (a mouse, focus or cursor
report, an OSC string, a paste) is the Esc key and then that sequence, not
alt+esc and letters, so Esc pressed while momentum scrolling still sends
wheel reports, or just before the window loses focus, is the Esc key; and
unknown sequences keep copies of their bytes, as reads now go on in the
background. When the
input ends, what was kept is read as it is. `wheelpile_test.go` is Kyro's
test for it; a rest that comes after the wait reads as the two parts would
each on their own, the start as Esc, alt+[ or alt+] and letters and the rest
as letters, and Kyro's input box guard (`internal/tui/seqguard.go`) is
built on that. The Windows console path reads records, not bytes.
bubbletea's `initInput` turns on VT input, but the console reader's
`prepareConsole` then sets the input mode to the window, extended and mouse
flags only, which drops it, so the console hands the mouse over as mouse
records and nothing can be cut. That depends on `prepareConsole` building
the mode from 0: a release that adds its flags to the mode already set
would turn VT input back on, and the console would then send the mouse as
escape sequences in key records, one character each, which this path reads
as keys and does not join. Input that is not the console takes the byte
path above.

Lines measured and cut as terminals draw them (`cells.go`,
`standard_renderer.go`). Terminals do not agree on every character's width:
most count character by character (a family emoji is as wide as its parts,
a spacing vowel sign takes a cell), some draw a cluster as one character,
and in most VS16 makes the narrow character before it wide, wherever it
is in a joined emoji. A line the terminal draws
wider than it was measured wraps, and on the alternate screen that scrolls
the window under the renderer, which then never writes the rows that did
not change again. `CellWidth` is the widest of those measures, `CutCells`
cuts the end off a line by it (dropping a move to a column after the cut), `LastCells` keeps the end of a line by it
(in one pass, so a long line costs no more than reading it twice) and
`Uneven` says when terminals disagree; `CellRange` gives both in one pass.
The renderer measures each line once (again only when it cuts it), cuts it
by `CellWidth`, clears the row first for an uneven line (it may end
short of where it was measured to), and lets nothing through that moves the
cursor off its row or back along it, erases what it drew or prints what
was not measured: of the escape sequences only colours, a move to the
column of the same row the line has reached by `CellWidth` (CHA), an erase
from the cursor to the row's end (EL with no parameter or 0) and the OSC
133 and 8 marks that end stay (one with no end would take the rest of the frame
into it; one ended by U+009C is ended by ESC \ instead, which every
terminal reads as its end); control characters and C1 controls go, and
bytes that are not UTF-8 become U+FFFD, as terminals draw them. On the
normal screen, the rows the view took are erased before lines printed above
it are written over them, so a printed line drawn shorter than measured, or
one that wraps, leaves nothing of the view beside or under it. On the
alternate screen, rows left over from a taller frame are erased from the
row under the frame, never from the cursor: after a line that fills its row
the cursor is still on its last cell, which an erase from there would take.
Kyro measures its screen with the same functions. `setWindowTitle` writes under the renderer's lock, and
`Raw` (a command, and a method of the program for any goroutine) writes a
sequence that draws nothing between two frames.

Frames drawn in full (`paint.go`). A view holding `PaintAll` is drawn in
full: the terminal's colours, character set, scrolling region and origin
mode set back, then every row written again, whatever the renderer believes
the screen shows; the mark is kept until the next frame. `WithSyncOutput`
draws every frame in synchronised output (mode 2026), for a terminal that
says it has it, so a frame drawn in full never flickers.

Pictures (`picture.go`, `standard_renderer.go`). A printed line made by
`PictureLine` carries a sequence that draws a picture (iTerm2's inline
images, sixel) or draws nothing but must come before the lines after it (a
Kitty picture sent ahead of its placeholder cells). On the normal screen the
renderer writes it where the line goes, into rows kept for it: blank rows
first, then the cursor back to the first, saved, the picture drawn, the
cursor put back and moved under the rows, and those rows count in
`FillWindow`. It keeps at most the window's height less one, so the first
row is still on the screen when the cursor goes back up to it. A frame may
carry such marks with no rows too: they are taken out of it and written
ahead of the next frame on the alternate screen, never before that screen
is up, and dropped when it is left. Anywhere else the mark is an escape
sequence `screenLine` drops. `picture_test.go` is Kyro's test for it.

`Frames` (`frames.go`) is the renderer without a program: tests draw views
through it one frame at a time. `cells_test.go` is Kyro's test for
`LastCells`, and `fill_test.go` and `paint_test.go` are Kyro's tests for the
renderer; `internal/tui/drift_test.go` replays whole
sessions through it into a model of a terminal.

To update: copy the new release here, delete `tea_init.go` and the tests, put
these changes and Kyro's tests back, and change the version in this note.
