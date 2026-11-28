package tui

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/lsp"
	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// A write outside the project shows its path once, with forward slashes
// and the home folder as ~, on the tool line and in the work view's step;
// a write inside the project stays relative.
func TestToolLineShowsAPathOnce(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	root := filepath.Join(home, "city")
	os.MkdirAll(root, 0o755)
	env := &tools.Env{Root: root, State: tools.NewState(), TmpDir: filepath.Join(home, ".kyro", "tmp"), MemDir: filepath.Join(t.TempDir(), "mem")}
	for _, c := range []struct{ path, want string }{
		{filepath.Join(tools.ScratchDir(env), "probe-sim.js"), "~/.kyro/tmp/scratch/probe-sim.js · new, 2 lines"},
		{filepath.Join(root, "src", "sim.js"), "src/sim.js · new, 2 lines"},
	} {
		args := map[string]any{"file_path": c.path, "content": "a\nb\n"}
		r := tools.WriteFile{}.Run(t.Context(), env, args)
		if r.IsError {
			t.Fatal(r.Content)
		}
		e := agent.Event{Kind: agent.EvToolEnd, Tool: "write_file", Summary: agent.SummariseIn(root, "write_file", args), Display: r.Display}
		line := ansi.Strip(renderToolEnd(slimTool(e), 160, false))
		head := strings.SplitN(line, "\n", 2)[0]
		if !strings.HasSuffix(head, c.want) || strings.Count(head, filepath.Base(c.path)) != 1 {
			t.Errorf("the path once: %q, want it to end %q", head, c.want)
		}
		if strings.Contains(head, home) {
			t.Errorf("the home folder is ~: %q", head)
		}
		step := e.Summary + " · " + agent.AfterPath(e.Tool, e.Summary, e.Display)
		if want := c.want; step != want {
			t.Errorf("work view step: %q, want %q", step, want)
		}
	}
}

// An lsp call names its file, with the line, on the tool line and in the
// work view's step, and its result only says what it found.
func TestCodeLineShowsAPathOnce(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	root := filepath.Join(home, "city")
	env := &tools.Env{Root: root, State: tools.NewState(), TmpDir: filepath.Join(home, ".kyro", "tmp"), MemDir: filepath.Join(t.TempDir(), "mem")}
	env.Code = func(ctx context.Context, q lsp.Query) (lsp.Answer, error) {
		return lsp.Answer{Text: "func tick()", Count: 1}, nil
	}
	for _, c := range []struct{ path, want string }{
		{filepath.Join(home, ".kyro", "tmp", "probe.go"), "hover ~/.kyro/tmp/probe.go:3 · shown"},
		{filepath.Join(root, "src", "sim.go"), "hover src/sim.go:3 · shown"},
	} {
		os.MkdirAll(filepath.Dir(c.path), 0o755)
		os.WriteFile(c.path, []byte("package sim\n"), 0o644)
		args := map[string]any{"action": "hover", "file_path": c.path, "line": 3}
		r := tools.LSP{}.Run(t.Context(), env, args)
		if r.IsError {
			t.Fatal(r.Content)
		}
		e := agent.Event{Kind: agent.EvToolEnd, Tool: "lsp", Summary: agent.SummariseIn(root, "lsp", args), Display: r.Display}
		head := strings.SplitN(ansi.Strip(renderToolEnd(slimTool(e), 160, false)), "\n", 2)[0]
		if !strings.HasSuffix(head, c.want) || strings.Count(head, filepath.Base(c.path)) != 1 || strings.Contains(head, home) {
			t.Errorf("the path once: %q, want it to end %q", head, c.want)
		}
		if step := e.Summary + " · " + agent.AfterPath(e.Tool, e.Summary, e.Display); step != c.want {
			t.Errorf("work view step: %q, want %q", step, c.want)
		}
	}
}

