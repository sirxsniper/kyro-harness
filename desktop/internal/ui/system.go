package ui

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"

	"github.com/sirxsniper/kyro-harness/desktop/internal/api"
)

// The system's own things: files opened in their apps or the user's
// editor, the dialogs, the clipboard, writing in the editor, the
// notifications, the close button while sessions work, the tray.

// sysState is the system side's state.
type sysState struct {
	mu sync.Mutex
	// notifier shows a system notification (nil: none; main.go sets the
	// Windows one up).
	notifier func(session, title, body string) error
	tray     *application.SystemTray
	hidden   bool // the window is hidden, the sessions work in the background
	title    string
	taskbar  int // the taskbar's state shown now (taskbar.go)
}

// SetNotifier gives the service the system's notifications.
func SetNotifier(d *Desktop, f func(session, title, body string) error) {
	d.sys.mu.Lock()
	d.sys.notifier = f
	d.sys.mu.Unlock()
}

// NotificationClicked shows the session a notification was about.
func NotificationClicked(d *Desktop, session string) {
	d.showWindow()
	if session != "" {
		d.emit(api.EvOpen, api.OpenEvent{Session: session})
	}
}

// OpenPath opens a file or folder: in its app, in the user's editor at a
// line, or shown in the file manager. A program or script is never run:
// it is shown in the file manager instead.
func (d *Desktop) OpenPath(req api.OpenPathRequest) error {
	p := strings.TrimSpace(req.Path)
	if p == "" {
		return errors.New("no file given")
	}
	if !filepath.IsAbs(p) {
		if req.Root == "" || !filepath.IsAbs(req.Root) {
			return errors.New("a relative path needs its session's folder")
		}
		p = filepath.Join(req.Root, p)
	}
	p = filepath.Clean(p)
	st, err := os.Stat(p)
	if err != nil {
		return fmt.Errorf("%s is not there", p)
	}
	switch req.How {
	case "reveal":
		return reveal(p, st.IsDir())
	case "editor":
		if st.IsDir() {
			return d.openEditor(p, 0, true)
		}
		return d.openEditor(p, req.Line, false)
	case "", "default":
		if !st.IsDir() && runs(p) {
			return reveal(p, false) // a program opened is a program run: shown instead
		}
		return openDefault(p)
	}
	return errors.New("unknown way to open: " + req.How)
}

// runnable are the kinds of file the system runs when it opens them.
var runnable = map[string]bool{
	".exe": true, ".com": true, ".bat": true, ".cmd": true, ".ps1": true, ".psm1": true, ".vbs": true, ".vbe": true,
	".js": true, ".jse": true, ".wsf": true, ".wsh": true, ".msi": true, ".msp": true, ".scr": true, ".pif": true,
	".lnk": true, ".url": true, ".hta": true, ".cpl": true, ".jar": true, ".reg": true, ".appref-ms": true, ".application": true,
	".sh": true, ".app": true, ".desktop": true, ".appimage": true, ".run": true, ".msix": true, ".appx": true, ".appinstaller": true,
	".scf": true, ".inf": true, ".gadget": true, ".msc": true, ".py": true, ".pyw": true, ".library-ms": true, ".settingcontent-ms": true,
}

// macRunnable are what the Finder runs, installs or follows when it opens
// them, on a Mac only (Windows opens them as before): Terminal runs the
// first three, Automator the next two, the next five install something, a
// .mobileconfig starts a profile's install, and the Finder's link files
// open their address, which can be a program (file://).
var macRunnable = map[string]bool{
	".command": true, ".tool": true, ".terminal": true, ".workflow": true, ".action": true, ".pkg": true, ".mpkg": true,
	".prefpane": true, ".saver": true, ".kext": true, ".mobileconfig": true, ".webloc": true, ".inetloc": true, ".fileloc": true,
}

// runs reports a file the system would run rather than show.
func runs(p string) bool { return runsOn(p, runtime.GOOS) }

