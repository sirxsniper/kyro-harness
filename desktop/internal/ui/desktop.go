// Package ui is Kyro Desktop's backend in the UI process: the one service
// the frontend calls (Desktop, which implements api.Backend), the session
// cores it starts and relays, and the window's own files. It never runs the
// agent itself: every session is a core of its own (coreproc), so the
// engine behaves exactly as in Kyro Code, one session per process.
package ui

import (
	"context"
	"errors"
	"net/url"
	"os"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/sirxsniper/kyro-harness/desktop/internal/api"
	"github.com/sirxsniper/kyro-harness/internal/product"
	"github.com/sirxsniper/kyro-harness/internal/version"
)

// devVersion is a development build's version: the release being made, -dev.
const devVersion = "0.1.5-dev"

// Version is the app's version, set at release time with -ldflags
// "-X github.com/sirxsniper/kyro-harness/desktop/internal/ui.Version=0.1.5".
var Version = devVersion

// Desktop is the service the frontend calls.
type Desktop struct {
	app   *application.App
	win   *application.WebviewWindow // the main window
	Paths Paths
	prefs *Prefs
	log   *appLog

	projects *projects
	convs    *convCache

	// Window options for another window (Window("new")), and the windows
	// open now, the main one first.
	newWindow func() *application.WebviewWindow
	wins      []*application.WebviewWindow

	mu       sync.Mutex
	sessions map[string]*session
	next     int
	open     api.OpenEvent // what to show at boot (a folder from the command line)
	quitting bool
	shown    bool // a window of the app can be seen (windowsShown)
	// onScreen is the session the user looked at last: the window shows
	// it, also while it is in the background (the title names it).
	onScreen string

	sys sysState // notifications, title, taskbar, tray (system.go, title.go)
	// toolHook answers the engine's requests in tests (nil: the core's
	// program does, tool.go).
	toolHook func(req map[string]any, out any) error
	// emitHook sees the events sent to the frontend in tests (no window).
	emitHook func(name string, data any)
	upd      *updater // Kyro Desktop's own updates (updates.go)
	stop     chan struct{}
}

var _ api.Backend = (*Desktop)(nil)

// New is the service, its folders made and its prefs read.
func New(p Paths) *Desktop {
	p.Make()
	d := &Desktop{Paths: p, prefs: LoadPrefs(p.Own), sessions: map[string]*session{},
		projects: loadProjects(p.Own), stop: make(chan struct{}), shown: true}
	d.convs = loadConvCache(p.Own, p.Home, func(files []string) ([]convRead, error) {
		var out []convRead
		err := d.runTool(map[string]any{"op": "conversations", "files": files}, &out)
		return out, err
	})
	d.log = openAppLog(p.Logs)
	d.upd = newUpdater(d)
	// A Mac app started from the Finder: which PATH the sessions got
	// (loginpath_darwin.go), once the login shell has answered or given up.
	go func() {
		switch level, note := loginPathNote(12 * time.Second); level {
		case "WARN":
			d.log.warn("%s", note)
		case "INFO":
			d.log.info("%s", note)
		}
	}()
	return d
}

// Every exported method of Desktop is the frontend's to call (Wails binds
// them all): the wiring main.go needs is in package functions instead.

// Bind gives the service its app and main window, once both are made, and
// starts what runs beside the window: the idle sessions' check, the
// clean-up of old logs and files, the update check. another makes one more
// window (Window "new").
func Bind(d *Desktop, app *application.App, win *application.WebviewWindow, another func() *application.WebviewWindow) {
	d.app, d.win, d.newWindow = app, win, another
	d.mu.Lock()
	d.wins = []*application.WebviewWindow{win}
	d.mu.Unlock()
	d.watchWindow(win)
	go d.housekeeping()
	d.upd.start()
}

// PrefsOf are the window's prefs as read at start.
func PrefsOf(d *Desktop) api.Prefs { return d.prefs.Get() }

// ShowAtBoot names a folder to open as the window starts.
func ShowAtBoot(d *Desktop, o api.OpenEvent) {
	d.mu.Lock()
	d.open = o
	d.mu.Unlock()
}

// OpenFromSecond takes a second launch's request: the window comes to the
// front and shows the folder it named (kd:open), or quits with --quit.
func OpenFromSecond(d *Desktop, folder string) {
	d.showWindow()
	if folder != "" {
		d.emit(api.EvOpen, api.OpenEvent{Folder: folder})
	}
}