// A file tool asked about in the permission box names the file it works on
// once, in the form its tool line gives it: the home folder as ~, never
// the full path the call gave as well.
func TestPermissionBoxShowsThePathOnce(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	notes := filepath.Join(home, "notes")
	os.MkdirAll(notes, 0o755)
	os.WriteFile(filepath.Join(notes, "sim.js"), []byte("let a = 1\n"), 0o644)
	os.WriteFile(filepath.Join(notes, "x.go"), []byte("package x\n"), 0o644)
	for _, c := range []struct {
		tool      string
		args      map[string]any
		want, one string // what the box shows, and the name it shows once
	}{
		{"read_file", map[string]any{"file_path": filepath.Join(notes, "plan.md")}, "~/notes/plan.md", "plan.md"},
		{"write_file", map[string]any{"file_path": filepath.Join(notes, "probe-sim.js"), "content": "a\nb\n"}, "Kyro wants to create ~/notes/probe-sim.js · 2 lines", "probe-sim.js"},
		{"edit", map[string]any{"file_path": filepath.Join(notes, "sim.js"), "old_string": "a = 1", "new_string": "a = 2"}, "Kyro wants to change ~/notes/sim.js", "sim.js"},
		{"grep_search", map[string]any{"pattern": "tick", "path": notes}, "“tick” in ~/notes", "notes"},
		{"lsp", map[string]any{"action": "hover", "file_path": filepath.Join(notes, "x.go"), "line": 3}, "hover ~/notes/x.go:3", "x.go"},
		{"glob", map[string]any{"pattern": "*.md", "path": notes}, "reads files · ~/notes", "notes"},
	} {
		m := thinkingModel(t)
		m.Update(teaSize(400, 40)) // room for the whole why row
		v := (&permission.Checker{Root: m.o.Root, Home: home, Mode: permission.Auto}).Tool(c.tool, c.args)
		v.Decision = permission.AskUser
		askPerm(m, agent.PermissionRequest{Tool: c.tool, Summary: agent.SummariseIn(m.o.Root, c.tool, c.args), Args: c.args, Verdict: v})
		box := ansi.Strip(m.View())
		if !strings.Contains(box, c.want) || strings.Count(box, c.one) != 1 || strings.Contains(box, home) {
			t.Errorf("%s: want %q, with %s once and no full path:\n%s", c.tool, c.want, c.one, box)
		}
	}
}

// A detail that names another file than the call's own is shown.
func TestPermissionBoxKeepsAnotherPath(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	r := agent.PermissionRequest{Tool: "read_file", Args: map[string]any{"file_path": "~/notes/plan.md"},
		Verdict: permission.Verdict{Detail: filepath.Join(home, "other.md")}}
	if got := whyDetail(t.TempDir(), r); got != filepath.Join(home, "other.md") {
		t.Fatalf("another file is kept: %q", got)
	}
	r.Verdict.Detail = filepath.Join(home, "notes", "plan.md")
	if got := whyDetail(t.TempDir(), r); got != "" {
		t.Fatalf("the call's own file is not repeated: %q", got)
	}
}

// runsUI keeps the events a run sends and allows what it asks.
type runsUI struct {
	mu     sync.Mutex
	events []agent.Event
}

func (r *runsUI) Event(e agent.Event) { r.mu.Lock(); r.events = append(r.events, e); r.mu.Unlock() }
func (r *runsUI) Permission(context.Context, agent.PermissionRequest) agent.PermissionAnswer {
	return agent.PermissionAnswer{Allow: true}
}
func (r *runsUI) Ask(context.Context, tools.Question) (string, error) { return "", nil }

// callsServer answers each request with the next tool call, then with a
// short reply.
func callsServer(calls ...[2]string) *httptest.Server {
	var mu sync.Mutex
	n := 0
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		i := n
		n++
		mu.Unlock()
		w.Header().Set("Content-Type", "text/event-stream")
		if i < len(calls) {
			args, _ := json.Marshal(calls[i][1])
			fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":0,\"id\":\"c%d\",\"type\":\"function\",\"function\":{\"name\":%q,\"arguments\":%s}}]}}]}\n\n", i, calls[i][0], args)
		} else {
			fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"Done.\"},\"finish_reason\":\"stop\"}]}\n\n")
		}
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
}

