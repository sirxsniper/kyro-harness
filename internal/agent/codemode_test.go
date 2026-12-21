package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/session"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// codemodeCall is a codemode call as the model sends it.
func codemodeCall(code string) string {
	return call("codemode", map[string]string{"code": code})
}

func listsTool(defs []provider.ToolDef, name string) bool {
	for _, d := range defs {
		if d.Function.Name == name {
			return true
		}
	}
	return false
}

// The codemode tool is listed only when the setting is on, and the setting
// can change during a session.
func TestCodemodeListedOnlyWhenOn(t *testing.T) {
	a, _ := newTestAgent(t, "http://127.0.0.1:1", permission.Auto, &recUI{}, true)
	if listsTool(a.toolDefs(), "codemode") || a.Codemode() {
		t.Fatal("codemode is listed with the setting off")
	}
	a.SetCodemode(true)
	if !listsTool(a.toolDefs(), "codemode") || !a.Codemode() {
		t.Fatal("codemode is not listed once turned on")
	}
	a.SetCodemode(false)
	if listsTool(a.toolDefs(), "codemode") {
		t.Fatal("codemode is still listed once turned off")
	}
	c := provider.New("http://127.0.0.1:1", "")
	b := New(Config{Root: t.TempDir(), Main: Model{Provider: "fake", Client: c, Info: provider.ModelInfo{ID: "m", Context: 32768}},
		Mode: permission.Auto, Headless: true, TmpDir: t.TempDir(), Codemode: true}, &recUI{})
	if !listsTool(b.toolDefs(), "codemode") {
		t.Fatal("Config.Codemode does not list the tool")
	}
}

// One codemode call reads and searches several files, and the model gets
// one combined result in one step; each call shows on the screen.
func TestCodemodeScriptReadsInOneStep(t *testing.T) {
	var seen [][]provider.Message
	code := `const a = tools.read_file({file_path: "a.txt"});
const b = tools.read_file("b.txt");
const hits = tools.grep_search({pattern: "needle"});
text("A=" + a.split("\n")[0]);
text("B=" + b.split("\n")[0]);
return hits;`
	srv := fakeQwen(t, []string{codemodeCall(code), "Both files read."}, &seen)
	defer srv.Close()
	ui := &recUI{}
	a, root := newTestAgent(t, srv.URL, permission.Auto, ui, true)
	a.SetCodemode(true)
	os.WriteFile(filepath.Join(root, "a.txt"), []byte("alpha\n"), 0o644)
	os.WriteFile(filepath.Join(root, "b.txt"), []byte("beta needle\n"), 0o644)
	if err := a.Run(context.Background(), "read a.txt and b.txt"); err != nil {
		t.Fatal(err)
	}
	if len(seen) != 2 {
		t.Fatalf("want 2 model calls, got %d", len(seen))
	}
	got := fmt.Sprint(seen[1][len(seen[1])-1].Content)
	for _, want := range []string{"Script completed: 3 tool calls", "A=1\talpha", "B=1\tbeta needle", "b.txt"} {
		if !strings.Contains(got, want) {
			t.Errorf("the result lacks %q:\n%s", want, got)
		}
	}
	var progress []string
	for _, e := range ui.events {
		if e.Kind == EvToolProgress && e.Tool == "codemode" {
			progress = append(progress, e.Text)
		}
	}
	if len(progress) != 3 || progress[0] != "Read a.txt" {
		t.Fatalf("progress lines = %q", progress)
	}
	if len(ui.asked) != 0 {
		t.Fatalf("a script of reads asked the user: %+v", ui.asked)
	}
}

// A script cannot write, run commands or start agents: such calls fail in
// the script, and nothing is changed.
func TestCodemodeRefusesOtherTools(t *testing.T) {
	a, root := newTestAgent(t, "http://127.0.0.1:1", permission.Full, &recUI{}, true)
	for _, name := range []string{"write_file", "edit", "run_shell_command", "agent", "codemode", "todo_write", "screenshot"} {
		if _, why := a.scriptCall(context.Background(), name, map[string]any{"file_path": "x.txt", "content": "y", "command": "touch y"}); why == "" {
			t.Errorf("%s ran from a script", name)
		}
	}
	res := tools.CodeMode{}.Run(context.Background(), a.env, map[string]any{"code": `tools.write_file({file_path: "x.txt", content: "y"})`})
	if !res.IsError || !strings.Contains(res.Content, "write_file cannot be called from a script") || !strings.Contains(res.Content, "line 1") {
		t.Fatalf("result = %+v", res)
	}
	res = tools.CodeMode{}.Run(context.Background(), a.env, map[string]any{"code": `tools.run_shell_command({command: "touch y"})`})
	if !res.IsError {
		t.Fatalf("a command ran: %+v", res)
	}
	for _, f := range []string{"x.txt", "y"} {
		if _, err := os.Stat(filepath.Join(root, f)); err == nil {
			t.Fatalf("%s was written", f)
		}
	}
}

