package ui

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sirxsniper/kyro-harness/desktop/internal/api"
)

// What a Mac does differently, in the parts every system can run; the
// macOS job of macos-build.yml runs these (-run Mac|Darwin|LoginPath) with
// loginpath_darwin_test.go's.

func TestLoginPathBetweenMarks(t *testing.T) {
	m := "kyro-desktop-path-x1"
	cases := []struct{ out, want string }{
		{m + "\n/opt/homebrew/bin:/usr/bin:/bin\n" + m + "\n", "/opt/homebrew/bin:/usr/bin:/bin"},
		// a profile's greeting and a tool's notice come first
		{"Welcome back\n[oh-my-zsh] up to date\n" + m + "\n/usr/local/bin:/usr/bin\n" + m + "\nbye\n", "/usr/local/bin:/usr/bin"},
		{m + "\r\n/usr/bin:/bin\r\n" + m + "\r\n", "/usr/bin:/bin"},
		{"", ""},
		{m + "\n/usr/bin\n", ""},                    // cut off before its end
		{m + "\n" + m + "\n", ""},                   // printed no PATH
		{m + "\nPATH\n" + m + "\n", ""},             // not a PATH
		{m + "\n/a\n/b\n" + m + "\n", ""},           // two lines: not the PATH printenv prints
		{"/usr/bin\n" + m + "-not\n/usr/bin\n", ""}, // no mark of its own
	}
	for _, c := range cases {
		if got := pathBetween(c.out, m); got != c.want {
			t.Errorf("pathBetween(%q) = %q, want %q", c.out, got, c.want)
		}
	}
}

func TestLoginPathMerge(t *testing.T) {
	launchd := "/usr/bin:/bin:/usr/sbin:/sbin"
	usual := macPathUsual("/Users/dc")
	there := func(d string) bool { return d == "/opt/homebrew/bin" || d == "/Users/dc/go/bin" }
	// the login shell's PATH, then what it left out of the app's own
	got := mergePath("/opt/homebrew/bin:/usr/bin:/bin:/Users/dc/.local/bin", launchd, usual, there)
	if want := "/opt/homebrew/bin:/usr/bin:/bin:/Users/dc/.local/bin:/usr/sbin:/sbin"; got != want {
		t.Fatalf("with the login shell's PATH: %s, want %s", got, want)
	}
	// no answer from the shell: the usual folders that are there, first
	got = mergePath("", launchd, usual, there)
	if want := "/opt/homebrew/bin:/Users/dc/go/bin:/usr/bin:/bin:/usr/sbin:/sbin"; got != want {
		t.Fatalf("without it: %s, want %s", got, want)
	}
	if got := mergePath("/a::/b:/a", "", nil, nil); got != "/a:/b" {
		t.Fatalf("empty and repeated folders: %s", got)
	}
	if !slices.Contains(usual, "/Users/dc/.cargo/bin") || slices.Contains(macPathUsual(""), "/.local/bin") {
		t.Fatalf("usual folders: %v", usual)
	}
}

func TestMacEditorPlaces(t *testing.T) {
	got := macEditorPlaces("code", "/Users/dc")
	want := []string{"/Applications/Visual Studio Code.app/Contents/Resources/app/bin/code", "/Users/dc/Applications/Visual Studio Code.app/Contents/Resources/app/bin/code"}
	if !slices.Equal(got, want) {
		t.Fatalf("code: %q", got)
	}
	if got := macEditorPlaces("zed", ""); !slices.Equal(got, []string{"/Applications/Zed.app/Contents/MacOS/cli"}) {
		t.Fatalf("zed: %q", got)
	}
	if got := macEditorPlaces("cursor", ""); len(got) != 1 || !strings.HasSuffix(got[0], "/bin/cursor") {
		t.Fatalf("cursor: %q", got)
	}
	if macEditorPlaces("notepad++", "/Users/dc") != nil {
		t.Fatal("notepad++ has no Mac app")
	}
}

// What the Finder runs, installs or follows when it opens it is never
// opened on a Mac: it is shown (OpenPath) or opened as text (openEditor).
// Windows opens those kinds as it did.
func TestMacProgramsNeverRun(t *testing.T) {
	mac := []string{"build.command", "x.tool", "a.terminal", "Do It.workflow", "b.action", "Setup.pkg", "c.mpkg", "d.prefPane", "e.saver", "f.kext",
		"Profile.mobileconfig", "Site.webloc", "news.inetloc", "tool.fileloc"}
	for _, p := range append(mac, "Kyro.app", "setup.exe", "x.sh") {
		if !runsOn(p, "darwin") {
			t.Errorf("%s would be run on a Mac", p)
		}
	}
	for _, p := range mac {
		if runsOn(p, "windows") {
			t.Errorf("%s is no longer opened on Windows", p)
		}
	}
	if !runsOn("setup.exe", "windows") {
		t.Error("setup.exe would be run on Windows")
	}
}