// A write or an edit that fails names the file once, on its tool line,
// under it and in the work view's step, at any width: outside the project
// with the home folder as ~, inside it relative. So does an edit whose
// text is not in the file, or is in it more than once, or that comes
// before the file was read, as each of those reasons starts with the file.
func TestAFailureOutsideTheProjectShowsThePathOnce(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	root := filepath.Join(home, "city")
	probe, city := filepath.Join(home, "notes", "probe-sim.js"), filepath.Join(root, "src", "city.js")
	for _, p := range []string{probe, city} {
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte("let x = 1\nlet y = 1\n"), 0o644)
	}
	call := func(tool string, args map[string]any) [2]string {
		b, _ := json.Marshal(args)
		return [2]string{tool, string(b)}
	}
	missing := map[string]any{"old_string": "const tick = 10;", "new_string": "const tick = 20;"}
	edit := func(p string, more map[string]any) [2]string {
		args := map[string]any{"file_path": p}
		maps.Copy(args, more)
		return call("edit", args)
	}
	type want struct{ file, says string } // says "": a call that works
	var calls [][2]string
	var wants []want
	add := func(c [2]string, w want) { calls, wants = append(calls, c), append(wants, w) }
	add(call("write_file", map[string]any{"file_path": probe, "content": "let x = 2\n"}), want{"~/notes/probe-sim.js", "already exists; read it with read_file"})
	add(edit(probe, map[string]any{"old_string": "", "new_string": "let x = 2\n"}), want{"~/notes/probe-sim.js", "already exists; give old_string"})
	add(edit(filepath.Join(home, "notes", "missing.js"), map[string]any{"old_string": "a", "new_string": "b"}), want{"~/notes/missing.js", "does not exist"})
	for _, f := range []struct{ path, shown string }{{probe, "~/notes/probe-sim.js"}, {city, "src/city.js"}} {
		add(edit(f.path, missing), want{f.shown, "was not read with read_file, and old_string does not match it exactly"})
		add(call("read_file", map[string]any{"file_path": f.path}), want{f.shown, ""})
		add(edit(f.path, missing), want{f.shown, "old_string was not found. None of its lines is in the file as written"})
		add(edit(f.path, map[string]any{"old_string": "= 1", "new_string": "= 2"}), want{f.shown, "old_string matches 2 places; add surrounding lines"})
		add(edit(f.path, map[string]any{"edits": []any{
			map[string]any{"old_string": "let x = 1", "new_string": "let x = 3"},
			missing,
		}}), want{f.shown, "edit 2 of 2: old_string was not found."})
	}
	ends := runEnds(t, home, root, calls...)
	full := []string{home, filepath.ToSlash(home)}
	for i, e := range ends {
		w, name := wants[i], filepath.Base(wants[i].file)
		if w.says == "" {
			if e.IsError {
				t.Fatalf("%s: %s", e.Tool, e.Output)
			}
			continue
		}
		for _, width := range []int{80, 120, 160, 240} {
			block := ansi.Strip(renderToolEnd(slimTool(e), width, false))
			if !strings.Contains(block, w.file) || strings.Count(block, name) != 1 || !strings.Contains(strings.Join(strings.Fields(block), " "), w.says) {
				t.Errorf("%s at %d: want %s once and %q:\n%s", e.Tool, width, w.file, w.says, block)
			}
			for _, f := range full {
				if strings.Contains(block, f) {
					t.Errorf("%s at %d: the full path is shown:\n%s", e.Tool, width, block)
				}
			}
		}
		step := e.Summary + " · " + agent.AfterPath(e.Tool, e.Summary, e.Display)
		if !strings.HasPrefix(step, w.file+" · "+w.says) || strings.Count(step, name) != 1 {
			t.Errorf("work view step: %q, want it to start %q", step, w.file+" · "+w.says)
		}
	}
	// The screen's copy of a reason names the file as its line does.
	if e := ends[5]; !strings.HasPrefix(e.Output, "~/notes/probe-sim.js: old_string was not found.") {
		t.Errorf("the screen's copy: %q", e.Output)
	}
}