func runsOn(p, goos string) bool {
	ext := strings.ToLower(filepath.Ext(p))
	if runnable[ext] || goos == "darwin" && macRunnable[ext] {
		return true
	}
	if goos != "windows" {
		if st, err := os.Stat(p); err == nil && st.Mode()&0o111 != 0 {
			return true
		}
	}
	return false
}

// startHidden starts a program without a console window and without
// waiting for it.
func startHidden(name string, args ...string) error {
	cmd := exec.Command(name, args...)
	hideConsole(cmd)
	if err := cmd.Start(); err != nil {
		return err
	}
	go cmd.Wait()
	return nil
}

func reveal(p string, dir bool) error {
	switch runtime.GOOS {
	case "windows":
		if dir {
			return startHidden(explorer(), p)
		}
		// explorer takes /select,"path" as one argument written its way.
		cmd := exec.Command(explorer())
		setRawArgs(cmd, `/select,"`+p+`"`)
		if err := cmd.Start(); err != nil {
			return err
		}
		go cmd.Wait()
		return nil
	case "darwin":
		return startHidden(macOpen, "-R", p)
	}
	if !dir {
		p = filepath.Dir(p)
	}
	return startHidden("xdg-open", p)
}

func explorer() string {
	if w := os.Getenv("SystemRoot"); w != "" {
		return filepath.Join(w, "explorer.exe")
	}
	return `C:\Windows\explorer.exe`
}

func openDefault(p string) error {
	switch runtime.GOOS {
	case "windows":
		return shellOpen(p)
	case "darwin":
		return startHidden(macOpen, p)
	}
	return startHidden("xdg-open", p)
}

// macOpen is macOS's open, by its own path: never a program of that name
// that the user's PATH (the login shell's, loginpath_darwin.go) puts first.
const macOpen = "/usr/bin/open"

// editorKnown are the editors looked for, in order, when prefs.editor is
// not set: each with how it opens a file at a line.
var editorKnown = []struct {
	names []string // program names, on PATH or at the usual places
	line  func(file string, line int) []string
}{
	{[]string{"code"}, func(f string, l int) []string { return []string{"-g", f + ":" + strconv.Itoa(max(l, 1))} }},
	{[]string{"cursor"}, func(f string, l int) []string { return []string{"-g", f + ":" + strconv.Itoa(max(l, 1))} }},
	{[]string{"zed"}, func(f string, l int) []string { return []string{f + ":" + strconv.Itoa(max(l, 1))} }},
	{[]string{"notepad++"}, func(f string, l int) []string { return []string{"-n" + strconv.Itoa(max(l, 1)), f} }},
}

// editorPlaces are where the known editors install on Windows and macOS,
// by name.
func editorPlaces(name string) []string {
	if runtime.GOOS == "darwin" {
		home, _ := os.UserHomeDir()
		return macEditorPlaces(name, home)
	}
	local, prog, prog86 := os.Getenv("LOCALAPPDATA"), os.Getenv("ProgramFiles"), os.Getenv("ProgramFiles(x86)")
	switch name {
	case "code":
		return []string{filepath.Join(local, `Programs\Microsoft VS Code\bin\code.cmd`), filepath.Join(prog, `Microsoft VS Code\bin\code.cmd`)}
	case "cursor":
		return []string{filepath.Join(local, `Programs\cursor\resources\app\bin\cursor.cmd`)}
	case "zed":
		return []string{filepath.Join(local, `Programs\Zed\zed.exe`), filepath.Join(local, `Programs\Zed\bin\zed.exe`)}
	case "notepad++":
		return []string{filepath.Join(prog, `Notepad++\notepad++.exe`), filepath.Join(prog86, `Notepad++\notepad++.exe`)}
	}
	return nil
}

