// Package ui is Kyro Desktop's backend in the UI process: the one service
// the frontend calls (Desktop, which implements api.Backend), the session
// cores it starts and relays, and the window's own files. It never runs the
// agent itself: every session is a core of its own (coreproc), so the
// engine behaves exactly as in Kyro Code, one session per process.
package ui

import (
	"context"
	"errors"
	"os"
	"runtime"
	"sync"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/sirxsniper/kyro-harness/desktop/internal/api"
	"github.com/sirxsniper/kyro-harness/internal/version"
)

// Version is the app's version, set at release time with -ldflags
// "-X github.com/sirxsniper/kyro-harness/desktop/internal/ui.Version=v0.1.0".
var Version = "0.1.0-dev"

// errNotYet is the answer of a method the next phase builds
// (docs/desktop/PLAN.md names who).
var errNotYet = errors.New("not built yet")

// Desktop is the service the frontend calls.
type Desktop struct {
	app   *application.App
	win   *application.WebviewWindow
	Paths Paths
	prefs *Prefs

	mu       sync.Mutex
	sessions map[string]*session
	next     int
	open     api.OpenEvent // what to show at boot (a folder from the command line)
	quitting bool
}

var _ api.Backend = (*Desktop)(nil)

// New is the service, its folders made and its prefs read.
func New(p Paths) *Desktop {
	p.Make()
	return &Desktop{Paths: p, prefs: LoadPrefs(p.Own), sessions: map[string]*session{}}
}

// Every exported method of Desktop is the frontend's to call (Wails binds
// them all): the wiring main.go needs is in package functions instead.

// Bind gives the service its app and window, once both are made.
func Bind(d *Desktop, app *application.App, win *application.WebviewWindow) {
	d.app, d.win = app, win
}

// PrefsOf are the window's prefs as read at start.
func PrefsOf(d *Desktop) api.Prefs { return d.prefs.Get() }

// ShowAtBoot names a folder to open as the window starts.
func ShowAtBoot(d *Desktop, o api.OpenEvent) {
	d.mu.Lock()
	d.open = o
	d.mu.Unlock()
}

// ServiceShutdown ends every session as the app closes (Wails calls it).
func (d *Desktop) ServiceShutdown() error {
	d.stopAll()
	d.prefs.Flush()
	return nil
}

func (d *Desktop) emit(name string, data any) {
	if d.app != nil {
		d.app.Event.Emit(name, data)
	}
}

// Boot is the frontend's first call.
func (d *Desktop) Boot() (api.BootInfo, error) {
	d.mu.Lock()
	open := d.open
	d.open = api.OpenEvent{}
	d.mu.Unlock()
	projects, _ := d.Projects()
	sessions, _ := d.Sessions()
	info := api.BootInfo{
		App: api.AppInfo{Name: "Kyro Desktop", Version: Version, CoreVersion: version.Version, Platform: runtime.GOOS,
			Home: d.Paths.Home, Dev: isDev(), Isolated: d.Paths.Isolated},
		Prefs: d.prefs.Get(), Window: d.windowInfo(), Projects: projects, Sessions: sessions,
		FirstRun: len(projects) == 0, Open: open,
	}
	return info, nil
}

// isDev reports a development build (KYRO_DESKTOP_DEV=1 or a dev version).
func isDev() bool { return os.Getenv("KYRO_DESKTOP_DEV") == "1" || Version == "0.1.0-dev" }

// SetPrefs changes the window's prefs.
func (d *Desktop) SetPrefs(p api.PrefsPatch) (api.Prefs, error) {
	v := d.prefs.Change(func(v *api.Prefs) { p.Apply(v) })
	d.emit(api.EvPrefs, v)
	return v, nil
}

// KeepWindowPlace keeps where the window is (main.go calls it as the
// window moves and changes size).
func KeepWindowPlace(d *Desktop, w api.WindowPlace) {
	d.prefs.Change(func(v *api.Prefs) { v.Window = w })
}

func (d *Desktop) windowInfo() api.WindowInfo {
	if d.win == nil {
		return api.WindowInfo{}
	}
	return api.WindowInfo{Maximised: d.win.IsMaximised(), Fullscreen: d.win.IsFullscreen(), Focused: d.win.IsFocused()}
}

// Window acts on the window.
func (d *Desktop) Window(action string) (api.WindowInfo, error) {
	w := d.win
	if w == nil {
		return api.WindowInfo{}, errors.New("no window")
	}
	switch action {
	case "minimise":
		w.Minimise()
	case "maximise":
		w.Maximise()
	case "restore":
		w.UnMaximise()
	case "toggle":
		if w.IsMaximised() {
			w.UnMaximise()
		} else {
			w.Maximise()
		}
	case "fullscreen":
		w.ToggleFullscreen()
	case "close":
		w.Close()
	case "devtools":
		if !isDev() {
			return d.windowInfo(), errors.New("devtools are for development builds")
		}
		w.OpenDevTools()
	default:
		return d.windowInfo(), errors.New("unknown window action " + action)
	}
	return d.windowInfo(), nil
}

// Quit closes the app, every session ended as /exit ends it.
func (d *Desktop) Quit(force bool) (api.QuitResult, error) {
	if !force {
		if busy := d.busySessions(); len(busy) > 0 {
			return api.QuitResult{Working: busy}, nil
		}
	}
	d.mu.Lock()
	d.quitting = true
	d.mu.Unlock()
	go func() {
		d.stopAll()
		if d.app != nil {
			d.app.Quit()
		}
	}()
	return api.QuitResult{Quitting: true}, nil
}

// OpenExternal opens a web address in the default browser.
func (d *Desktop) OpenExternal(url string) error {
	if !safeURL(url) {
		return errors.New("only http, https and mailto addresses open")
	}
	if d.app == nil {
		return errors.New("no app")
	}
	return d.app.Browser.OpenURL(url)
}

// PickFolder asks for a folder.
func (d *Desktop) PickFolder(req api.PickRequest) (string, error) {
	if d.app == nil {
		return "", errors.New("no app")
	}
	dlg := d.app.Dialog.OpenFile().CanChooseDirectories(true).CanChooseFiles(false).CanCreateDirectories(true)
	if req.Title != "" {
		dlg.SetTitle(req.Title)
	}
	if req.Directory != "" {
		dlg.SetDirectory(req.Directory)
	}
	return dlg.PromptForSingleSelection()
}

// background is a context for work the window does not wait on.
func background() context.Context { return context.Background() }