// A write the plan phase holds back names the file once, inside the
// project or outside it, on its tool line, under it and in the work view's
// step.
func TestAPlanPhaseRefusalShowsThePathOnce(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	root := filepath.Join(home, "city")
	os.MkdirAll(root, 0o755)
	call := func(tool string, args map[string]any) [2]string {
		b, _ := json.Marshal(args)
		return [2]string{tool, string(b)}
	}
	ends := runEnds(t, home, root,
		call("workflow", map[string]any{"action": "start", "goal": "Build the city simulation"}),
		call("write_file", map[string]any{"file_path": "src/sim.js", "content": "let x = 1\n"}),
		call("write_file", map[string]any{"file_path": filepath.Join(home, "notes", "probe-sim.js"), "content": "let x = 1\n"}),
	)
	if ends[0].IsError {
		t.Fatalf("workflow start: %s", ends[0].Output)
	}
	says := "is not a plan file (.kyro/plans/*.md), a check script (.kyro/checks/)"
	for i, file := range []string{"src/sim.js", "~/notes/probe-sim.js"} {
		e, name := ends[i+1], filepath.Base(file)
		for _, width := range []int{80, 120, 160, 240} {
			block := ansi.Strip(renderToolEnd(slimTool(e), width, false))
			if !strings.Contains(block, file) || strings.Count(block, name) != 1 || !strings.Contains(strings.Join(strings.Fields(block), " "), says) {
				t.Errorf("at %d: want %s once and %q:\n%s", width, file, says, block)
			}
			if strings.Contains(block, filepath.ToSlash(home)) {
				t.Errorf("at %d: the full path is shown:\n%s", width, block)
			}
		}
		if step := e.Summary + " · " + agent.AfterPath(e.Tool, e.Summary, e.Display); !strings.HasPrefix(step, file+" · "+says) || strings.Count(step, name) != 1 {
			t.Errorf("work view step: %q", step)
		}
	}
}

// A read of a missing file, a read past the end of a file of one line, a
// write the system refuses and a search of a missing folder name the path
// once, inside the project or outside it, on the tool line, under it and in
// the work view's step, at any width: the system's own copy of the path is
// left out, and a project path stays relative.
func TestAFileFailureShowsThePathOnce(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	root := filepath.Join(home, "city")
	os.MkdirAll(filepath.Join(root, "src"), 0o755)
	os.WriteFile(filepath.Join(root, "src", "a.js"), []byte("let x = 1\n"), 0o644)
	call := func(tool string, args map[string]any) [2]string {
		b, _ := json.Marshal(args)
		return [2]string{tool, string(b)}
	}
	type want struct{ file, name, says string }
	calls := [][2]string{
		call("read_file", map[string]any{"file_path": filepath.Join(home, "notes", "missing.js")}),
		call("read_file", map[string]any{"file_path": "src/missing.js"}),
		call("grep_search", map[string]any{"pattern": "tick", "path": filepath.Join(home, "nope")}),
		call("grep_search", map[string]any{"pattern": "tick", "path": "src/nope"}),
		call("read_file", map[string]any{"file_path": "src/a.js", "offset": 50}),
	}
	wants := []want{
		{"~/notes/missing.js", "missing.js", "does not exist"},
		{"src/missing.js", "missing.js", "does not exist"},
		{"~/nope", "nope", "does not exist; give a folder or file in the project"},
		{"src/nope", "nope", "does not exist; give a folder or file in the project"},
		{"src/a.js", "a.js", "has 1 line; offset 50 is past the end (offset is 0-based)"},
	}
	if runtime.GOOS != "windows" && os.Geteuid() != 0 {
		ro := filepath.Join(home, "ro")
		os.MkdirAll(ro, 0o555)
		defer os.Chmod(ro, 0o755)
		calls = append(calls, call("write_file", map[string]any{"file_path": filepath.Join(ro, "x.js"), "content": "x\n"}))
		wants = append(wants, want{"~/ro/x.js", "x.js", "cannot be written: permission denied"})
	}
	srv := callsServer(calls...)
	defer srv.Close()
	ui := &runsUI{}
	a := agent.New(agent.Config{
		Root: root, Main: agent.Model{Provider: "fake", Client: provider.New(srv.URL, ""), Info: provider.ModelInfo{ID: "m", Context: 262144}},
		Mode: permission.Full, Headless: true, System: "s", TmpDir: filepath.Join(home, ".kyro", "tmp"), MemDir: t.TempDir(),
	}, ui)
	if err := a.Run(context.Background(), "probe the simulation"); err != nil {
		t.Fatal(err)
	}
	var ends []agent.Event
	for _, e := range ui.events {
		if e.Kind == agent.EvToolEnd {
			ends = append(ends, e)
		}
	}
	if len(ends) != len(wants) {
		t.Fatalf("tool ends: %+v", ends)
	}
	full := []string{home, filepath.ToSlash(home)}
	for i, e := range ends {
		w := wants[i]
		for _, width := range []int{80, 120, 160, 240} {
			block := ansi.Strip(renderToolEnd(slimTool(e), width, false))
			if !strings.Contains(block, w.file) || strings.Count(block, w.name) != 1 || !strings.Contains(strings.Join(strings.Fields(block), " "), w.says) {
				t.Errorf("%s at %d: want %s once and %q:\n%s", e.Tool, width, w.file, w.says, block)
			}
			for _, f := range full {
				if strings.Contains(block, f) {
					t.Errorf("%s at %d: the full path is shown:\n%s", e.Tool, width, block)
				}
			}
		}
		step := e.Summary + " · " + agent.AfterPath(e.Tool, e.Summary, e.Display)
		if !strings.Contains(step, w.file+" · "+w.says) || strings.Count(step, w.name) != 1 {
			t.Errorf("work view step: %q, want %q in it once", step, w.file+" · "+w.says)
		}
	}
}