// ServiceShutdown ends every session as the app closes (Wails calls it).
func (d *Desktop) ServiceShutdown() error {
	select {
	case <-d.stop:
	default:
		close(d.stop)
	}
	d.stopAll()
	d.prefs.Flush()
	d.convs.flush()
	d.sysShutdown()
	d.log.close()
	return nil
}

func (d *Desktop) emit(name string, data any) {
	if d.emitHook != nil {
		d.emitHook(name, data)
	}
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
		App: api.AppInfo{Name: product.KyroDesktop.Name, Version: Version, CoreVersion: version.Version, Platform: runtime.GOOS,
			Home: d.Paths.Home, Dev: isDev(), Isolated: d.Paths.Isolated, Portable: d.Paths.Portable, Browser: findBrowser(d.Paths.Env)},
		Prefs: d.prefs.Get(), Window: d.windowInfo(nil), Projects: projects, Sessions: sessions,
		FirstRun: len(projects) == 0, Open: open,
	}
	// A page that calls here has loaded and reaches the app (macos-build.yml's
	// start of the app waits for this line).
	d.log.info("a window's page started (Kyro Desktop %s on %s/%s)", Version, runtime.GOOS, runtime.GOARCH)
	return info, nil
}

// isDev reports a development build (KYRO_DESKTOP_DEV=1 or a dev version).
func isDev() bool { return os.Getenv("KYRO_DESKTOP_DEV") == "1" || Version == devVersion }

// SetPrefs changes the window's prefs.
func (d *Desktop) SetPrefs(p api.PrefsPatch) (api.Prefs, error) {
	v := d.prefs.Change(func(v *api.Prefs) { p.Apply(v) })
	d.emit(api.EvPrefs, v)
	if p.TaskbarProgress != nil {
		d.retitle() // the taskbar button shows or drops its progress now
	}
	return v, nil
}

// KeepWindowPlace keeps where the window is (main.go calls it as the
// window moves and changes size).
func KeepWindowPlace(d *Desktop, w api.WindowPlace) {
	d.prefs.Change(func(v *api.Prefs) { v.Window = w })
}

// callerWindow is the window a call came from (the main one when unknown).
func (d *Desktop) callerWindow(ctx context.Context) *application.WebviewWindow {
	if ctx != nil {
		if w, ok := ctx.Value(application.WindowKey).(*application.WebviewWindow); ok && w != nil {
			return w
		}
	}
	return d.win
}

func (d *Desktop) windowInfo(w *application.WebviewWindow) api.WindowInfo {
	if w == nil {
		w = d.win
	}
	if w == nil {
		return api.WindowInfo{}
	}
	return api.WindowInfo{Maximised: w.IsMaximised(), Fullscreen: w.IsFullscreen(), Focused: w.IsFocused(), Name: w.Name()}
}

// Window acts on the window it is called from.
func (d *Desktop) Window(ctx context.Context, action string) (api.WindowInfo, error) {
	w := d.callerWindow(ctx)
	if w == nil {
		return api.WindowInfo{}, errors.New("no window")
	}
	// "work:<session>": the work view of a running session in a window of its
	// own (design spec 8a, "Open in its own window").
	if id, ok := strings.CutPrefix(action, "work:"); ok {
		d.mu.Lock()
		_, running := d.sessions[id]
		d.mu.Unlock()
		if !running {
			return d.windowInfo(w), errors.New("no session " + id + " to show")
		}
		if d.newWindow == nil {
			return d.windowInfo(w), errors.New("no other window can be opened")
		}
		nw := d.newWindow()
		nw.SetURL("/?" + url.Values{"view": {"work"}, "session": {id}}.Encode())
		d.mu.Lock()
		d.wins = append(d.wins, nw)
		d.mu.Unlock()
		d.watchWindow(nw)
		return d.windowInfo(nw), nil
	}
	switch action {
	case "minimise":
		w.Minimise()
	case "maximise":
		w.Maximise()
	case "restore":
		// Back from minimised (shown and in front), else from fullscreen or
		// maximised to its place.
		if w.IsMinimised() {
			w.UnMinimise()
			w.Show()
			w.Focus()
		} else {
			w.Restore()
		}
	case "toggle":
		if w.IsMaximised() {
			w.UnMaximise()
		} else {
			w.Maximise()
		}
	case "fullscreen":
		w.ToggleFullscreen()
	case "close":
		w.Close() // the closing hook decides (closeWhileWorking) for the last window
	case "hide":
		d.toBackground()
	case "new":
		if d.newWindow == nil {
			return d.windowInfo(w), errors.New("no other window can be opened")
		}
		nw := d.newWindow()
		d.mu.Lock()
		d.wins = append(d.wins, nw)
		d.mu.Unlock()
		d.watchWindow(nw)
		return d.windowInfo(nw), nil
	case "devtools":
		if !isDev() {
			return d.windowInfo(w), errors.New("devtools are for development builds")
		}
		w.OpenDevTools()
	default:
		return d.windowInfo(w), errors.New("unknown window action " + action)
	}
	return d.windowInfo(w), nil
}

