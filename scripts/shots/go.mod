// The screenshot tools have dependencies of their own. This file keeps them
// out of Kyro's own build, vet and tests.
module github.com/sirxsniper/kyro-harness/scripts/shots

go 1.24.2

require (
	github.com/charmbracelet/x/ansi v0.11.6
	github.com/hinshun/vt10x v0.0.0-20220301184237-5011da428d02
)

require (
	github.com/clipperhouse/displaywidth v0.9.0 // indirect
	github.com/clipperhouse/stringish v0.1.1 // indirect
	github.com/clipperhouse/uax29/v2 v2.5.0 // indirect
	github.com/lucasb-eyer/go-colorful v1.3.0 // indirect
	github.com/mattn/go-runewidth v0.0.19 // indirect
)
