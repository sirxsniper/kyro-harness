# Bubble Tea v1.3.10, patched for Kyro

A copy of github.com/charmbracelet/bubbletea v1.3.10 (MIT, see LICENSE)
with one file removed, `tea_init.go`, and these changes: `FillWindow`, the
hang-up signal, the Shift+Enter keys, and Windows pastes.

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

To update: copy the new release here, delete `tea_init.go` and the tests, put
these changes and Kyro's tests back, and change the version in this note.