// macEditorPlaces are the known editors' command line programs inside
// their apps, in /Applications or ~/Applications: there when the editor's
// "Install the shell command" was never run.
func macEditorPlaces(name, home string) []string {
	var in string
	switch name {
	case "code":
		in = "Visual Studio Code.app/Contents/Resources/app/bin/code"
	case "cursor":
		in = "Cursor.app/Contents/Resources/app/bin/cursor"
	case "zed":
		in = "Zed.app/Contents/MacOS/cli"
	default:
		return nil
	}
	places := []string{"/Applications/" + in}
	if home != "" {
		places = append(places, home+"/Applications/"+in)
	}
	return places
}

// findEditor is the first known editor on this computer: its program and
// how it takes a file at a line.
func findEditor() (string, func(string, int) []string) {
	for _, e := range editorKnown {
		for _, n := range e.names {
			if p, err := exec.LookPath(n); err == nil {
				return p, e.line
			}
			if runtime.GOOS == "windows" || runtime.GOOS == "darwin" {
				for _, p := range editorPlaces(n) {
					if _, err := os.Stat(p); err == nil {
						return p, e.line
					}
				}
			}
		}
	}
	return "", nil
}

// openEditor opens a file at a line (or a folder) in the user's editor:
// prefs.editor, else the first known editor, else the file's own app (or
// Notepad, on macOS TextEdit, for a program or script, which is never run,
// and for a settings or notes file, which often has no app of its own:
// KYRO.md, settings.json).
func (d *Desktop) openEditor(p string, line int, dir bool) error {
	if tmpl := strings.TrimSpace(d.prefs.Get().Editor); tmpl != "" {
		args := splitCommand(tmpl)
		if len(args) > 0 {
			hasFile := false
			for i, a := range args {
				if strings.Contains(a, "{file}") {
					hasFile = true
				}
				a = strings.ReplaceAll(a, "{file}", p)
				args[i] = strings.ReplaceAll(a, "{line}", strconv.Itoa(max(line, 1)))
			}
			if !hasFile {
				args = append(args, p)
			}
			return startHidden(args[0], args[1:]...)
		}
	}
	if prog, at := findEditor(); prog != "" {
		if dir {
			return startHidden(prog, p)
		}
		return startHidden(prog, at(p, line)...)
	}
	if dir {
		return reveal(p, true)
	}
	if runs(p) || runtime.GOOS != "windows" && line > 0 || plainText[strings.ToLower(filepath.Ext(p))] {
		if runtime.GOOS == "windows" {
			return startHidden(notepad(), p)
		}
		if runtime.GOOS == "darwin" {
			return startHidden(macOpen, "-t", p) // the default text editor (TextEdit)
		}
	}
	return openDefault(p)
}

// plainText are the kinds of file the engine keeps its settings and notes
// in, which Windows often opens with no app of its own.
var plainText = map[string]bool{".md": true, ".json": true, ".jsonl": true, ".txt": true, ".toml": true, ".yaml": true, ".yml": true, ".ini": true, ".log": true}

func notepad() string {
	if w := os.Getenv("SystemRoot"); w != "" {
		return filepath.Join(w, "notepad.exe")
	}
	return "notepad.exe"
}

// splitCommand splits a command line into words, keeping "quoted words"
// whole.
func splitCommand(s string) []string {
	var out []string
	var b strings.Builder
	quoted, any := false, false
	for _, r := range s {
		switch {
		case r == '"':
			quoted, any = !quoted, true
		case (r == ' ' || r == '\t') && !quoted:
			if any {
				out = append(out, b.String())
				b.Reset()
				any = false
			}
		default:
			b.WriteRune(r)
			any = true
		}
	}
	if any {
		out = append(out, b.String())
	}
	return out
}