// The system's tools by their own paths: a program of the same name first
// in the login shell's PATH never gets the Keychain's keys or a file to open.
func TestMacToolsByPath(t *testing.T) {
	if macOpen != "/usr/bin/open" {
		t.Fatalf("open is %s", macOpen)
	}
	if args := macEditor(); args[0] != macOpen || !slices.Equal(args[1:], []string{"-W", "-n", "-e"}) {
		t.Fatalf("the Mac's editor is %q", args)
	}
}

// macOS's own Quit (the app menu, Cmd Q, the Dock, logging out) does what
// closing the last window does: with a session working the window asks, and
// with none the app goes at once (never a cancel, which would stop a logout,
// restart or shutdown), its sessions ended by ServiceShutdown.
func TestMacQuitAsksWhileSessionsWork(t *testing.T) {
	d := testDesktop(t, nil)
	var mu sync.Mutex
	var asked []api.WindowInfo
	d.emitHook = func(name string, data any) {
		if name == api.EvWindow {
			mu.Lock()
			asked = append(asked, data.(api.WindowInfo))
			mu.Unlock()
		}
	}
	d.mu.Lock()
	d.next = 1
	d.sessions["s1"] = &session{info: api.SessionInfo{ID: "s1", State: "ready"}, state: "working"}
	d.mu.Unlock()
	if ShouldQuit(d) {
		t.Fatal("quit with a session working, without asking")
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		mu.Lock()
		n := len(asked)
		mu.Unlock()
		if n > 0 || time.Now().After(deadline) {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	mu.Lock()
	if len(asked) != 1 || !asked[0].Closing || len(asked[0].Working) != 1 || asked[0].Working[0].ID != "s1" {
		t.Fatalf("the window was asked %+v", asked)
	}
	mu.Unlock()
	d.mu.Lock()
	quitting := d.quitting
	d.mu.Unlock()
	if quitting {
		t.Fatal("the sessions were ended before the answer")
	}

	// Nothing working: the app goes now (NSTerminateNow), marked quitting so
	// no session starts while ServiceShutdown ends them.
	d.mu.Lock()
	d.sessions["s1"].state = "idle"
	d.mu.Unlock()
	if !ShouldQuit(d) {
		t.Fatal("the system's quit was cancelled with nothing working (a logout or restart would stop)")
	}
	d.mu.Lock()
	quitting = d.quitting
	d.mu.Unlock()
	if !quitting {
		t.Fatal("not marked quitting")
	}
	if !ShouldQuit(d) {
		t.Fatal("a second quit was refused")
	}
}

// Settings › Closing while Kyro works on Stop: Quit stops them, no question.
func TestMacQuitWithStopDoesNotAsk(t *testing.T) {
	d := testDesktop(t, nil)
	d.prefs.Change(func(p *api.Prefs) { p.CloseWhileWorking = "stop" })
	d.emitHook = func(name string, data any) {
		if name == api.EvWindow {
			t.Errorf("asked: %+v", data)
		}
	}
	d.mu.Lock()
	d.next = 1
	d.sessions["s1"] = &session{info: api.SessionInfo{ID: "s1", State: "ready"}, state: "working"}
	d.mu.Unlock()
	if !ShouldQuit(d) {
		t.Fatal("the system's quit was cancelled although Closing is on Stop")
	}
	if !ShouldQuit(d) {
		t.Fatal("a second quit was refused")
	}
	time.Sleep(50 * time.Millisecond)
}

// A window's page that reached the app says so in desktop.log: the Mac
// build's start in macos-build.yml waits for the line.
func TestMacStartBootLine(t *testing.T) {
	d := testDesktop(t, nil)
	if _, err := d.Boot(); err != nil {
		t.Fatal(err)
	}
	d.log.close()
	b, _ := os.ReadFile(filepath.Join(d.Paths.Logs, "desktop.log"))
	if !strings.Contains(string(b), "INFO a window's page started (Kyro Desktop ") {
		t.Fatalf("desktop.log: %s", b)
	}
}
