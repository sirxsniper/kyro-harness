package api

import "strings"

// BootInfo is what the window starts with.
type BootInfo struct {
	App      AppInfo       `json:"app"`
	Prefs    Prefs         `json:"prefs"`
	Window   WindowInfo    `json:"window"`
	Projects []Project     `json:"projects"`
	Sessions []SessionInfo `json:"sessions"`
	// FirstRun: no project was ever opened. The window shows its welcome
	// (choose a folder, offer the import).
	FirstRun bool `json:"firstRun"`
	// Open is a folder or session to show at once (the app was started
	// with a folder, or a notification was clicked); empty for none.
	Open OpenEvent `json:"open"`
}

// AppInfo is the app and where it keeps its things.
type AppInfo struct {
	Name        string `json:"name"`        // "Kyro Desktop"
	Version     string `json:"version"`     // the app's version
	CoreVersion string `json:"coreVersion"` // the engine's (its session cores')
	Platform    string `json:"platform"`    // windows, linux, darwin
	Home        string `json:"home"`        // the app's home folder
	Dev         bool   `json:"dev"`         // a development build (devtools allowed)
	// Isolated: the home folder came from $KYRO_DESKTOP_HOME (tests,
	// portable use).
	Isolated bool `json:"isolated"`
	// Portable: the portable app (its build, or a "portable" file beside
	// it), which never updates itself; its home is "Kyro Desktop Data"
	// beside it, unless Isolated.
	Portable bool `json:"portable"`
	// Browser is the browser screenshots use when prefs.browser names none,
	// found as the engine looks for it (Chrome, then Edge); "" when none.
	Browser string `json:"browser,omitempty"`
}

// Prefs are the window's own settings; the engine's are changed through
// its own /settings (the Settings page shows them).
type Prefs struct {
	// Theme: system (follows Windows), dark or light.
	Theme string `json:"theme"`
	// Palette: kyro, mono or ember (the terminal's themes, as the window
	// draws them), or own:<id>, a theme of the user's own or a plugin's
	// (themes.go).
	Palette string `json:"palette"`
	// Motion: full, reduced (also when the system asks for it) or off
	// (nothing moves; progress shows without motion).
	Motion string `json:"motion"`
	// FontSize is the conversation's text size in px (12-20).
	FontSize int `json:"fontSize"`
	// Density: comfortable or compact.
	Density string `json:"density"`
	// Thinking: how a reply's reasoning shows: collapsed, full or hidden.
	Thinking string `json:"thinking"`
	// Notify: when the app notifies: always, background (only when the
	// window is not in front, the default) or never.
	Notify string `json:"notify"`
	// CloseWhileWorking: what the close button does while a session works:
	// ask (the default), background (keep the sessions working, the window
	// hidden, a tray icon) or stop.
	CloseWhileWorking string `json:"closeWhileWorking"`
	// IdleSessionMinutes ends a session nobody looks at that has been idle
	// that long (its conversation is saved; opening it again resumes it);
	// 0 keeps them.
	IdleSessionMinutes int `json:"idleSessionMinutes"`
	// Sidebar and RightPanel: shown or not; RightTab: work, changes,
	// pictures or session.
	Sidebar    bool   `json:"sidebar"`
	RightPanel bool   `json:"rightPanel"`
	RightTab   string `json:"rightTab"`
	// SidebarWidth and RightWidth are their widths in px.
	SidebarWidth int `json:"sidebarWidth"`
	RightWidth   int `json:"rightWidth"`
	// Keys are the window's own key bindings: action -> keys, e.g.
	// "send": "Enter", "newline": "Shift+Enter" (CONTRACT.md lists the
	// actions). Missing ones take their defaults.
	Keys map[string]string `json:"keys"`
	// Editor is the command that opens a file at a line ("" finds one:
	// VS Code, Cursor, Zed, Notepad++, else the default app), with {file}
	// and {line}.
	Editor string `json:"editor"`
	// Updates: what the app does with a newer version of itself: notify
	// (tell me, the default), auto (download it in the background and
	// install it when the app quits) or off (look only when asked).
	Updates string `json:"updates"`
	// OnStart: what the window shows when it starts: reopen (the last
	// session, the default) or new (a new session in the last project).
	OnStart string `json:"onStart"`
	// Browser is the browser screenshots use, a program's path ("": the one
	// Kyro finds, Chrome, then Edge); sessions get it as KYRO_BROWSER.
	Browser string `json:"browser"`
	// Pictures: pictures show in the conversation (the default), or a line
	// of text each; PictureSize: small, medium (the default) or large.
	Pictures    bool   `json:"pictures"`
	PictureSize string `json:"pictureSize"`
	// TaskbarProgress: the taskbar button shows Kyro working and waiting
	// for you (the default).
	TaskbarProgress bool `json:"taskbarProgress"`
	// RemoteNewSessions turns remote control on in each new session once
	// it is ready (/remote-control); DeviceName is how this computer is
	// listed on the Kyro console ("": the engine's own, host and system),
	// given to sessions as KYRO_DEVICE_NAME.
	RemoteNewSessions bool   `json:"remoteNewSessions"`
	DeviceName        string `json:"deviceName"`
	// Window is where the window was, to open it there again.
	Window WindowPlace `json:"window"`
	// ImportDeclined: the Kyro Code import was declined.
	ImportDeclined bool `json:"importDeclined"`
}

