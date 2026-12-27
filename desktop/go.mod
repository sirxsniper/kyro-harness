module github.com/sirxsniper/kyro-harness/desktop

go 1.27.4

require (
	github.com/sirxsniper/kyro-harness v0.0.0-00010101000000-000000000000
	github.com/wailsapp/wails/v3 v3.2.0
	golang.org/x/sys v0.50.0
)

require (
	git.sr.ht/~jackmordaunt/go-toast/v2 v2.0.3 // indirect
	github.com/coder/websocket v1.8.14 // indirect
	github.com/ebitengine/purego v0.11.3 // indirect
	github.com/go-ole/go-ole v1.3.0 // indirect
	github.com/godbus/dbus/v5 v5.2.2 // indirect
	golang.org/x/term v0.48.0 // indirect
)

// The engine is this repository's own module, one folder up; its
// replacement of bubbletea is repeated here, as a module's replace
// directives count only in the main module.
replace (
	github.com/charmbracelet/bubbletea => ../third_party/bubbletea
	github.com/sirxsniper/kyro-harness => ../
)