// PickFiles asks for files.
func (d *Desktop) PickFiles(ctx context.Context, req api.PickRequest) ([]string, error) {
	if d.app == nil {
		return nil, errors.New("no app")
	}
	dlg := d.app.Dialog.OpenFile().CanChooseFiles(true).CanChooseDirectories(false)
	if w := d.callerWindow(ctx); w != nil {
		dlg.AttachToWindow(w)
	}
	if req.Title != "" {
		dlg.SetTitle(req.Title)
	}
	if req.Directory != "" {
		dlg.SetDirectory(req.Directory)
	}
	for _, f := range req.Filters {
		dlg.AddFilter(f.Name, f.Pattern)
	}
	if req.Multiple {
		out, err := dlg.PromptForMultipleSelection()
		if out == nil {
			out = []string{}
		}
		return out, err
	}
	one, err := dlg.PromptForSingleSelection()
	if one == "" {
		return []string{}, err
	}
	return []string{one}, err
}

// PickSave asks where to save a file.
func (d *Desktop) PickSave(ctx context.Context, req api.PickRequest) (string, error) {
	if d.app == nil {
		return "", errors.New("no app")
	}
	dlg := d.app.Dialog.SaveFile().CanCreateDirectories(true)
	if w := d.callerWindow(ctx); w != nil {
		dlg.AttachToWindow(w)
	}
	if req.Directory != "" {
		dlg.SetDirectory(req.Directory)
	}
	if req.Filename != "" {
		dlg.SetFilename(req.Filename)
	}
	if req.Title != "" {
		dlg.SetMessage(req.Title)
	}
	for _, f := range req.Filters {
		dlg.AddFilter(f.Name, f.Pattern)
	}
	return dlg.PromptForSingleSelection()
}

// ClipboardWrite puts text on the clipboard.
func (d *Desktop) ClipboardWrite(text string) error {
	if d.app == nil {
		return errors.New("no app")
	}
	if !d.app.Clipboard.SetText(text) {
		return errors.New("the clipboard could not be written")
	}
	return nil
}

// editWait is the longest EditText waits for the editor.
const editWait = 6 * time.Hour

// EditText opens text in the user's editor and returns it as saved when
// the editor closes: $VISUAL or $EDITOR as the terminal's, else Notepad on
// Windows. An editor that returns at once (one already open takes the
// file) is waited for until the file stops changing and is closed.
func (d *Desktop) EditText(text string) (string, error) {
	dir := filepath.Join(d.Paths.Attach, "edit")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return text, err
	}
	p := filepath.Join(dir, "message-"+strconv.FormatInt(time.Now().UnixNano(), 36)+".md")
	if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
		return text, err
	}
	defer os.Remove(p)
	args := editorCommand()
	cmd := exec.Command(args[0], append(args[1:], p)...)
	if filepath.Base(args[0]) != "notepad.exe" {
		hideConsole(cmd)
	}
	ctx, cancel := context.WithTimeout(context.Background(), editWait)
	defer cancel()
	if err := cmd.Start(); err != nil {
		return text, fmt.Errorf("the editor could not start: %w", err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case <-done:
	case <-ctx.Done():
		cmd.Process.Kill()
		return text, errors.New("the editor was open too long")
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return text, err
	}
	return strings.TrimRight(strings.ReplaceAll(string(b), "\r\n", "\n"), "\n"), nil
}

// editorCommand is the editor EditText waits on.
func editorCommand() []string {
	for _, v := range []string{"VISUAL", "EDITOR"} {
		if e := strings.TrimSpace(os.Getenv(v)); e != "" {
			if args := splitCommand(e); len(args) > 0 {
				if base := strings.ToLower(filepath.Base(args[0])); (base == "code" || base == "code.cmd" || base == "cursor" || base == "cursor.cmd") && !hasWait(args) {
					args = append(args, "--wait")
				}
				return args
			}
		}
	}
	if runtime.GOOS == "windows" {
		return []string{notepad()}
	}
	if runtime.GOOS == "darwin" {
		return macEditor()
	}
	return []string{"xdg-open"}
}