// Each call a script makes is judged by the same permission checker as the
// model's own: a deny rule blocks it, and one that needs the user's approval
// is refused without a question, with the reason in the script's error.
func TestCodemodeCallsAreChecked(t *testing.T) {
	ui := &recUI{answers: []PermissionAnswer{{Allow: true}}}
	a, root := newTestAgent(t, "http://127.0.0.1:1", permission.Ask, ui, false)
	os.MkdirAll(filepath.Join(root, "private"), 0o755)
	os.WriteFile(filepath.Join(root, "private", "p.txt"), []byte("private"), 0o644)
	os.WriteFile(filepath.Join(root, ".env"), []byte("TOKEN=abc"), 0o644)
	os.WriteFile(filepath.Join(root, "ok.txt"), []byte("fine"), 0o644)
	a.checker.Rules.Deny = []string{"read_file(private/*)"}

	if res, why := a.scriptCall(context.Background(), "read_file", map[string]any{"file_path": "ok.txt"}); why != "" || !strings.Contains(res.Content, "fine") {
		t.Fatalf("an allowed read: %q %+v", why, res)
	}
	if _, why := a.scriptCall(context.Background(), "read_file", map[string]any{"file_path": "private/p.txt"}); !strings.HasPrefix(why, "blocked:") {
		t.Fatalf("a denied read: %q", why)
	}
	if _, why := a.scriptCall(context.Background(), "read_file", map[string]any{"file_path": ".env"}); !strings.Contains(why, "needs the user's approval") {
		t.Fatalf("a secret read: %q", why)
	}
	// A picture cannot reach the model through a script's text.
	os.WriteFile(filepath.Join(root, "p.png"), []byte("\x89PNG\r\n\x1a\n"), 0o644)
	if res, why := a.scriptCall(context.Background(), "read_file", map[string]any{"file_path": "p.png"}); why != "" || len(res.Images) != 0 || !strings.Contains(res.Content, "call read_file directly to see it") {
		t.Fatalf("a picture: %q %+v", why, res)
	}
	// In Ask mode the web needs approval: a script cannot use it.
	if _, why := a.scriptCall(context.Background(), "web_fetch", map[string]any{"url": "http://127.0.0.1:1/"}); !strings.Contains(why, "call web_fetch directly") {
		t.Fatalf("a fetch in Ask mode: %q", why)
	}
	if len(ui.asked) != 0 {
		t.Fatalf("a script's call asked the user: %+v", ui.asked)
	}

	code := `const out = [];
for (const p of ["ok.txt", "private/p.txt", ".env"]) {
  try { out.push(p + ": " + tools.read_file(p).trim()); } catch (e) { out.push(p + ": " + e.message); }
}
return out.join("\n");`
	res := tools.CodeMode{}.Run(context.Background(), a.env, map[string]any{"code": code})
	if res.IsError || !strings.Contains(res.Content, "ok.txt: 1\tfine") || !strings.Contains(res.Content, "private/p.txt: read_file: blocked") ||
		!strings.Contains(res.Content, ".env: read_file: this reads a secret file") || strings.Contains(res.Content, "TOKEN") {
		t.Fatalf("result:\n%s", res.Content)
	}
}

// A command that limits the tools limits a script's calls too.
func TestCodemodeKeepsCommandLimits(t *testing.T) {
	a, root := newTestAgent(t, "http://127.0.0.1:1", permission.Auto, &recUI{}, true)
	os.WriteFile(filepath.Join(root, "ok.txt"), []byte("fine"), 0o644)
	a.turnTools, a.turnCmd = map[string]bool{"codemode": true, "read_file": true}, "look"
	defer func() { a.turnTools, a.turnCmd = nil, "" }()
	if _, why := a.scriptCall(context.Background(), "read_file", map[string]any{"file_path": "ok.txt"}); why != "" {
		t.Fatalf("an allowed read: %q", why)
	}
	if _, why := a.scriptCall(context.Background(), "grep_search", map[string]any{"pattern": "x"}); why != "/look does not allow grep_search" {
		t.Fatalf("a search the command does not allow: %q", why)
	}
}

// A subagent's script calls are judged as the subagent's own: a custom
// agent without a tool cannot reach it through a script.
func TestCodemodeSubagentOwnTools(t *testing.T) {
	a, root := newTestAgent(t, "http://127.0.0.1:1", permission.Auto, &recUI{}, true)
	os.WriteFile(filepath.Join(root, "ok.txt"), []byte("fine"), 0o644)
	child := &Agent{cfg: a.cfg, ui: a.ui, reg: a.reg, state: a.state, checker: a.checker, perm: a.perm, sub: "lister",
		subTools: map[string]bool{"codemode": true, "glob": true}, env: a.env}
	if _, why := child.scriptCall(context.Background(), "read_file", map[string]any{"file_path": "ok.txt"}); !strings.Contains(why, "not one of your tools") {
		t.Fatalf("a read the agent may not make: %q", why)
	}
	if _, why := child.scriptCall(context.Background(), "glob", map[string]any{"pattern": "*.txt"}); why != "" {
		t.Fatalf("one of its own tools: %q", why)
	}
}

