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
// folder, key or name is used. Tests set it and set it back.
func Set(id Identity) { cur.Store(&id) }

// Name is the app's name ("Kyro Code").
func Name() string { return cur.Load().Name }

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