// PrefsPatch is a change of some prefs: the fields set are changed.
type PrefsPatch struct {
	Theme              *string           `json:"theme,omitempty"`
	Palette            *string           `json:"palette,omitempty"`
	Motion             *string           `json:"motion,omitempty"`
	FontSize           *int              `json:"fontSize,omitempty"`
	Density            *string           `json:"density,omitempty"`
	Thinking           *string           `json:"thinking,omitempty"`
	Notify             *string           `json:"notify,omitempty"`
	CloseWhileWorking  *string           `json:"closeWhileWorking,omitempty"`
	IdleSessionMinutes *int              `json:"idleSessionMinutes,omitempty"`
	Sidebar            *bool             `json:"sidebar,omitempty"`
	RightPanel         *bool             `json:"rightPanel,omitempty"`
	RightTab           *string           `json:"rightTab,omitempty"`
	SidebarWidth       *int              `json:"sidebarWidth,omitempty"`
	RightWidth         *int              `json:"rightWidth,omitempty"`
	Keys               map[string]string `json:"keys,omitempty"`
	Editor             *string           `json:"editor,omitempty"`
	Updates            *string           `json:"updates,omitempty"`
	OnStart            *string           `json:"onStart,omitempty"`
	Browser            *string           `json:"browser,omitempty"`
	Pictures           *bool             `json:"pictures,omitempty"`
	PictureSize        *string           `json:"pictureSize,omitempty"`
	TaskbarProgress    *bool             `json:"taskbarProgress,omitempty"`
	RemoteNewSessions  *bool             `json:"remoteNewSessions,omitempty"`
	DeviceName         *string           `json:"deviceName,omitempty"`
}

// WindowPlace is the window's place and size, in screen pixels.
type WindowPlace struct {
	X         int  `json:"x"`
	Y         int  `json:"y"`
	Width     int  `json:"width"`
	Height    int  `json:"height"`
	Maximised bool `json:"maximised"`
	Known     bool `json:"known"` // false until the window was placed once
}

// WindowInfo is the window as it is now.
type WindowInfo struct {
	Maximised  bool `json:"maximised"`
	Fullscreen bool `json:"fullscreen"`
	Focused    bool `json:"focused"`
	// Name is the window's name: "main", or "window-2"… for another.
	Name string `json:"name,omitempty"`
	// Closing: the close button (or Alt F4) was pressed on the last window
	// while sessions work, with prefs.closeWhileWorking "ask": ask "Quit
	// anyway?", then quit(true), or window("hide") to keep them working.
	Closing bool          `json:"closing,omitempty"`
	Working []SessionInfo `json:"working,omitempty"`
}

// QuitResult is a quit refused while sessions work.
type QuitResult struct {
	Quitting bool          `json:"quitting"`
	Working  []SessionInfo `json:"working"` // the sessions that work or wait (when not quitting)
}

// OpenPathRequest opens a file or folder.
type OpenPathRequest struct {
	Path string `json:"path"`
	// How: default (its app), editor (at Line), reveal (in the file
	// manager).
	How  string `json:"how"`
	Line int    `json:"line,omitempty"`
	// Root is the session's folder a relative Path is in ("" for an
	// absolute one).
	Root string `json:"root,omitempty"`
}

