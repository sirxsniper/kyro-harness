// Package product says which app the engine runs in: Kyro Code (the
// terminal app, cmd/kyro) or Kyro Desktop (the desktop app, whose session
// cores are cmd/kyro built with the desktop tag). Everything that names the
// app to a person, picks its home folder, its key store, its User-Agent or
// its updates asks here, so one engine serves both apps and each keeps its
// own name, data and sign-ins. The default is Kyro Code, exactly as it was
// before this package: nothing changes for it unless Set is called, which
// only the desktop build does, before anything else runs.
package product

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
)

// Identity is one app's name and places.
type Identity struct {
	// ID is the app's short id: "kyro-code" or "kyro-desktop".
	ID string
	// Name is the app's name as a person reads it: "Kyro Code".
	Name string
	// Terminal: the app is the terminal app, so its words may name kyro
	// commands (kyro login, kyro --rc) and terminal keys.
	Terminal bool
	// Where finishes the model's "You are Kyro, a coding agent …" line:
	// "in the user's terminal".
	Where string
	// HomeEnv is the environment variable that puts the home folder
	// elsewhere (KYRO_HOME), and HomeDefault the folder without it (nil:
	// ~/.kyro).
	HomeEnv     string
	HomeDefault func() string
	// HomeShown is the home folder as the model's instructions name it
	// ("~/.kyro").
	HomeShown string
	// KeyService names the app's keys in the system key store (the macOS
	// Keychain's and the Secret Service's service: "kyro-harness").
	KeyService string
	// CredPrefix comes before a key's name in Windows' Credential Manager
	// ("" for Kyro Code's own, kyro-harness:<name>; "Kyro Desktop/").
	CredPrefix string
	// Agent is the User-Agent's product word ("kyro-harness").
	Agent string
	// Updates: the app updates itself from Kyro Code's releases.
	Updates bool
}

// KyroCode is the terminal app, as it always was.
var KyroCode = Identity{
	ID: "kyro-code", Name: "Kyro Code", Terminal: true, Where: "in the user's terminal",
	HomeEnv: "KYRO_HOME", HomeShown: "~/.kyro", KeyService: "kyro-harness", Agent: "kyro-harness", Updates: true,
}

// KyroDesktop is the desktop app: its own name, home folder
// (%APPDATA%\Kyro Desktop on Windows, ~/.config/kyro-desktop on Linux,
// $KYRO_DESKTOP_HOME when set), key store entries and User-Agent; its
// window updates it, never the engine.
var KyroDesktop = Identity{
	ID: "kyro-desktop", Name: "Kyro Desktop", Terminal: false, Where: "in the Kyro Desktop app on the user's computer",
	HomeEnv: "KYRO_DESKTOP_HOME", HomeDefault: DesktopHome, HomeShown: desktopHomeShown(), KeyService: "kyro-desktop", CredPrefix: "Kyro Desktop/",
	Agent: "kyro-desktop", Updates: false,
}

var cur atomic.Pointer[Identity]

func init() { cur.Store(&KyroCode) }

// Get is the app the engine runs in.
func Get() Identity { return *cur.Load() }

// Set makes id the app: the desktop build calls it first thing, before any
// folder, key or name is used. Tests set it and set it back. What was made
// from the app at start (the User-Agent) is made again (OnSet).
func Set(id Identity) {
	cur.Store(&id)
	setMu.Lock()
	fs := append([]func(){}, onSet...)
	setMu.Unlock()
	for _, f := range fs {
		f()
	}
}

var (
	setMu sync.Mutex
	onSet []func()
)

// OnSet calls f each time the app is set: for a value a package makes
// once from the app.
func OnSet(f func()) {
	setMu.Lock()
	onSet = append(onSet, f)
	setMu.Unlock()
}

// Name is the app's name ("Kyro Code").
func Name() string { return cur.Load().Name }

// Say is a line for a person in the app's own words: Kyro Code's as they
// are; for Kyro Desktop its name, and what the terminal app says to type
// (kyro login) as the window's way to it (the /connect step's sign-in).
func Say(s string) string {
	id := cur.Load()
	if id.Terminal || s == "" {
		return s
	}
	return desktopWords.Replace(s)
}

