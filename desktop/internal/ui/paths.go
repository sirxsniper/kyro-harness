package ui

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"github.com/sirxsniper/kyro-harness/internal/product"
)

// Paths are where Kyro Desktop keeps its things. Home is the app's own
// folder (%APPDATA%\Kyro Desktop; $KYRO_DESKTOP_HOME for tests and
// portable use): the engine's settings, sessions, sign-ins and memory live
// there exactly as Kyro Code's live in ~/.kyro, and the window's own files
// under Home\desktop. Nothing here ever touches ~/.kyro.
type Paths struct {
	Home     string // the app's home folder
	Own      string // the window's own files: prefs.json, projects.json
	Logs     string // the window's and the sessions' logs
	Blobs    string // the files the sessions' events refer to, by SHA-256
	Attach   string // pictures and pastes the window hands to a session
	WebView  string // WebView2's data (machine-local)
	CoreExe  string // the session core's program file
	Isolated bool   // Home came from $KYRO_DESKTOP_HOME
	Portable bool   // the portable app (its build, or a "portable" file beside it): Home is "Kyro Desktop Data" there, unless Isolated
	// Env is the environment as the app started, before the window's
	// library changed it (it blanks WebView2's variables): the sessions
	// get this one, as a terminal would give it.
	Env []string
	// DebugPort opens WebView2's debugging port on 127.0.0.1 for the E2E
	// tests ($KYRO_DESKTOP_CDP_PORT, honoured only with a throwaway home:
	// the real app never opens one).
	DebugPort int
	// ToolProfile is the user folder (USERPROFILE and HOME) the core's
	// program gets when it answers Settings (--desktop-tool: the skills
	// found in other apps' ~/.claude, ~/.pi …, memory) for the E2E tests
	// ($KYRO_DESKTOP_TOOL_PROFILE, a full path, honoured only with a
	// throwaway home), so a test lists its own folder, never the user's.
	// Only there: Chromium opens no debugging port for a process whose
	// USERPROFILE is not the user's ("DevTools remote debugging requires a
	// non-default data directory"), so the window (WebView2) and a session
	// core (its browser tool and full-page pictures) keep the real one.
	// "" for the real app.
	ToolProfile string
}

// NewPaths works the folders out (it makes none).
func NewPaths() Paths {
	product.Set(product.KyroDesktop)
	fixLoginPath()      // a Mac app started from the Finder: the PATH a terminal has
	env := os.Environ() // as the app started, before a portable home is set
	isolated := os.Getenv("KYRO_DESKTOP_HOME") != ""
	exeDir := ""
	if exe, err := os.Executable(); err == nil {
		exeDir = filepath.Dir(exe)
	}
	portable := false
	if exeDir != "" {
		if _, err := os.Stat(filepath.Join(exeDir, "portable")); err == nil || ForcePortable {
			// Portable: everything beside the app, nothing in the user's
			// folders (the sessions get the same home through the variable).
			// A throwaway home (a test's) stays where it is, and the app is
			// still the portable one: it never updates itself.
			portable = true
			if !isolated {
				os.Setenv("KYRO_DESKTOP_HOME", filepath.Join(exeDir, PortableData))
			}
		}
	}
	home, _ := product.Home()
	p := Paths{Home: home, Isolated: isolated, Portable: portable, Env: env}
	if n, err := strconv.Atoi(os.Getenv("KYRO_DESKTOP_CDP_PORT")); err == nil && p.Isolated && n > 1024 && n < 65536 && !reservedPorts[n] {
		p.DebugPort = n
	}
	if v := os.Getenv("KYRO_DESKTOP_TOOL_PROFILE"); p.Isolated && v != "" && filepath.IsAbs(v) {
		p.ToolProfile = filepath.Clean(v)
	}
	p.Own = filepath.Join(home, "desktop")
	p.Logs = filepath.Join(home, "logs", "desktop")
	p.Blobs = filepath.Join(home, "cache", "blobs")
	p.Attach = filepath.Join(home, "tmp", "desktop-attach")
	p.WebView = filepath.Join(p.Own, "webview")
	if !p.Isolated && !p.Portable && runtime.GOOS == "windows" {
		if local, err := os.UserCacheDir(); err == nil { // %LOCALAPPDATA%
			p.WebView = filepath.Join(local, "Kyro Desktop", "WebView2")
		}
	}
	p.CoreExe = os.Getenv("KYRO_DESKTOP_CORE")
	if p.CoreExe == "" && ExtractCore != nil {
		// The single-file app carries its core: put once beside its home.
		if c, err := ExtractCore(filepath.Join(home, "bin")); err == nil {
			p.CoreExe = c
		}
	}
	if p.CoreExe == "" {
		name := "kyro-desktop-core"
		if runtime.GOOS == "windows" {
			name += ".exe"
		}
		if exeDir != "" {
			p.CoreExe = filepath.Join(exeDir, name)
		}
	}
	return p
}

// PortableData is the portable app's home, beside it.
const PortableData = "Kyro Desktop Data"

// ForcePortable: the portable build is portable without a "portable" file.
var ForcePortable bool

// ExtractCore, when set (the portable build, which carries the session
// core inside it), writes the core into dir once and gives its path.
var ExtractCore func(dir string) (string, error)

// reservedPorts are never used, not even by a test.
var reservedPorts = map[int]bool{8080: true, 8090: true, 8091: true, 8092: true, 8888: true, 18080: true}

// BrowserArgs are WebView2's extra arguments: the debugging port, for the
// E2E tests only.
func (p Paths) BrowserArgs() []string {
	args := lightArgs()
	if p.DebugPort == 0 {
		return args
	}
	return append(args, "--remote-debugging-port="+strconv.Itoa(p.DebugPort), "--remote-allow-origins=http://127.0.0.1:"+strconv.Itoa(p.DebugPort))
}

// lightArgs keep WebView2 small: the network service inside the browser
// process (one process fewer, about 12 MB) and text rastered without the
// GPU's raster cache (the GPU process stays near 100 MB instead of growing
// to 170 MB and more as a long conversation streams; measured CPU while
// streaming unchanged), and no background networking or component
// updates (the page is the app's own, served from the window; WebView2's
// updater woke the browser process for 1.3 to 1.7 % of a core while the
// window sat minimised, 0.1 % without). KYRO_DESKTOP_WEBVIEW_ARGS
// replaces them, for measuring.
func lightArgs() []string {
	if v, ok := os.LookupEnv("KYRO_DESKTOP_WEBVIEW_ARGS"); ok {
		return strings.Fields(v)
	}
	return []string{"--enable-features=NetworkServiceInProcess2", "--disable-gpu-rasterization", "--disable-background-networking", "--disable-component-update"}
}

// InstanceID is the single-instance lock's name: one window per home
// folder, so a test's throwaway home never meets the real app.
func (p Paths) InstanceID() string {
	if !p.Isolated && !p.Portable {
		return "uk.skynest.kyro.desktop"
	}
	sum := sha256.Sum256([]byte(p.Home))
	return "uk.skynest.kyro.desktop." + hex.EncodeToString(sum[:6])
}

// Make makes the folders the window writes to.
func (p Paths) Make() {
	for _, d := range []string{p.Own, p.Logs, p.Blobs, p.Attach} {
		os.MkdirAll(d, 0o700)
	}
}