// PickRequest is a file dialog.
type PickRequest struct {
	Title     string       `json:"title,omitempty"`
	Directory string       `json:"directory,omitempty"` // where it opens
	Filename  string       `json:"filename,omitempty"`  // PickSave's suggested name
	Filters   []FileFilter `json:"filters,omitempty"`
	Multiple  bool         `json:"multiple,omitempty"` // PickFiles: several
}

// SaveBlobRequest names a file of the session to save a copy of: its
// SHA-256 in the blob cache (/kd/blob/<sha>) and the name the dialog
// suggests.
type SaveBlobRequest struct {
	Blob string `json:"blob"`
	Name string `json:"name"`
}

// FileFilter is one choice of file types in a dialog.
type FileFilter struct {
	Name    string `json:"name"`    // "Pictures"
	Pattern string `json:"pattern"` // "*.png;*.jpg"
}

// UpdateInfo is the app's update state.
type UpdateInfo struct {
	Current   string `json:"current"`
	Latest    string `json:"latest,omitempty"`
	Available bool   `json:"available"`
	// State: idle, checking, downloading, ready (restart to use), failed,
	// off (a development or isolated build is never updated).
	State    string  `json:"state"`
	Progress float64 `json:"progress,omitempty"` // 0-1 while downloading
	Notes    string  `json:"notes,omitempty"`    // the release's notes (Markdown)
	Error    string  `json:"error,omitempty"`
	URL      string  `json:"url,omitempty"` // the release's page
}

// Pref values.
var (
	Themes             = []string{"system", "dark", "light"}
	Palettes           = []string{"kyro", "mono", "ember"}
	Motions            = []string{"full", "reduced", "off"}
	Densities          = []string{"comfortable", "compact"}
	ThinkingShows      = []string{"collapsed", "full", "hidden"}
	NotifyWhen         = []string{"background", "always", "never"}
	CloseWhileWorkings = []string{"ask", "background", "stop"}
	RightTabs          = []string{"work", "changes", "pictures", "session"}
	UpdateModes        = []string{"notify", "auto", "off"}
	OnStarts           = []string{"reopen", "new"}
	PictureSizes       = []string{"small", "medium", "large"}
)

// DefaultKeys are the window's key bindings before any change: the design
// spec's table (Settings, Keys). Toggles and the actions shared with Kyro
// Code keep the terminal's keys where the window has them (CONTRACT.md, Keys):
// Ctrl+O is the tool output (as in the terminal), Ctrl+Shift+O opens a
// folder.
var DefaultKeys = map[string]string{
	"send":          "Enter",
	"newline":       "Shift+Enter",
	"afterTurn":     "Tab",
	"takeBack":      "Alt+ArrowUp",
	"stop":          "Escape",
	"rewind":        "Escape Escape",
	"answerNow":     "Ctrl+S",
	"mode":          "Shift+Tab",
	"palette":       "Ctrl+K",
	"commands":      "Ctrl+Shift+P",
	"newSession":    "Ctrl+N",
	"newWindow":     "Ctrl+Shift+N",
	"openFolder":    "Ctrl+Shift+O",
	"toolOutput":    "Ctrl+O",
	"settings":      "Ctrl+,",
	"options":       "Ctrl+.",
	"attach":        "Ctrl+U",
	"context":       "Ctrl+I",
	"workView":      "Ctrl+E",
	"changes":       "Ctrl+D",
	"sessions":      "Ctrl+H",
	"search":        "Ctrl+F",
	"history":       "Ctrl+R",
	"sidebar":       "Ctrl+B",
	"rightPanel":    "Ctrl+Alt+B",
	"rightTab1":     "Ctrl+1",
	"rightTab2":     "Ctrl+2",
	"rightTab3":     "Ctrl+3",
	"rightTab4":     "Ctrl+4",
	"rename":        "F2",
	"help":          "Ctrl+/",
	"quit":          "Ctrl+Q",
	"editor":        "Ctrl+G",
	"thinking":      "Ctrl+T",
	"pastePicture":  "Ctrl+V",
	"prevMessage":   "Ctrl+ArrowUp",
	"nextMessage":   "Ctrl+ArrowDown",
	"undo":          "Ctrl+Z",
	"redo":          "Ctrl+Y",
	"copyLastReply": "Ctrl+Shift+C",
}