// macEditor is EditText's editor on a Mac without $VISUAL or $EDITOR:
// TextEdit itself (-e, never another default text app, which -n would start
// a second copy of), one of its own (-n), waited on until it quits (-W); the
// composer says to save and quit it (Cmd Q).
func macEditor() []string { return []string{macOpen, "-W", "-n", "-e"} }

func hasWait(args []string) bool {
	for _, a := range args {
		if a == "--wait" || a == "-w" {
			return true
		}
	}
	return false
}

// notify shows a session's call as the system's notification, by
// prefs.notify: always, background (only while no window of the app is in
// front, the default) or never.
func (d *Desktop) notify(session, title, body string) {
	switch d.prefs.Get().Notify {
	case "never":
		return
	case "background":
		if d.anyFocused() {
			return
		}
	}
	d.sys.mu.Lock()
	f := d.sys.notifier
	d.sys.mu.Unlock()
	if f == nil {
		return
	}
	if err := f(session, title, body); err != nil {
		d.log.warn("a notification could not be shown: %v", err)
	}
}

// anyFocused: a window of the app is in front.
func (d *Desktop) anyFocused() bool {
	d.mu.Lock()
	wins := append([]*application.WebviewWindow(nil), d.wins...)
	d.mu.Unlock()
	for _, w := range wins {
		if w.IsVisible() && w.IsFocused() && !w.IsMinimised() {
			return true
		}
	}
	return false
}

// showWindow brings the main window to the front (from the tray too).
func (d *Desktop) showWindow() {
	w := d.win
	if w == nil {
		return
	}
	d.sys.mu.Lock()
	d.sys.hidden = false
	tray := d.sys.tray
	d.sys.tray = nil
	d.sys.mu.Unlock()
	if tray != nil {
		tray.Destroy()
	}
	w.Show()
	w.Restore()
	w.Focus()
}

// watchWindow handles a window's closing: another window closes as it is;
// the last one, while sessions work, does what prefs.closeWhileWorking
// says (ask the frontend, keep working in the background, or stop them).
func (d *Desktop) watchWindow(w *application.WebviewWindow) {
	w.RegisterHook(events.Common.WindowClosing, func(e *application.WindowEvent) {
		d.mu.Lock()
		quitting := d.quitting
		others := 0
		for _, o := range d.wins {
			if o != w && o.IsVisible() {
				others++
			}
		}
		d.mu.Unlock()
		if quitting || others > 0 {
			d.dropWindow(w)
			return
		}
		working := d.busySessions()
		if len(working) == 0 {
			d.quitNow()
			e.Cancel() // the sessions end first, then the app (quitNow)
			return
		}
		switch d.prefs.Get().CloseWhileWorking {
		case "stop":
			d.quitNow()
			e.Cancel()
		case "background":
			e.Cancel()
			d.toBackground()
		default: // ask
			e.Cancel()
			info := d.windowInfo(w)
			info.Closing, info.Working = true, working
			d.emit(api.EvWindow, info)
		}
	})
	w.OnWindowEvent(events.Common.WindowFocus, func(*application.WindowEvent) { d.emit(api.EvWindow, d.windowInfo(w)) })
	w.OnWindowEvent(events.Common.WindowLostFocus, func(*application.WindowEvent) { d.emit(api.EvWindow, d.windowInfo(w)) })
	w.OnWindowEvent(events.Common.WindowMaximise, func(*application.WindowEvent) { d.emit(api.EvWindow, d.windowInfo(w)) })
	w.OnWindowEvent(events.Common.WindowUnMaximise, func(*application.WindowEvent) { d.emit(api.EvWindow, d.windowInfo(w)) })
	// Full screen (a Mac's green button): the title bar gives the traffic
	// lights' room back while they are away.
	w.OnWindowEvent(events.Common.WindowFullscreen, func(*application.WindowEvent) { d.emit(api.EvWindow, d.windowInfo(w)) })
	w.OnWindowEvent(events.Common.WindowUnFullscreen, func(*application.WindowEvent) { d.emit(api.EvWindow, d.windowInfo(w)) })
	// Minimised, hidden to the tray or back: the sessions the user looks at
	// are told, so their alerts call while nobody sees them and their
	// sampling and frames slow down.
	for _, ev := range []events.WindowEventType{events.Common.WindowMinimise, events.Common.WindowUnMinimise, events.Common.WindowRestore, events.Common.WindowHide, events.Common.WindowShow} {
		w.OnWindowEvent(ev, func(*application.WindowEvent) {
			d.emit(api.EvWindow, d.windowInfo(w))
			d.windowsShown(d.anyWindowShown())
		})
	}
}