// Quit closes the app, every session ended as /exit ends it.
func (d *Desktop) Quit(force bool) (api.QuitResult, error) {
	if !force {
		if busy := d.busySessions(); len(busy) > 0 {
			return api.QuitResult{Working: busy}, nil
		}
	}
	d.quitNow()
	return api.QuitResult{Quitting: true}, nil
}

// ShouldQuit answers macOS's own Quit (the app menu's Quit Kyro Desktop and
// its Cmd Q, the Dock's Quit, logging out, a restart or a shutdown), which
// ends the app, its sessions with it: it does what closing the last window
// does. With no session working (or Settings › Closing while Kyro works on
// Stop) the app goes at once (true: NSTerminateNow), and Wails' cleanup runs
// ServiceShutdown first, which ends every session; a cancel there would stop
// a logout, restart or shutdown ("Kyro Desktop interrupted restart") only for
// the app to quit a moment later. With some working, the window asks (the
// frontend's question, shown if the window was hidden or minimised) and the
// system's Quit waits (false); quitNow's own Quit after the answer goes.
func ShouldQuit(d *Desktop) bool {
	d.mu.Lock()
	quitting := d.quitting
	d.mu.Unlock()
	if quitting {
		return true
	}
	working := d.busySessions()
	if len(working) == 0 || d.prefs.Get().CloseWhileWorking == "stop" {
		d.mu.Lock()
		d.quitting = true
		d.mu.Unlock()
		if d.upd != nil {
			d.upd.installOnQuit() // as quitNow: a downloaded version goes in now
		}
		return true
	}
	// Not on the caller's thread (the system's, waiting for the answer).
	go func() {
		d.sys.mu.Lock()
		hidden := d.sys.hidden
		d.sys.mu.Unlock()
		if hidden || d.win != nil && d.win.IsMinimised() {
			d.showWindow()
		}
		info := d.windowInfo(nil)
		info.Closing, info.Working = true, working
		d.emit(api.EvWindow, info)
	}()
	return false
}

// Reopen answers a click on the Dock's icon (macOS) while the window is in
// the background or minimised: it comes back as the tray's Show brings it,
// the tray's icon gone.
func Reopen(d *Desktop) {
	d.sys.mu.Lock()
	hidden := d.sys.hidden
	d.sys.mu.Unlock()
	if hidden || d.win != nil && d.win.IsMinimised() {
		d.showWindow()
	}
}

// quitNow ends every session and the app.
func (d *Desktop) quitNow() {
	d.mu.Lock()
	already := d.quitting
	d.quitting = true
	d.mu.Unlock()
	if already {
		return
	}
	go func() {
		d.stopAll()
		if d.upd != nil {
			d.upd.installOnQuit() // prefs.updates auto: a downloaded version goes in now
		}
		if d.app != nil {
			d.app.Quit()
		}
	}()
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
func (d *Desktop) PickFolder(ctx context.Context, req api.PickRequest) (string, error) {
	if d.app == nil {
		return "", errors.New("no app")
	}
	dlg := d.app.Dialog.OpenFile().CanChooseDirectories(true).CanChooseFiles(false).CanCreateDirectories(true)
	if w := d.callerWindow(ctx); w != nil {
		dlg.AttachToWindow(w)
	}
	if req.Title != "" {
		dlg.SetTitle(req.Title)
	}
	if req.Directory != "" {
		dlg.SetDirectory(req.Directory)
	}
	return dlg.PromptForSingleSelection()
}

// sid is a session's id from its number.
func sid(n int) string { return "s" + strconv.Itoa(n) }

// background is a context for work the window does not wait on.
func background() context.Context { return context.Background() }
