package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/version"
)

// installed is a Kyro of the test's own: a program in a folder of its own, a
// home folder, and a stand-in GitHub whose releases are programs that say
// their version, as a real one does to kyro version.
type installed struct {
	t         *testing.T
	self      string
	bad       bool // the checksums do not match
	downloads int
	auths     []string // Authorization of each request
}

func program(v string) string { return "kyro " + v }

func newInstalled(t *testing.T, v string) *installed {
	t.Setenv("KYRO_HOME", t.TempDir())
	t.Setenv("KYRO_GITHUB_TOKEN", "test-token") // no gh auth token run
	in := &installed{t: t, self: filepath.Join(t.TempDir(), "kyro.exe")}
	tags := []string{"v0.1.72", "v0.1.80", "v0.1.81", "v0.1.82"}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		in.auths = append(in.auths, r.Header.Get("Authorization"))
		_, what, _ := strings.Cut(r.URL.Path, "/releases/")
		if what == "latest" {
			what = "tags/" + tags[len(tags)-1]
		}
		for i, tag := range tags {
			switch what {
			case "tags/" + tag:
				json.NewEncoder(w).Encode(release{Tag: tag, Assets: []asset{
					{ID: int64(10 * i), Name: assetName(), Size: int64(len(program(tag)))},
					{ID: int64(10*i + 1), Name: "checksums.txt"},
				}})
				return
			case fmt.Sprintf("assets/%d", 10*i):
				in.downloads++
				fmt.Fprint(w, program(tag))
				return
			case fmt.Sprintf("assets/%d", 10*i+1):
				said := program(tag)
				if in.bad {
					said = "another program"
				}
				fmt.Fprintf(w, "%x  %s\n", sha256.Sum256([]byte(said)), assetName())
				return
			}
		}
		http.NotFound(w, r)
	}))
	oldURL, oldPath, oldAsk, oldV := releasesURL, programPath, programVersion, version.Version
	releasesURL = srv.URL + "/repos/x/y/releases/latest"
	programPath = func() (string, error) { return in.self, nil }
	programVersion = func(path string) string {
		b, _ := os.ReadFile(path)
		v, _ := strings.CutPrefix(string(b), "kyro ")
		if v == string(b) {
			return ""
		}
		return v
	}
	t.Cleanup(func() {
		srv.Close()
		releasesURL, programPath, programVersion, version.Version = oldURL, oldPath, oldAsk, oldV
	})
	if err := os.WriteFile(in.self, []byte(program(v)), 0o755); err != nil {
		t.Fatal(err)
	}
	version.Version = v
	return in
}

// run is kyro update with args, by the program installed: that one then runs.
func (in *installed) run(args ...string) error {
	err := runUpdate(args)
	version.Version = programVersion(in.self)
	return err
}

// want checks the program installed, the one kept and the version held, and
// that nothing else is left beside them.
func (in *installed) want(now, kept, held string) {
	in.t.Helper()
	_, k := keptProgram(in.self)
	if got := programVersion(in.self); got != now || k != kept || config.HeldVersion() != held {
		in.t.Fatalf("installed %s, kept %q, held %q; want %s, %q, %q", got, k, config.HeldVersion(), now, kept, held)
	}
	entries, _ := os.ReadDir(filepath.Dir(in.self))
	n := 1
	if kept != "" {
		n = 2
	}
	if len(entries) != n {
		in.t.Fatalf("beside the program: %v", entries)
	}
}

