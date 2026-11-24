# Bubble Tea v1.3.10, patched for Kyro

An unchanged copy of github.com/charmbracelet/bubbletea v1.3.10 (MIT, see
LICENSE) with one file removed: `tea_init.go`. That file asked the terminal
for its background colour while the program loads, before any Kyro code runs;
a terminal that never answers held every start for five seconds and lost what
was typed meanwhile. Kyro asks once itself, with a short wait, just before
the screen starts (`internal/tui/termbg.go`).

To update: copy the new release here, delete `tea_init.go` and the tests,
and change the version in this note.
