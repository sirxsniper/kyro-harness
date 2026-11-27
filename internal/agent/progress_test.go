package agent

import (
	"context"
	"runtime"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/provider"
)

func progressLines(ui *recUI) (tools []string, lines []string) {
	ui.mu.Lock()
	defer ui.mu.Unlock()
	for _, e := range ui.events {
		if e.Kind == EvToolProgress {
			tools, lines = append(tools, e.Tool), append(lines, e.Text)
		}
	}
	return
}

// The main agent's command shows its latest output lines on the screen
// while it runs; a subagent's does not.
func TestMainAgentCommandShowsProgress(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("needs a POSIX shell")
	}
	var seen [][]provider.Message
	srv := fakeQwen(t, []string{call("run_shell_command", map[string]string{"command": "echo one; echo two"}), "Ran it."}, &seen)
	defer srv.Close()
	ui := &recUI{}
	a, _ := newTestAgent(t, srv.URL, permission.Full, ui, true)
	if err := a.Run(context.Background(), "run it"); err != nil {
		t.Fatal(err)
	}
	tools, lines := progressLines(ui)
	if len(lines) == 0 || lines[len(lines)-1] != "two" {
		t.Fatalf("progress: %q", lines)
	}
	for _, name := range tools {
		if name != "run_shell_command" && name != "verify" {
			t.Fatalf("progress names its tool: %q", tools)
		}
	}
	if a.env.Progress != nil {
		t.Fatal("the agent's own tools env is left as it was")
	}

	subUI := &recUI{}
	c := a.child("builder", subUI)
	var out provider.Message
	c.execTool(context.Background(), provider.ToolCall{ID: "c1", Function: provider.FuncCall{Name: "run_shell_command", Arguments: `{"command":"echo sub"}`}}, &out)
	if _, l := progressLines(subUI); len(l) != 0 {
		t.Fatalf("a subagent's command shows no progress: %q", l)
	}
}
