package bench

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/agent"
)

// A run with codemode on says so in its report, with how many scripts ran
// and how many tool calls they made, so it can be compared with one without.
func TestCodemodeRunIsCounted(t *testing.T) {
	var r TaskResult
	c := &collector{r: &r}
	c.Event(agent.Event{Kind: agent.EvToolEnd, Tool: "codemode"})
	c.Event(agent.Event{Kind: agent.EvToolEnd, Tool: "codemode", IsError: true})
	c.Event(agent.Event{Kind: agent.EvToolEnd, Tool: "read_file"})
	log := filepath.Join(t.TempDir(), "session.jsonl")
	lines := []string{
		`{"kind":"script_call","data":{"tool":"read_file"}}`,
		`{"kind":"script_call","data":{"tool":"grep_search"}}`,
		`{"kind":"tool","data":{"tool":"codemode"}}`,
		`{"kind":"script_call","data":{"tool":"glob"}}`,
	}
	if err := os.WriteFile(log, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	readLog(log, &r)
	if r.Scripts != 2 || r.ScriptCalls != 3 || r.ToolCalls != 3 {
		t.Fatalf("scripts %d, script calls %d, tool calls %d", r.Scripts, r.ScriptCalls, r.ToolCalls)
	}
	run := &RunResult{Model: "m", Codemode: true, Tasks: []TaskResult{r}}
	md := Report(run, nil)
	if !strings.Contains(md, ", codemode on (2 scripts, 3 tool calls in them)") {
		t.Fatalf("report:\n%s", md)
	}
	run.Codemode = false
	if strings.Contains(Report(run, nil), "codemode on") {
		t.Fatal("a run without codemode mentions it")
	}
}