// Every call a script makes is kept in the session log, so the bench and a
// later look at the session can count them.
func TestCodemodeCallsAreLogged(t *testing.T) {
	var seen [][]provider.Message
	srv := fakeQwen(t, []string{codemodeCall(`tools.glob("*.txt"); tools.glob("*.md"); "ok"`), "Done."}, &seen)
	defer srv.Close()
	a, root := newTestAgent(t, srv.URL, permission.Auto, &recUI{}, true)
	a.SetCodemode(true)
	os.WriteFile(filepath.Join(root, "a.txt"), []byte("x"), 0o644)
	l, err := session.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	a.SetLog(l)
	if err := a.Run(context.Background(), "list"); err != nil {
		t.Fatal(err)
	}
	l.Close()
	b, err := os.ReadFile(l.Path)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, line := range strings.Split(string(b), "\n") {
		var rec struct {
			Kind string `json:"kind"`
		}
		if json.Unmarshal([]byte(line), &rec) == nil && rec.Kind == "script_call" {
			n++
		}
	}
	if n != 2 {
		t.Fatalf("logged %d script calls, want 2", n)
	}
}

func TestCodemodeSummary(t *testing.T) {
	if got := Summarise("codemode", map[string]any{"code": "a\nb\nc\n"}); got != "3 lines of JavaScript" {
		t.Fatalf("summary = %q", got)
	}
	if got := Summarise("codemode", map[string]any{"code": "x"}); got != "1 line of JavaScript" {
		t.Fatalf("summary = %q", got)
	}
}

// A script's calls are flagged and counted as the model's own: in Bypass a
// script that reads a secret file runs it unasked, counted once, and the
// codemode call's line, its log line and the script call's log line name
// SECRETS and say it ran unasked; a reopened session finds the same marks.
// In Auto the read is refused and nothing is counted.
func TestCodemodeScriptCallsAreFlaggedAndCounted(t *testing.T) {
	for _, mode := range []permission.Mode{permission.Full, permission.Auto} {
		home := t.TempDir()
		t.Setenv("HOME", home)
		os.MkdirAll(filepath.Join(home, ".aws"), 0o700)
		cred := filepath.Join(home, ".aws", "credentials")
		os.WriteFile(cred, []byte("[default]\naws_secret_access_key = s3cr3t\n"), 0o600)
		var seen [][]provider.Message
		srv := fakeQwen(t, []string{codemodeCall(`tools.read_file(` + strconv.Quote(cred) + `)`), "Done."}, &seen)
		ui := &recUI{}
		a, _ := newTestAgent(t, srv.URL, mode, ui, true)
		a.checker.Home = home
		a.SetCodemode(true)
		l, err := session.New(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		a.SetLog(l)
		t.Cleanup(l.Close)
		if err := a.Run(context.Background(), "read it"); err != nil {
			t.Fatal(err)
		}
		srv.Close()
		var end *Event
		ui.mu.Lock()
		for i := range ui.events {
			if e := ui.events[i]; e.Kind == EvToolEnd && e.Tool == "codemode" {
				end = &ui.events[i]
			}
		}
		ui.mu.Unlock()
		if end == nil {
			t.Fatalf("%v: no codemode call", mode)
		}
		var calls []struct {
			Flags   []string `json:"flags"`
			Unasked bool     `json:"unasked"`
		}
		for _, e := range session.Events(l.Path, "script_call") {
			var c struct {
				Flags   []string `json:"flags"`
				Unasked bool     `json:"unasked"`
			}
			json.Unmarshal(e.Data, &c)
			calls = append(calls, c)
		}
		var id string
		for _, m := range a.Messages() {
			for _, tc := range m.ToolCalls {
				id = tc.ID
			}
		}
		mk := a.CallMarks()[id]
		if mode == permission.Auto {
			if a.UnaskedCalls() != 0 || len(end.Flags) != 0 || end.Unasked || len(calls) != 0 || len(a.CallMarks()) != 0 {
				t.Fatalf("Auto: %d unasked, %+v, %+v", a.UnaskedCalls(), end, calls)
			}
			continue
		}
		if a.UnaskedCalls() != 1 {
			t.Fatalf("%d unasked", a.UnaskedCalls())
		}
		if strings.Join(end.Flags, ",") != "secrets" || !end.Unasked {
			t.Fatalf("the codemode call's line: %v %v", end.Flags, end.Unasked)
		}
		if len(calls) != 1 || strings.Join(calls[0].Flags, ",") != "secrets" || !calls[0].Unasked {
			t.Fatalf("the script call's log line: %+v", calls)
		}
		if strings.Join(mk.Flags, ",") != "secrets" || !mk.Unasked {
			t.Fatalf("the session log's marks: %+v", a.CallMarks())
		}
	}
}