// anyWindowShown reports whether one of the app's windows can be seen:
// shown and not minimised.
func (d *Desktop) anyWindowShown() bool {
	d.mu.Lock()
	wins := append([]*application.WebviewWindow(nil), d.wins...)
	d.mu.Unlock()
	for _, w := range wins {
		if w.IsVisible() && !w.IsMinimised() {
			return true
		}
	}
	return false
}

// dropWindow forgets a closed window (never the main one).
func (d *Desktop) dropWindow(w *application.WebviewWindow) {
	d.mu.Lock()
	defer d.mu.Unlock()
	for i, o := range d.wins {
		if o == w && i > 0 {
			d.wins = append(d.wins[:i], d.wins[i+1:]...)
			return
		}
	}
}

// toBackground hides the windows and keeps the sessions working, with a
// tray icon to show the window again or quit.
func (d *Desktop) toBackground() {
	if d.app == nil {
		return
	}
	d.sys.mu.Lock()
	d.sys.hidden = true
	have := d.sys.tray != nil
	d.sys.mu.Unlock()
	if !have {
		tray := d.app.SystemTray.New()
		if runtime.GOOS == "darwin" && trayTemplate != nil {
			tray.SetTemplateIcon(trayTemplate) // the menu bar's own colour
		} else {
			tray.SetIcon(trayIcon)
		}
		tray.SetTooltip("Kyro Desktop: sessions working")
		menu := d.app.NewMenu()
		menu.Add("Show Kyro Desktop").OnClick(func(*application.Context) { d.showWindow() })
		menu.AddSeparator()
		menu.Add("Quit").OnClick(func(*application.Context) { d.quitNow() })
		tray.SetMenu(menu)
		tray.OnClick(d.showWindow)
		d.sys.mu.Lock()
		d.sys.tray = tray
		d.sys.mu.Unlock()
		tray.Run()
	}
	d.mu.Lock()
	wins := append([]*application.WebviewWindow(nil), d.wins...)
	d.mu.Unlock()
	for _, w := range wins {
		w.Hide()
	}
}

// trayIcon is the tray's icon (main.go gives the app's).
var trayIcon []byte

// SetTrayIcon gives the tray its icon.
func SetTrayIcon(b []byte) { trayIcon = b }

// trayTemplate is a Mac's menu bar icon, a template image (main's
// tray_darwin.go gives it).
var trayTemplate []byte

// SetTrayTemplate gives the Mac's menu bar its icon.
func SetTrayTemplate(b []byte) { trayTemplate = b }

// sysShutdown takes the tray away as the app ends.
func (d *Desktop) sysShutdown() {
	d.sys.mu.Lock()
	tray := d.sys.tray
	d.sys.tray = nil
	d.sys.mu.Unlock()
	if tray != nil {
		tray.Destroy()
	}
}

// safeURL reports an address OpenExternal may open: http, https or mailto.
func safeURL(s string) bool {
	u, err := url.Parse(strings.TrimSpace(s))
	if err != nil {
		return false
	}
	switch u.Scheme {
	case "http", "https":
		return u.Host != ""
	case "mailto":
		return u.Opaque != ""
	}
	return false
}