func TestUpdateToAVersionAndBack(t *testing.T) {
	in := newInstalled(t, "v0.1.80")
	if err := in.run("--previous"); err == nil || !strings.Contains(err.Error(), "no version is kept") {
		t.Fatalf("nothing kept: %v", err)
	}
	in.want("v0.1.80", "", "")

	// That version, checked and held; the one before is kept.
	if err := in.run("0.1.81"); err != nil {
		t.Fatal(err)
	}
	in.want("v0.1.81", "v0.1.80", "v0.1.81")
	if l := versionLine(); l != "kyro v0.1.81 (held until you run kyro update)" {
		t.Fatalf("kyro version: %q", l)
	}
	lines := strings.Join(updateLines(in.self), "\n")
	if !strings.Contains(lines, "held at v0.1.81") || !strings.Contains(lines, "v0.1.80 is kept") {
		t.Fatalf("kyro doctor: %q", lines)
	}

	// Back and forth without a download, held each time.
	in.downloads = 0
	for _, w := range [][2]string{{"v0.1.80", "v0.1.81"}, {"v0.1.81", "v0.1.80"}, {"v0.1.80", "v0.1.81"}} {
		if err := in.run("--previous"); err != nil {
			t.Fatal(err)
		}
		in.want(w[0], w[1], w[0])
	}
	if in.downloads != 0 {
		t.Fatalf("%d downloads", in.downloads)
	}

	// A plain kyro update: the newest, and nothing is held any more.
	if err := in.run(); err != nil {
		t.Fatal(err)
	}
	in.want("v0.1.82", "v0.1.80", "")
	if l := versionLine(); l != "kyro v0.1.82" {
		t.Fatalf("kyro version: %q", l)
	}

	// The version you have is held as it is, and let go of the same way.
	in.downloads = 0
	if err := in.run("v0.1.82"); err != nil {
		t.Fatal(err)
	}
	in.want("v0.1.82", "v0.1.80", "v0.1.82")
	if err := in.run(); err != nil {
		t.Fatal(err)
	}
	in.want("v0.1.82", "v0.1.80", "")
	if in.downloads != 0 {
		t.Fatalf("%d downloads", in.downloads)
	}
}

// Your GitHub token goes only with kyro update, which you run: the release
// it reads and both downloads carry it. The install Kyro makes by itself
// (Updates: Install automatically) sends none.
func TestOnlyKyroUpdateSendsTheToken(t *testing.T) {
	sent := func(in *installed, want string) {
		t.Helper()
		if len(in.auths) != 3 {
			t.Fatalf("%d requests, want the release and two downloads", len(in.auths))
		}
		for i, a := range in.auths {
			if a != want {
				t.Fatalf("request %d sent Authorization %q, want %q", i+1, a, want)
			}
		}
	}
	for _, args := range [][]string{nil, {"v0.1.81"}} {
		in := newInstalled(t, "v0.1.80")
		if err := in.run(args...); err != nil {
			t.Fatal(err)
		}
		sent(in, "Bearer test-token")
	}
	in := newInstalled(t, "v0.1.80")
	if err := installTag(context.Background(), "v0.1.82"); err != nil {
		t.Fatal(err)
	}
	in.want("v0.1.82", "v0.1.80", "")
	sent(in, "")
}

// What cannot be installed changes nothing and holds nothing.
func TestUpdateToAVersionRefused(t *testing.T) {
	in := newInstalled(t, "v0.1.80")
	if err := in.run("v0.1.79"); err == nil || !strings.Contains(err.Error(), "v0.1.79: release not found") {
		t.Fatalf("no such release: %v", err)
	}
	in.bad = true
	if err := in.run("v0.1.81"); err == nil || !strings.Contains(err.Error(), "checksum does not match") {
		t.Fatalf("a wrong checksum: %v", err)
	}
	for _, args := range [][]string{{"latest"}, {"v0.1"}, {"v0.1.81", "x"}, {"../v0.1.81"}, {"v0.1.81?x"}, {""}, {"--previous", "v0.1.81"}} {
		if err := in.run(args...); err == nil || !strings.Contains(err.Error(), "kyro update takes a version") {
			t.Fatalf("%q: %v", args, err)
		}
	}
	in.want("v0.1.80", "", "")

	// A kept copy that is not what its name says is not put in place.
	os.WriteFile(in.self+".prev-v0.1.72", []byte("cut off"), 0o755)
	if err := in.run("--previous"); err == nil || !strings.Contains(err.Error(), "does not start") {
		t.Fatalf("a broken copy: %v", err)
	}
	in.want("v0.1.80", "v0.1.72", "")
}

