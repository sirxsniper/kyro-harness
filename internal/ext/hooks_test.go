package ext

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/config"
)

func TestMatches(t *testing.T) {
	cases := []struct {
		pattern, tool string
		want          bool
	}{
		{"", "anything", true},
		{"*", "edit", true},
		{"run_shell_command", "run_shell_command", true},
		{"run_shell_command", "read_file", false},
		{"github__*", "github__create_issue", true},
		{"github__*", "gitlab__create_issue", false},
		{"edit|write_file", "write_file", true},
		{"edit | write_file", "edit", true},
		{"edit|write_file", "read_file", false},
		{"*_file", "read_file", true},
		{"read_?ile", "read_file", true},
		{"[", "[", true}, // a bad glob still matches its exact name
	}
	for _, c := range cases {
		if got := Matches(c.pattern, c.tool); got != c.want {
			t.Errorf("Matches(%q, %q) = %v", c.pattern, c.tool, got)
		}
	}
}

func newHooks(t *testing.T, set config.Hooks) (*Hooks, string) {
	t.Helper()
	sh := "/bin/sh"
	if runtime.GOOS == "windows" {
		var err error
		if sh, err = exec.LookPath("sh"); err != nil { // Git's
			t.Skip("hook tests use sh")
		}
	}
	root := t.TempDir()
	h := NewHooks(root, sh)
	h.Set(set)
	return h, root
}

func TestPreToolBlocksWithExitCode2(t *testing.T) {
	h, root := newHooks(t, config.Hooks{PreTool: []config.Hook{
		{Match: "read_file", Command: "echo never runs for shell >&2; exit 2"},
		{Match: "run_shell_command", Command: `cat > payload.json; echo "no pushing from here" >&2; exit 2`},
		{Match: "run_shell_command", Command: "touch second-ran"},
	}})
	out := h.PreTool(context.Background(), "run_shell_command", map[string]any{"command": "git push"})
	if !out.Block || out.Reason != "no pushing from here" {
		t.Fatalf("outcome = %+v", out)
	}
	if _, err := os.Stat(filepath.Join(root, "second-ran")); err == nil {
		t.Fatal("hooks after a blocking one must not run")
	}
	b, err := os.ReadFile(filepath.Join(root, "payload.json"))
	if err != nil {
		t.Fatal("the hook did not run in the project folder:", err)
	}
	var p map[string]any
	if err := json.Unmarshal(b, &p); err != nil {
		t.Fatalf("stdin was not JSON: %s", b)
	}
	args, _ := p["args"].(map[string]any)
	if p["event"] != "pre_tool" || p["tool"] != "run_shell_command" || p["root"] != root || args["command"] != "git push" {
		t.Fatalf("payload = %s", b)
	}
	if _, ok := p["result"]; ok {
		t.Fatal("pre_tool has no result")
	}

	// Other tools pass.
	if out := h.PreTool(context.Background(), "edit", nil); out.Block || len(out.Notices) > 0 {
		t.Fatalf("edit = %+v", out)
	}
}

func TestPreToolSilentBlockAndFailures(t *testing.T) {
	h, _ := newHooks(t, config.Hooks{PreTool: []config.Hook{
		{Command: "exit 1"},
		{Command: "echo oops >&2; exit 7"},
	}})
	out := h.PreTool(context.Background(), "edit", nil)
	if out.Block {
		t.Fatal("only exit code 2 blocks")
	}
	if len(out.Notices) != 2 || !strings.Contains(out.Notices[1], "exit code 7") || !strings.Contains(out.Notices[1], "oops") {
		t.Fatalf("notices = %q", out.Notices)
	}

	h.Set(config.Hooks{PreTool: []config.Hook{{Command: "exit 2"}}})
	out = h.PreTool(context.Background(), "edit", nil)
	if !out.Block || !strings.Contains(out.Reason, "refused") {
		t.Fatalf("a block with no stderr still gives a reason: %+v", out)
	}
}

func TestPostToolNote(t *testing.T) {
	h, _ := newHooks(t, config.Hooks{PostTool: []config.Hook{
		{Match: "edit|write_file", Command: `read -r line; case "$line" in *'"result":"Edited a.go"'*'"file_path":"a.go"'*|*'"file_path":"a.go"'*'"result":"Edited a.go"'*) echo "lint ok for a.go";; *) echo "no result: $line";; esac`},
		{Match: "edit", Command: "true"}, // no output, no note
		{Match: "glob", Command: "echo glob only"},
	}})
	out := h.PostTool(context.Background(), "edit", map[string]any{"file_path": "a.go"}, "Edited a.go")
	if len(out.Notices) > 0 {
		t.Fatal(out.Notices)
	}
	if out.Output != "lint ok for a.go" {
		t.Fatalf("output = %q", out.Output)
	}
	note := PostToolNote(out.Output)
	if !strings.HasPrefix(note, "\n\n[hook] lint ok") {
		t.Fatalf("note = %q", note)
	}
	if PostToolNote("  \n") != "" {
		t.Fatal("empty output gives no note")
	}
	if n := PostToolNote(strings.Repeat("x", 20000)); len(n) > maxHookNote+40 {
		t.Fatalf("note not capped: %d", len(n))
	}
}

