package agent

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// The screen's summary of a file tool gives its path in the form the
// tool's own result line does, so the line shows it once.
func TestSummariseInShowsPathsOnce(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	root := filepath.Join(home, "city")
	probe := filepath.Join(home, ".kyro", "tmp", "probe-sim.js")
	cases := []struct {
		tool string
		args map[string]any
		want string
	}{
		{"write_file", map[string]any{"file_path": probe, "content": "x"}, "~/.kyro/tmp/probe-sim.js"},
		{"read_file", map[string]any{"file_path": filepath.Join(root, "src", "sim.js")}, "src/sim.js"},
		{"edit", map[string]any{"file_path": "./src/sim.js"}, "src/sim.js"},
		{"lsp", map[string]any{"action": "hover", "file_path": probe, "line": 3}, "hover ~/.kyro/tmp/probe-sim.js:3"},
		{"grep_search", map[string]any{"pattern": "tick", "path": filepath.Join(home, "notes")}, "“tick” in ~/notes"},
		{"run_shell_command", map[string]any{"command": "node " + filepath.Join(root, "sim.js")}, "node sim.js"},
		{"glob", map[string]any{"pattern": "**/*.js"}, "**/*.js"},
	}
	for _, c := range cases {
		if got := SummariseIn(root, c.tool, c.args); got != c.want {
			t.Errorf("%s: got %q, want %q", c.tool, got, c.want)
		}
	}
	// The call's own arguments are left as the model wrote them.
	args := map[string]any{"file_path": probe}
	SummariseIn(root, "read_file", args)
	if args["file_path"] != probe {
		t.Fatalf("the arguments changed: %v", args)
	}
}

// A write outside the project names its path the same way while it is
// written, when it starts and in its result, so the tool line, the work
// view and the sidebar each show it once.
func TestToolEventsNameAPathOnce(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	tmp := filepath.Join(home, ".kyro", "tmp")
	probe := filepath.Join(tools.ScratchPath(tmp), "probe-sim.js")
	args, _ := json.Marshal(map[string]any{"file_path": probe, "content": "let x = 1\n"})
	var bodies []map[string]any
	srv := scripted(t, [][]string{{toolDelta("c1", "write_file", string(args))}}, &bodies)
	defer srv.Close()
	ui := &recUI{}
	a := New(Config{
		Root: t.TempDir(), Main: Model{Provider: "fake", Client: provider.New(srv.URL, ""), Info: provider.ModelInfo{ID: "m", Context: 262144}},
		Mode: permission.Full, Headless: true, System: "s", TmpDir: tmp, MemDir: t.TempDir(),
	}, ui)
	if err := a.Run(context.Background(), "probe the simulation"); err != nil {
		t.Fatal(err)
	}
	want := "~/.kyro/tmp/scratch/probe-sim.js"
	seen := map[Kind]bool{}
	for _, e := range ui.events {
		if e.Tool != "write_file" {
			continue
		}
		switch e.Kind {
		case EvToolArgs, EvToolStart:
			if e.Summary != want {
				t.Errorf("kind %d: summary %q, want %q", e.Kind, e.Summary, want)
			}
		case EvToolEnd:
			if e.IsError || e.Summary != want || e.Display != want+" · new, +1 line" {
				t.Errorf("end: summary %q, display %q", e.Summary, e.Display)
			}
		}
		seen[e.Kind] = true
	}
	if !seen[EvToolArgs] || !seen[EvToolStart] || !seen[EvToolEnd] {
		t.Fatalf("events seen: %v", seen)
	}
}

// A file tool that fails on a file outside the project names it on screen
// in the form its summary does, so its line and the work view can show it
// once; the model is still told the path as the shell reads it.
func TestAFailureNamesThePathAsTheSummaryDoes(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	root := filepath.Join(home, "city")
	probe := filepath.Join(home, "notes", "probe-sim.js")
	os.MkdirAll(root, 0o755)
	os.MkdirAll(filepath.Dir(probe), 0o755)
	os.WriteFile(probe, []byte("let x = 1\n"), 0o644)
	call := func(id, tool string, args map[string]any) []string {
		b, _ := json.Marshal(args)
		return []string{toolDelta(id, tool, string(b))}
	}
	var bodies []map[string]any
	srv := scripted(t, [][]string{
		call("c1", "write_file", map[string]any{"file_path": probe, "content": "let x = 2\n"}),
		call("c2", "edit", map[string]any{"file_path": probe, "old_string": "", "new_string": "let x = 2\n"}),
		call("c3", "edit", map[string]any{"file_path": "~/notes/missing.js", "old_string": "a", "new_string": "b"}),
	}, &bodies)
	defer srv.Close()
	ui := &recUI{}
	a := New(Config{
		Root: root, Main: Model{Provider: "fake", Client: provider.New(srv.URL, ""), Info: provider.ModelInfo{ID: "m", Context: 262144}},
		Mode: permission.Full, Headless: true, System: "s", TmpDir: filepath.Join(home, ".kyro", "tmp"), MemDir: t.TempDir(),
	}, ui)
	if err := a.Run(context.Background(), "probe the simulation"); err != nil {
		t.Fatal(err)
	}
	want := []struct{ summary, says string }{
		{"~/notes/probe-sim.js", "~/notes/probe-sim.js already exists; read it with read_file"},
		{"~/notes/probe-sim.js", "~/notes/probe-sim.js already exists; give old_string"},
		{"~/notes/missing.js", "~/notes/missing.js does not exist"},
	}
	var ends []Event
	for _, e := range ui.events {
		if e.Kind == EvToolEnd {
			ends = append(ends, e)
		}
	}
	if len(ends) != len(want) {
		t.Fatalf("tool ends: %+v", ends)
	}
	for i, e := range ends {
		w := want[i]
		if !e.IsError || e.Summary != w.summary || !strings.HasPrefix(e.Display, w.says) || !strings.HasPrefix(e.Output, w.says) || strings.Contains(e.Display+e.Output, filepath.ToSlash(home)) {
			t.Errorf("%s: summary %q, display %q, output %q; want the path as %q", e.Tool, e.Summary, e.Display, e.Output, w.summary)
		}
	}
	if sent := messagesText(bodies[len(bodies)-1]); !strings.Contains(sent, filepath.ToSlash(probe)+" already exists; read it") {
		t.Errorf("the model is told the path as the shell reads it: %s", sent)
	}
}