// A code lookup on a missing file, on a line past its end or for a symbol
// it does not hold names the file once, after its action, in one form:
// relative with forward slashes inside the project, and with the home
// folder as ~ outside it, on the tool line, under it and in the work
// view's step, at any width.
func TestACodeFailureShowsThePathOnce(t *testing.T) {
	e := agent.Event{Kind: agent.EvToolEnd, Tool: "lsp", Summary: "hover ~/notes/x.go:3", Display: "~/notes/x.go does not exist", Output: "~/notes/x.go does not exist", IsError: true}
	for _, width := range []int{60, 120} {
		block := ansi.Strip(renderToolEnd(slimTool(e), width, false))
		if strings.Count(block, "x.go") != 1 || !strings.Contains(block, "hover ~/notes/x.go:3 · does not exist") {
			t.Errorf("at %d:\n%s", width, block)
		}
	}
	if d := agent.AfterPath(e.Tool, e.Summary, e.Display); d != "does not exist" {
		t.Errorf("work view step: %q", d)
	}

	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	root := filepath.Join(home, "city")
	inside, outside := filepath.Join(root, "src", "sim.fk"), filepath.Join(home, "notes", "probe.fk")
	for _, p := range []string{inside, outside} {
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte("func tick\nfunc draw\n  tick()\n"), 0o644)
	}
	call := func(args map[string]any) [2]string {
		b, _ := json.Marshal(args)
		return [2]string{"lsp", string(b)}
	}
	ends := runEndsWith(t, home, root, fakeCode(t, root),
		call(map[string]any{"action": "hover", "file_path": "src/sim.fk", "line": 99, "column": 1}),
		call(map[string]any{"action": "hover", "file_path": "src/sim.fk", "symbol": "nowhere"}),
		call(map[string]any{"action": "hover", "file_path": outside, "line": 99, "column": 1}),
		call(map[string]any{"action": "hover", "file_path": outside, "symbol": "nowhere"}),
	)
	wants := []struct{ line, name string }{
		{"hover src/sim.fk:99:1 · has 3 lines; line 99 is outside it", "sim.fk"},
		{"hover src/sim.fk nowhere · nowhere does not appear in it", "sim.fk"},
		{"hover ~/notes/probe.fk:99:1 · has 3 lines; line 99 is outside it", "probe.fk"},
		{"hover ~/notes/probe.fk nowhere · nowhere does not appear in it", "probe.fk"},
	}
	full := []string{home, filepath.ToSlash(home), `\`}
	for i, e := range ends {
		w := wants[i]
		if !e.IsError {
			t.Fatalf("%s: not a failure: %+v", w.line, e)
		}
		sum, says, _ := strings.Cut(w.line, " · ")
		for _, width := range []int{80, 120, 160, 240} {
			block := ansi.Strip(renderToolEnd(slimTool(e), width, false))
			flat := strings.Join(strings.Fields(block), " ")
			if !strings.Contains(flat, sum) || !strings.Contains(flat, says) || strings.Count(block, w.name) != 1 {
				t.Errorf("at %d: want %q and %q, with %s once:\n%s", width, sum, says, w.name, block)
			}
			if width >= 160 && !strings.Contains(flat, w.line) {
				t.Errorf("at %d: want %q on one line:\n%s", width, w.line, block)
			}
			for _, f := range full {
				if strings.Contains(block, f) {
					t.Errorf("at %d: the path in another form (%q):\n%s", width, f, block)
				}
			}
		}
		if step := e.Summary + " · " + agent.AfterPath(e.Tool, e.Summary, e.Display); step != w.line {
			t.Errorf("work view step: %q, want %q", step, w.line)
		}
	}
}

// fakeCode gives a code lookup for the project at root from the fake
// language server, which serves .fk files.
func fakeCode(t *testing.T, root string) *lsp.Manager {
	t.Helper()
	goTool, err := exec.LookPath("go")
	if err != nil {
		t.Skip("go is not on PATH: the fake language server cannot be built")
	}
	bin := filepath.Join(t.TempDir(), "fakelsp")
	if runtime.GOOS == "windows" {
		bin += ".exe"
	}
	if out, err := exec.Command(goTool, "build", "-o", bin, "../lsp/testdata/fakelsp").CombinedOutput(); err != nil {
		t.Fatalf("cannot build the fake language server: %v\n%s", err, out)
	}
	m := lsp.NewManager(root, lsp.Options{Servers: []lsp.Server{{Name: "fake", Exts: []string{".fk"}, Cmds: [][]string{{bin}}}}})
	t.Cleanup(m.Stop)
	return m
}

// runEnds runs the calls in a project at root under home and gives the
// events each call ended with.
func runEnds(t *testing.T, home, root string, calls ...[2]string) []agent.Event {
	t.Helper()
	return runEndsWith(t, home, root, nil, calls...)
}

// runEndsWith is runEnds with code lookups from code (nil: none).
func runEndsWith(t *testing.T, home, root string, code *lsp.Manager, calls ...[2]string) []agent.Event {
	t.Helper()
	srv := callsServer(calls...)
	defer srv.Close()
	ui := &runsUI{}
	a := agent.New(agent.Config{
		Root: root, Main: agent.Model{Provider: "fake", Client: provider.New(srv.URL, ""), Info: provider.ModelInfo{ID: "m", Context: 262144}},
		Mode: permission.Full, Headless: true, System: "s", TmpDir: filepath.Join(home, ".kyro", "tmp"), MemDir: t.TempDir(), LSP: code,
	}, ui)
	if err := a.Run(context.Background(), "probe the simulation"); err != nil {
		t.Fatal(err)
	}
	var ends []agent.Event
	for _, e := range ui.events {
		if e.Kind == agent.EvToolEnd {
			ends = append(ends, e)
		}
	}
	if len(ends) != len(calls) {
		t.Fatalf("tool ends: %+v", ends)
	}
	return ends
}

// A file search of a missing folder outside the project names it once,
// with the home folder as ~, as a search of its text does.
func TestAGlobOfAMissingFolderShowsItOnce(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	root := filepath.Join(home, "city")
	os.MkdirAll(root, 0o755)
	args, _ := json.Marshal(map[string]any{"pattern": "**/*.js", "path": filepath.Join(home, "nope")})
	e := runEnds(t, home, root, [2]string{"glob", string(args)})[0]
	says := "~/nope does not exist; give a folder or file in the project"
	for _, width := range []int{80, 120, 160, 240} {
		block := ansi.Strip(renderToolEnd(slimTool(e), width, false))
		if strings.Count(block, "nope") != 1 || !strings.Contains(strings.Join(strings.Fields(block), " "), says) {
			t.Errorf("at %d: want %q once:\n%s", width, says, block)
		}
		for _, f := range []string{home, filepath.ToSlash(home)} {
			if strings.Contains(block, f) {
				t.Errorf("at %d: the full path is shown:\n%s", width, block)
			}
		}
	}
	if step := e.Summary + " · " + agent.AfterPath(e.Tool, e.Summary, e.Display); !strings.HasPrefix(step, "**/*.js · "+says) || strings.Count(step, "nope") != 1 {
		t.Errorf("work view step: %q", step)
	}
}

// A failure on a long path, deep in the project or in a long folder under
// the home folder, names the path once and keeps its reason, on the tool
// line and in the work view's step.
func TestALongPathFailureKeepsItsReason(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	root := filepath.Join(home, "city")
	os.MkdirAll(root, 0o755)
	deep := "src/components/simulation/city/buildings/residential/apartment-block-renderer-v2.js"
	far := filepath.Join(home, "OneDrive - Personal", "Documents", "projects", "city-simulation", "prototypes", "renderers", "probe-sim.js")
	call := func(tool string, args map[string]any) [2]string {
		b, _ := json.Marshal(args)
		return [2]string{tool, string(b)}
	}
	ends := runEnds(t, home, root,
		call("read_file", map[string]any{"file_path": deep}),
		call("read_file", map[string]any{"file_path": far}),
		call("edit", map[string]any{"file_path": far, "old_string": "a", "new_string": "b"}),
	)
	shownFar := "~/OneDrive - Personal/Documents/projects/city-simulation/prototypes/renderers/probe-sim.js"
	files := []string{deep, shownFar, shownFar}
	for i, e := range ends {
		file, name := files[i], filepath.Base(files[i])
		for _, width := range []int{160, 240} {
			block := ansi.Strip(renderToolEnd(slimTool(e), width, false))
			if !strings.Contains(block, file) || strings.Count(block, name) != 1 || !strings.Contains(block, "does not exist") {
				t.Errorf("%s at %d: want %s once and why:\n%s", e.Tool, width, file, block)
			}
		}
		for _, width := range []int{80, 120} {
			block := ansi.Strip(renderToolEnd(slimTool(e), width, false))
			if !strings.Contains(block, "does not exist") {
				t.Errorf("%s at %d: the reason is lost:\n%s", e.Tool, width, block)
			}
		}
		step := e.Summary + " · " + agent.AfterPath(e.Tool, e.Summary, e.Display)
		if !strings.HasPrefix(step, file+" · does not exist") || strings.Count(step, name) != 1 {
			t.Errorf("work view step: %q, want it to start %q", step, file+" · does not exist")
		}
	}
}

// A display that is only the cut start of its summary adds nothing to the
// work view's step.
func TestAStepNeverRepeatsACutPath(t *testing.T) {
	sum := "src/components/simulation/city/buildings/residential/apartment-block-renderer-v2.js"
	for _, d := range []string{sum[:80] + "…", sum, sum[:40] + "…"} {
		if got := agent.AfterPath("read_file", sum, d); got != "" {
			t.Errorf("display %q: step adds %q", d, got)
		}
	}
	if got := agent.AfterPath("glob", "**/*.js", "**/*.js · 3 files"); got != "3 files" {
		t.Errorf("a display that goes on: %q", got)
	}
}

// A background agent's call outside the project is drawn with the home
// folder as ~ in the sidebar, the running panel and /jobs, while the model
// reads it as the shell does.
func TestBackgroundActivityIsDrawnInTheScreensForm(t *testing.T) {
	told, shown := "write_file C:/Users/sam/.kyro/tmp/scratch/probe-sim.js", "write_file ~/.kyro/tmp/scratch/probe-sim.js"
	m := frameScene(t, 160, 45, t.TempDir())
	m.fr.bgItems = func() []tools.BackgroundItem {
		return []tools.BackgroundItem{{ID: 4, Kind: tools.KindAgent, Label: "builder · Build the city", Role: "builder", Running: true, State: "running",
			Started: time.Now().Add(-40 * time.Second), Tools: 3, Activity: told, ActivityShown: shown}}
	}
	check := func(where, s string) {
		t.Helper()
		s = ansi.Strip(s)
		if !strings.Contains(s, "~/.kyro/tmp/scr") || strings.Contains(s, "C:/Users") {
			t.Errorf("%s: want the screen's form:\n%s", where, s)
		}
	}
	check("sidebar", strings.Join(m.sideRunning(false, 60), "\n"))
	check("running panel", m.runningPanel(false))
	before := len(m.printed)
	m.slash("/jobs")
	if len(m.printed) == before {
		t.Fatal("/jobs listed nothing")
	}
	check("/jobs", m.printed[len(m.printed)-1](160))
}
