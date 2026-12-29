package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/memory"
	"github.com/sirxsniper/kyro-harness/internal/product"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// memCLITest is kyro memory on a home of its own, in a project folder.
func memCLITest(t *testing.T) (*memCLI, *bytes.Buffer) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("KYRO_HOME", home)
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	s, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	root := t.TempDir()
	c := &memCLI{s: s, out: &out, project: config.ProjectSlug(root)}
	c.store = memory.Open(config.MemoryRoot(s), memory.Options{Guard: tools.MemoryGuard, SSHConfig: "-"})
	c.store.SetFolder(c.project, root)
	return c, &out
}

// hostCopies copies every machine's record in a hosts folder as Windows
// Explorer does ("<name> - Copy.json"): what forgetting a machine must
// delete too, or the copy is its record again.
func hostCopies(t *testing.T, dir string) {
	t.Helper()
	list, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, e := range list {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		b, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, strings.TrimSuffix(e.Name(), ".json")+" - Copy.json"), b, 0o600); err != nil {
			t.Fatal(err)
		}
		n++
	}
	if n == 0 {
		t.Fatalf("no machine's record in %s", dir)
	}
}

func TestMemoryCLI(t *testing.T) {
	c, out := memCLITest(t)
	u, _ := c.store.Save(memory.Note{Kind: "host", Subject: "ct132 charades", Text: "The charades page runs in LXC CT 132 (192.0.2.50).", Hosts: []string{"ct132"}})
	p, _ := c.store.Save(memory.Note{Kind: "project", Text: "deploy.sh pushes the page with pct push.", Project: c.project})
	c.store.Save(memory.Note{Kind: "project", Text: "Blockwood builds with npm run build.", Project: "blockwood-00000001"})
	c.store.Record([]memory.HostUse{{Kind: "pct", User: "root", Address: "192.0.2.4", CT: "132", Via: "192.0.2.4"}}, memory.Activity{At: time.Date(2026, 12, 28, 12, 5, 0, 0, time.Local), Project: `D:\Projects\charades`, Commands: []string{"systemctl reload nginx"}, OK: true})
	uref, pref := memory.Ref(u.Note, c.project), memory.Ref(p.Note, c.project)

	step := func(args ...string) string {
		t.Helper()
		out.Reset()
		if err := c.run(args); err != nil {
			t.Fatalf("kyro memory %s: %v", strings.Join(args, " "), err)
		}
		return out.String()
	}
	got := step("list")
	for _, want := range []string{"Memory · 1 yours · 1 this project · 1 machines · Memory: on · Automatic saving: on", "YOURS (EVERY PROJECT)\n  [" + uref + "] Machine · ct132 charades: The charades page", "THIS PROJECT\n  [" + pref + "] Project: deploy.sh", "MACHINES", "192.0.2.4 CT 132 (root) · last used 28 Dec 12:05"} {
		if !strings.Contains(got, want) {
			t.Errorf("list lacks %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "Blockwood") || !strings.Contains(step("list", "--all"), "Blockwood builds") {
		t.Fatal("--all shows every project's")
	}
	if got := step("search", "LXC", "132"); !strings.Contains(got, "["+uref+"] Machine · ct132 charades") || !strings.Contains(got, "machine 192.0.2.4 CT 132") {
		t.Fatalf("search:\n%s", got)
	}
	if got := step("hosts"); !strings.Contains(got, "192.0.2.4 CT 132 (root) · first 28 Dec, last 28 Dec 12:05 · used in charades\n    28 Dec 12:05 charades: systemctl reload nginx") || !strings.Contains(got, "kyro memory forget 192.0.2.4#ct132") {
		t.Fatalf("hosts:\n%s", got)
	}
	if got := step("edit", pref, "deploy.sh", "pushes", "the", "page", "and", "reloads", "nginx."); !strings.Contains(got, "Changed "+pref+". It said: deploy.sh pushes the page with pct push.") {
		t.Fatalf("edit: %s", got)
	}
	if got := step("show", pref); !strings.Contains(got, "deploy.sh pushes the page and reloads nginx.") || !strings.Contains(got, "before its last change it said: deploy.sh pushes the page with pct push.") {
		t.Fatalf("show:\n%s", got)
	}
	if got := step("undo", pref); !strings.Contains(got, "says again: deploy.sh pushes the page with pct push.") {
		t.Fatalf("undo: %s", got)
	}
	// Export: JSON lines, every note.
	file := filepath.Join(t.TempDir(), "memory.jsonl")
	step("export", file)
	b, _ := os.ReadFile(file)
	lines := strings.Split(strings.TrimSpace(string(b)), "\n")
	var row map[string]any
	if len(lines) != 3 || json.Unmarshal([]byte(lines[0]), &row) != nil || row["id"] == nil || row["scope"] == nil || row["text"] == nil || row["kind"] == nil || row["saved"] == nil {
		t.Fatalf("export: %s", b)
	}
	if got := step("forget", uref); !strings.Contains(got, "Forgot "+uref) || len(c.store.Notes(memory.User, "")) != 0 {
		t.Fatalf("forget: %s", got)
	}
	hostCopies(t, filepath.Join(config.MemoryRoot(c.s), "hosts"))
	if got := step("forget", "192.0.2.4#ct132"); !strings.Contains(got, "Forgot the machine 192.0.2.4 CT 132") || len(c.store.Hosts()) != 0 {
		t.Fatalf("forget a machine: %s", got)
	}
	if _, ok := c.store.Host("192.0.2.4#ct132"); ok {
		t.Fatal("forgotten, a copy of its record is the machine again")
	}
	for _, bad := range [][]string{{"forget"}, {"forget", "u-x"}, {"edit", "p:blockwood-00000001/" + p.Note.ID, "x"}, {"show", "nope"}, {"auto", "maybe"}, {"fly"}, {"search"}} {
		if err := c.run(bad); err == nil {
			t.Errorf("kyro memory %s: no error", strings.Join(bad, " "))
		}
	}
	secret := "the root password is $KYRO_SECRET_1"
	c.store.Save(memory.Note{Text: "ok", Project: c.project})
	n := c.store.Notes(memory.Project, c.project)[0]
	if err := c.run([]string{"edit", memory.Ref(n, c.project), secret}); err == nil || !strings.Contains(err.Error(), "password, key or token") {
		t.Fatalf("a secret: %v", err)
	}
}

// kyro memory on|off and auto on|off are the settings memory and
// memory_auto.
func TestMemoryCLISwitches(t *testing.T) {
	c, out := memCLITest(t)
	for _, step := range []struct {
		args     []string
		on, auto bool
	}{{[]string{"off"}, false, true}, {[]string{"on"}, true, true}, {[]string{"auto", "off"}, true, false}, {[]string{"auto", "on"}, true, true}} {
		out.Reset()
		if err := c.run(step.args); err != nil {
			t.Fatal(err)
		}
		s, _ := config.Load()
		if s.MemoryOn() != step.on || s.MemoryAutoOn() != step.auto {
			t.Fatalf("%v: memory %v, auto %v", step.args, s.MemoryOn(), s.MemoryAutoOn())
		}
		// A running Kyro takes the switches at its next new conversation:
		// the words say so, and never that it must be restarted.
		if o := out.String(); !strings.Contains(o, "take the switch at their next new conversation") || strings.Contains(o, "restart") {
			t.Fatalf("%v: %s", step.args, o)
		}
	}
	if !strings.Contains(out.String(), "Automatic saving is on") {
		t.Fatal(out.String())
	}
	// Through the command itself, in a project folder.
	dir := t.TempDir()
	wd, _ := os.Getwd()
	os.Chdir(dir)
	defer os.Chdir(wd)
	if err := runMemory([]string{"off"}); err != nil {
		t.Fatal(err)
	}
	if s, _ := config.Load(); s.MemoryOn() {
		t.Fatal("kyro memory off")
	}
	if err := runMemory([]string{"list"}); err != nil {
		t.Fatal(err)
	}
}

// The start's one line for notes saved before v0.1.81: what changed, where a
// rule goes, and where each app lists them.
func TestPlainNotesLine(t *testing.T) {
	was := product.Get()
	defer product.Set(was)
	product.Set(product.KyroCode)
	if plainNotesLine(0) != "" {
		t.Fatal("a line for none")
	}
	if got := plainNotesLine(3); !strings.HasPrefix(got, "3 memory notes saved before Kyro 0.1.81 are no longer read in every conversation") || !strings.Contains(got, "KYRO.md, and /memory moves a note there.") {
		t.Fatalf("Kyro Code: %q", got)
	}
	product.Set(product.KyroDesktop)
	if got := plainNotesLine(1); !strings.HasPrefix(got, "1 memory note saved before Kyro 0.1.81 is") || !strings.Contains(got, "Settings › Memory lists them.") {
		t.Fatalf("Kyro Desktop: %q", got)
	}
}