// DefaultPrefs are the prefs before any change.
func DefaultPrefs() Prefs {
	return Prefs{Theme: "system", Palette: "kyro", Motion: "full", FontSize: 14, Density: "comfortable", Thinking: "collapsed",
		Notify: "background", CloseWhileWorking: "ask", IdleSessionMinutes: 30, Sidebar: true, RightPanel: true, RightTab: "work", Updates: "notify",
		SidebarWidth: 264, RightWidth: 340, Keys: map[string]string{}, OnStart: "reopen", Pictures: true, PictureSize: "medium", TaskbarProgress: true}
}

// Normalise puts every pref in its range: an unknown value takes its
// default.
func (p *Prefs) Normalise() {
	d := DefaultPrefs()
	one := func(v *string, allowed []string, def string) {
		for _, a := range allowed {
			if *v == a {
				return
			}
		}
		*v = def
	}
	one(&p.Theme, Themes, d.Theme)
	if !OwnPalette.MatchString(p.Palette) {
		one(&p.Palette, Palettes, d.Palette)
	}
	one(&p.Motion, Motions, d.Motion)
	one(&p.Density, Densities, d.Density)
	one(&p.Thinking, ThinkingShows, d.Thinking)
	one(&p.Notify, NotifyWhen, d.Notify)
	one(&p.CloseWhileWorking, CloseWhileWorkings, d.CloseWhileWorking)
	one(&p.RightTab, RightTabs, d.RightTab)
	one(&p.Updates, UpdateModes, d.Updates)
	one(&p.OnStart, OnStarts, d.OnStart)
	one(&p.PictureSize, PictureSizes, d.PictureSize)
	p.FontSize = clamp(p.FontSize, 12, 20, d.FontSize)
	p.SidebarWidth = clamp(p.SidebarWidth, 200, 480, d.SidebarWidth)
	p.RightWidth = clamp(p.RightWidth, 260, 640, d.RightWidth)
	if p.IdleSessionMinutes < 0 {
		p.IdleSessionMinutes = 0
	}
	if p.Keys == nil {
		p.Keys = map[string]string{}
	}
}

func clamp(v, lo, hi, def int) int {
	if v == 0 {
		return def
	}
	return min(max(v, lo), hi)
}

// Apply changes p by the fields set in q.
func (q PrefsPatch) Apply(p *Prefs) {
	set := func(dst *string, v *string) {
		if v != nil {
			*dst = *v
		}
	}
	set(&p.Theme, q.Theme)
	set(&p.Palette, q.Palette)
	set(&p.Motion, q.Motion)
	set(&p.Density, q.Density)
	set(&p.Thinking, q.Thinking)
	set(&p.Notify, q.Notify)
	set(&p.CloseWhileWorking, q.CloseWhileWorking)
	set(&p.RightTab, q.RightTab)
	set(&p.Editor, q.Editor)
	set(&p.Updates, q.Updates)
	set(&p.OnStart, q.OnStart)
	set(&p.Browser, q.Browser)
	set(&p.PictureSize, q.PictureSize)
	if q.Pictures != nil {
		p.Pictures = *q.Pictures
	}
	if q.TaskbarProgress != nil {
		p.TaskbarProgress = *q.TaskbarProgress
	}
	if q.RemoteNewSessions != nil {
		p.RemoteNewSessions = *q.RemoteNewSessions
	}
	if q.DeviceName != nil {
		p.DeviceName = strings.TrimSpace(*q.DeviceName)
	}
	if q.FontSize != nil {
		p.FontSize = *q.FontSize
	}
	if q.IdleSessionMinutes != nil {
		p.IdleSessionMinutes = *q.IdleSessionMinutes
	}
	if q.Sidebar != nil {
		p.Sidebar = *q.Sidebar
	}
	if q.RightPanel != nil {
		p.RightPanel = *q.RightPanel
	}
	if q.SidebarWidth != nil {
		p.SidebarWidth = *q.SidebarWidth
	}
	if q.RightWidth != nil {
		p.RightWidth = *q.RightWidth
	}
	if q.Keys != nil {
		if p.Keys == nil {
			p.Keys = map[string]string{}
		}
		for k, v := range q.Keys {
			if v == "" {
				delete(p.Keys, k)
			} else {
				p.Keys[k] = v
			}
		}
	}
	p.Normalise()
}