// A file search of a missing folder names it on screen in the form the
// other file tools do, inside the project or outside it; the model is
// still told the path as the shell reads it.
func TestAGlobOfAMissingFolderNamesItOnce(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	root := filepath.Join(home, "city")
	os.MkdirAll(filepath.Join(root, "src"), 0o755)
	call := func(id string, args map[string]any) []string {
		b, _ := json.Marshal(args)
		return []string{toolDelta(id, "glob", string(b))}
	}
	var bodies []map[string]any
	srv := scripted(t, [][]string{
		call("c1", map[string]any{"pattern": "**/*.js", "path": filepath.Join(home, "nope")}),
		call("c2", map[string]any{"pattern": "**/*.js", "path": "src/nope"}),
	}, &bodies)
	defer srv.Close()
	ui := &recUI{}
	a := New(Config{
		Root: root, Main: Model{Provider: "fake", Client: provider.New(srv.URL, ""), Info: provider.ModelInfo{ID: "m", Context: 262144}},
		Mode: permission.Full, Headless: true, System: "s", TmpDir: filepath.Join(home, ".kyro", "tmp"), MemDir: t.TempDir(),
	}, ui)
	if err := a.Run(context.Background(), "find the scripts"); err != nil {
		t.Fatal(err)
	}
	var ends []Event
	for _, e := range ui.events {
		if e.Kind == EvToolEnd {
			ends = append(ends, e)
		}
	}
	want := []string{"~/nope does not exist; give a folder or file in the project", "src/nope does not exist; give a folder or file in the project"}
	if len(ends) != len(want) {
		t.Fatalf("tool ends: %+v", ends)
	}
	for i, e := range ends {
		if !e.IsError || e.Summary != "**/*.js" || !strings.HasPrefix(e.Display, want[i]) || !strings.HasPrefix(e.Output, want[i]) || strings.Contains(e.Display+e.Output, filepath.ToSlash(home)) {
			t.Errorf("glob %d: summary %q, display %q, output %q; want %q", i, e.Summary, e.Display, e.Output, want[i])
		}
	}
	if sent := messagesText(bodies[len(bodies)-1]); !strings.Contains(sent, filepath.ToSlash(filepath.Join(home, "nope"))+" does not exist") {
		t.Errorf("the model is told the path as the shell reads it: %s", sent)
	}
}

// A failure with no display of its own is cut after the path it starts
// with, so a long path keeps what is said about it, and a cut never falls
// inside a letter.
func TestALongPathKeepsItsReason(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	root := filepath.Join(home, "city")
	os.MkdirAll(root, 0o755)
	deep := "src/components/simulation/city/buildings/residential/apartment-block-renderer-v2.js"
	far := filepath.Join(home, "OneDrive - Personal", "Documents", "projects", "city-simulation", "prototypes", "renderers", "probe-sim.js")
	call := func(id, tool string, args map[string]any) []string {
		b, _ := json.Marshal(args)
		return []string{toolDelta(id, tool, string(b))}
	}
	var bodies []map[string]any
	srv := scripted(t, [][]string{
		call("c1", "read_file", map[string]any{"file_path": deep}),
		call("c2", "read_file", map[string]any{"file_path": far}),
		call("c3", "edit", map[string]any{"file_path": far, "old_string": "a", "new_string": "b"}),
	}, &bodies)
	defer srv.Close()
	ui := &recUI{}
	a := New(Config{
		Root: root, Main: Model{Provider: "fake", Client: provider.New(srv.URL, ""), Info: provider.ModelInfo{ID: "m", Context: 262144}},
		Mode: permission.Full, Headless: true, System: "s", TmpDir: filepath.Join(home, ".kyro", "tmp"), MemDir: t.TempDir(),
	}, ui)
	if err := a.Run(context.Background(), "render the blocks"); err != nil {
		t.Fatal(err)
	}
	shownFar := "~/OneDrive - Personal/Documents/projects/city-simulation/prototypes/renderers/probe-sim.js"
	want := []string{deep + " does not exist", shownFar + " does not exist", shownFar + " does not exist"}
	var ends []Event
	for _, e := range ui.events {
		if e.Kind == EvToolEnd {
			ends = append(ends, e)
		}
	}
	if len(ends) != len(want) {
		t.Fatalf("tool ends: %+v", ends)
	}
	for i, e := range ends {
		if len(want[i]) <= 80 {
			t.Fatalf("the path is too short to test the cut: %q", want[i])
		}
		if !e.IsError || !strings.HasPrefix(e.Display, want[i]) {
			t.Errorf("%s: display %q, want it to start %q", e.Tool, e.Display, want[i])
		}
	}

	for _, c := range []struct {
		s    string
		n    int
		want string
	}{{"café crème", 4, "caf…"}, {"café crème", 5, "café…"}, {"abé", 3, "ab…"}} {
		if got := firstLine(c.s, c.n); got != c.want {
			t.Errorf("firstLine(%q, %d) = %q, want %q", c.s, c.n, got, c.want)
		}
	}
}