// v0.1.73 and before know no held version and drop settings they do not
// know: Updates is off while one is installed, the settings are copied, and
// the hold ends when a newer Kyro starts.
func TestGoBackToAVersionThatKnowsNoHold(t *testing.T) {
	in := newInstalled(t, "v0.1.80")
	text := `{"updates": "auto", "from_later": {"a": 1}}`
	os.WriteFile(config.SettingsPath(), []byte(text), 0o600)
	updates := func() string {
		s, err := config.Load()
		if err != nil {
			t.Fatal(err)
		}
		return s.Updates
	}
	if err := in.run("v0.1.72"); err != nil {
		t.Fatal(err)
	}
	in.want("v0.1.72", "v0.1.80", "v0.1.72")
	if updates() != "off" {
		t.Fatalf("Updates: %q", updates())
	}
	if b, _ := os.ReadFile(config.Path("settings-before-v0.1.72.json")); string(b) != text {
		t.Fatalf("copy: %q", b)
	}
	endOldHold() // the version held starts: it stays held
	in.want("v0.1.72", "v0.1.80", "v0.1.72")

	// Its own kyro update, or an installer, put another there.
	os.WriteFile(in.self, []byte(program("v0.1.82")), 0o755)
	version.Version = "dev"
	endOldHold() // a build from the source says nothing of what is installed
	in.want("v0.1.82", "v0.1.80", "v0.1.72")
	version.Version = "v0.1.82"
	endOldHold()
	in.want("v0.1.82", "v0.1.80", "")
	if updates() != "auto" {
		t.Fatalf("Updates after: %q", updates())
	}
}

// The program replaced is kept in the place of the one kept before; one that
// does not say its version is not, and the update still works.
func TestKeepProgram(t *testing.T) {
	for _, aside := range []bool{true, false} {
		in := newInstalled(t, "v0.1.80")
		for _, v := range []string{"v0.1.81", "v0.1.82"} {
			if err := replaceProgram(in.self, []byte(program(v)), aside); err != nil {
				t.Fatal(err)
			}
		}
		in.want("v0.1.82", "v0.1.81", "")
		os.WriteFile(in.self+".cut", []byte("silent"), 0o755)
		os.Rename(in.self+".cut", in.self)
		if err := replaceProgram(in.self, []byte(program("v0.1.80")), aside); err != nil {
			t.Fatal(err)
		}
		if _, ver := keptProgram(in.self); ver != "v0.1.81" || programVersion(in.self) != "v0.1.80" {
			t.Fatalf("aside %v: kept %q", aside, ver)
		}
		// A failed swap keeps what was kept.
		if err := swapProgram(in.self, in.self+".missing", aside); err == nil {
			t.Fatal("no error")
		}
		in.want("v0.1.80", "v0.1.81", "")
	}
}

// On Windows the program kept before may still run: the newest one replaced
// is kept, and the other goes once it has stopped.
func TestKeepProgramWhileOneRuns(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("elsewhere a running program can be removed")
	}
	in := newInstalled(t, "v0.1.81")
	ping, err := os.ReadFile(filepath.Join(os.Getenv("SystemRoot"), "System32", "PING.EXE"))
	if err != nil {
		t.Skip(err)
	}
	old := in.self + ".prev-v0.1.80"
	os.WriteFile(old, ping, 0o755)
	runs := exec.Command(old, "-n", "60", "127.0.0.1")
	if err := runs.Start(); err != nil {
		t.Skip(err)
	}
	stop := func() { runs.Process.Kill(); runs.Wait() }
	defer stop()
	if err := replaceProgram(in.self, []byte(program("v0.1.82")), true); err != nil {
		t.Fatal(err)
	}
	if _, ver := keptProgram(in.self); ver != "v0.1.81" || len(beside(in.self, ".prev-")) != 1 || len(beside(in.self, ".old")) != 1 {
		t.Fatalf("kept %q, moved aside %v", ver, beside(in.self, ".old"))
	}
	stop()
	if err := replaceProgram(in.self, []byte(program("v0.1.80")), true); err != nil {
		t.Fatal(err)
	}
	in.want("v0.1.80", "v0.1.82", "")
}

func TestVersionName(t *testing.T) {
	if v := programVersion(filepath.Join(t.TempDir(), "missing")); v != "" {
		t.Fatalf("no program says %q", v)
	}
	for v, ok := range map[string]bool{"v0.1.72": true, "dev": true, "v0.1.74-3-gabc": true, "": false, "../x": false, `a\b`: false, "a:b": false, ".x": false} {
		if versionName.MatchString(v) != ok {
			t.Errorf("%q", v)
		}
	}
}
