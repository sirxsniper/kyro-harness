# Bubble Tea v1.3.10, patched for Kyro

A copy of github.com/charmbracelet/bubbletea v1.3.10 (MIT, see LICENSE)
with one file removed, `tea_init.go`, and these changes: `FillWindow`, the
hang-up signal, the Shift+Enter keys, Windows pastes, and escape sequences
cut between reads.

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
printed line away. A view can mark with `FillPoint` where the blank lines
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
`newline_keys_test.go` are Kyro's tests for these.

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

To update: copy the new release here, delete `tea_init.go` and the tests, put
these changes and Kyro's tests back, and change the version in this note.