func TestSessionStartAndStop(t *testing.T) {
	h, root := newHooks(t, config.Hooks{
		SessionStart: []config.Hook{{Command: "echo Branch: main"}, {Command: `echo "event=$KYRO_HOOK_EVENT"`}},
		Stop:         []config.Hook{{Match: "ignored for stop", Command: "cat > stop.json"}},
	})
	out := h.SessionStart(context.Background())
	if out.Output != "Branch: main\nevent=session_start" {
		t.Fatalf("session_start output = %q", out.Output)
	}
	h.Stop(context.Background())
	b, err := os.ReadFile(filepath.Join(root, "stop.json"))
	if err != nil || !strings.Contains(string(b), `"event":"stop"`) {
		t.Fatalf("stop hook payload %s, %v", b, err)
	}
}

// What a failed call, a summary, a subagent's end and a wait for the person
// tell their hooks; closing Kyro runs session_end once, after a session began
// and not before, and waits for the hooks still running.
func TestLaterEvents(t *testing.T) {
	keep := func(name string) []config.Hook {
		return []config.Hook{{Match: "edit", Command: "cat > " + name + ".json; echo " + name}}
	}
	h, root := newHooks(t, config.Hooks{
		ToolFailed: keep("failed"), PreCompact: keep("compact"), SessionEnd: keep("end"),
		AgentEnd:  []config.Hook{{Command: "sleep 0.3; cat > agent.json"}, {Command: "exit 3"}},
		Attention: keep("attention"),
	})
	has := func(name string, want ...string) {
		t.Helper()
		b, err := os.ReadFile(filepath.Join(root, name+".json"))
		if err != nil {
			t.Fatal(err)
		}
		for _, w := range want {
			if !strings.Contains(string(b), w) {
				t.Errorf("%s has no %s: %s", name, w, b)
			}
		}
	}
	ctx := context.Background()
	if out := h.ToolFailed(ctx, "read_file", nil, "no such file"); out.Output != "" {
		t.Fatalf("another tool's failure ran it: %+v", out)
	}
	if out := h.ToolFailed(ctx, "edit", map[string]any{"file_path": "a.go"}, "text not found"); out.Output != "failed" {
		t.Fatalf("tool_failed = %+v", out)
	}
	has("failed", `"event":"tool_failed"`, `"tool":"edit"`, `"file_path":"a.go"`, `"error":"text not found"`)
	if out := h.PreCompact(ctx, "auto"); out.Output != "compact" {
		t.Fatalf("pre_compact = %+v", out)
	}
	has("compact", `"trigger":"auto"`)

	h.End()
	if _, err := os.Stat(filepath.Join(root, "end.json")); err == nil {
		t.Fatal("session_end ran though no session began")
	}
	h.SessionStart(ctx)
	told := make(chan []string, 1)
	h.AgentEnd("explore", "find the parser", "finished", "in parse.go", func(ns []string) { told <- ns })
	h.Attention("Kyro needs you", "npm install", nil)
	h.End()
	has("agent", `"agent":"explore"`, `"task":"find the parser"`, `"state":"finished"`, `"report":"in parse.go"`)
	has("attention", `"title":"Kyro needs you"`, `"text":"npm install"`)
	has("end", `"event":"session_end"`)
	if ns := <-told; len(ns) != 1 {
		t.Fatalf("the failing hook is told once: %v", ns)
	}
	os.Remove(filepath.Join(root, "end.json"))
	h.End()
	if _, err := os.Stat(filepath.Join(root, "end.json")); err == nil {
		t.Fatal("session_end ran twice")
	}
}

func TestHookTimeout(t *testing.T) {
	h, _ := newHooks(t, config.Hooks{PreTool: []config.Hook{{Command: "sleep 30 & sleep 30"}}})
	h.timeout = 300 * time.Millisecond
	start := time.Now()
	out := h.PreTool(context.Background(), "edit", nil)
	if took := time.Since(start); took > 5*time.Second {
		t.Fatalf("timeout did not stop the hook and its children: %s", took)
	}
	if out.Block || len(out.Notices) != 1 || !strings.Contains(out.Notices[0], "stopped after") {
		t.Fatalf("outcome = %+v", out)
	}
}

func TestNilHooks(t *testing.T) {
	var h *Hooks
	if out := h.PreTool(context.Background(), "x", nil); out.Block {
		t.Fatal("nil hooks never block")
	}
	h.Stop(context.Background())
	h.ToolFailed(context.Background(), "x", nil, "")
	h.PreCompact(context.Background(), "auto")
	h.AgentEnd("", "", "", "", nil)
	h.Attention("", "", nil)
	h.End()
	if h.List().Count() != 0 {
		t.Fatal("nil hooks list nothing")
	}
}
