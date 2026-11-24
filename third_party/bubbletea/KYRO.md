# Bubble Tea v1.3.10, patched for Kyro

A copy of github.com/charmbracelet/bubbletea v1.3.10 (MIT, see LICENSE)
with one file removed, `tea_init.go`, and one addition, `FillWindow`.

The removed file: That file asked the terminal
for its background colour while the program loads, before any Kyro code runs;
a terminal that never answers held every start for five seconds and lost what
was typed meanwhile. Kyro asks once itself, with a short wait, just before
the screen starts (`internal/tui/termbg.go`).

One addition: `FillWindow` (`screen.go`, `standard_renderer.go`). It makes
the normal-screen output fill the window: what the window shows moves into the
scrollback, output starts on the top row, and blank lines above the view keep
its last line on the bottom row until the printed lines fill the window. The
renderer works the blank lines out when it draws, from the lines it is about
to print and the rows above the view, so the view never jumps or scrolls a
printed line away. A view can mark with `FillPoint` where the blank lines
go, so its live part sits under the printed lines and the rest at the bottom. `fill_test.go` is Kyro's test for it.

To update: copy the new release here, delete `tea_init.go` and the tests,
put `FillWindow` and `fill_test.go` back, and change the version in this note.