// desktopWords are Kyro Code's words that name the terminal app, as Kyro
// Desktop says them, the longest first.
var desktopWords = strings.NewReplacer(
	"Sign in with kyro login (or /connect › Sign in with your Kyro account)", "Sign in with /connect › Sign in with your Kyro account",
	"sign in to it with kyro login (or /connect › Sign in with your Kyro account)", "sign in to it with /connect › Sign in with your Kyro account",
	"Sign in again with kyro login", "Sign in again with /connect › Sign in with your Kyro account",
	"kyro login", "/connect › Sign in with your Kyro account",
	// the console page's way to another server, and the terminal's command for it
	"Change the server in the terminal (/settings › Servers and keys)", "Change the server in Settings › Models and servers",
	"change the server in /settings → Servers and keys", "change the server in Settings › Models and servers",
	"another Kyro Code", "another Kyro Desktop session",
	"Kyro Code", "Kyro Desktop",
	// the terminal's commands where the window has a control for them: the
	// permission rules in Settings, the goal's Resume and Clear in the
	// right panel's Work tab
	"/settings → Permission rules to undo it.", "Undo it in Settings › Permissions and safety › Permission rules.",
	"Each /goal resume gives it one turn; /goal clear ends it.", "Each Resume in the Work tab gives it one turn; Clear ends it.",
	"/goal resume tries again once that is fixed; /goal clear ends it.", "Resume in the Work tab tries again once that is fixed; Clear ends it.",
	"/goal resume carries it on; /goal clear ends it.", "Resume carries it on and Clear ends it, in the Work tab.",
	"/goal resume carries it on.", "Resume in the Work tab carries it on.",
	"or /goal clear ends it.", "or Clear in the Work tab ends it.",
	// a window shows no Markdown in a notice: the section by its name
	`A "## Checks" list in KYRO.md`, "A Checks section in KYRO.md",
)

// Terminal reports whether the app is the terminal app.
func Terminal() bool { return cur.Load().Terminal }

// Home is the app's home folder: $HomeEnv when set, else its default
// (~/.kyro for Kyro Code). ok is false when no folder can be worked out
// (no user folder): the caller falls back as it always did.
func Home() (dir string, ok bool) { return HomeOf(*cur.Load()) }

// HomeOf is an app's home folder, as Home gives it for that app: Kyro
// Desktop finds Kyro Code's folder with it (for its import), whichever app
// runs.
func HomeOf(app Identity) (dir string, ok bool) {
	id := &app
	if id.HomeEnv != "" {
		if d := os.Getenv(id.HomeEnv); d != "" {
			return d, true
		}
	}
	if id.HomeDefault != nil {
		if d := id.HomeDefault(); d != "" {
			return d, true
		}
	}
	h, err := os.UserHomeDir()
	if err != nil {
		return "", false
	}
	if id.HomeDefault != nil {
		// An app with a folder of its own (Kyro Desktop) never falls back
		// to Kyro Code's ~/.kyro: its settings, sign-ins and sessions stay
		// its own even with no config folder to be found.
		return filepath.Join(h, "."+id.ID), true
	}
	return filepath.Join(h, ".kyro"), true
}

// DesktopHome is Kyro Desktop's own folder without $KYRO_DESKTOP_HOME:
// %APPDATA%\Kyro Desktop on Windows, ~/.config/kyro-desktop on Linux
// (os.UserConfigDir with the app's folder name for each system).
func DesktopHome() string {
	d, err := os.UserConfigDir()
	if err != nil || d == "" {
		return ""
	}
	if isWindows || isDarwin {
		return filepath.Join(d, "Kyro Desktop")
	}
	return filepath.Join(d, "kyro-desktop")
}

func desktopHomeShown() string {
	switch {
	case isWindows:
		return `%APPDATA%\Kyro Desktop`
	case isDarwin:
		return "~/Library/Application Support/Kyro Desktop"
	}
	return "~/.config/kyro-desktop"
}
