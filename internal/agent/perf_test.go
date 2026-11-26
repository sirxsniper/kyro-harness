package agent

import (
	"fmt"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/permission"
)

func longSession(b *testing.B) *Agent {
	a, _ := newTestAgent(&testing.T{}, "http://127.0.0.1:1", permission.Auto, &recUI{}, true)
	for i := 0; i < 40; i++ {
		r := a.newRun("reviewer", fmt.Sprintf("review %d", i), true)
		for j := 0; j < 300; j++ {
			a.runEvent(r, Event{Kind: EvToolStart, Tool: "read_file", Summary: fmt.Sprintf("notes/file%03d.py", j)})
			a.runEvent(r, Event{Kind: EvToolEnd, Tool: "read_file", Summary: fmt.Sprintf("notes/file%03d.py", j), Display: "120 lines"})
		}
		a.endRun(r, "report", nil)
	}
	return a
}

func BenchmarkRunsLongSession(b *testing.B) {
	a := longSession(b)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = a.Runs()
	}
}

func TestRunsAreLightAndFinishedAgentsLetGo(t *testing.T) {
	a, _ := newTestAgent(t, "http://127.0.0.1:1", permission.Auto, &recUI{}, true)
	r := a.newRun("builder", "build it", true)
	a.runChild(r, a.child("builder", &recUI{}))
	for j := 0; j < 5; j++ {
		a.runEvent(r, Event{Kind: EvToolEnd, Tool: "read_file", Summary: fmt.Sprintf("f%d.py", j)})
	}
	a.runEvent(r, Event{Kind: EvToolArgs, Tool: "write_file", Summary: "index.html", Size: 14200})
	if got := a.Runs()[0]; got.Steps != nil || got.StepCount != 5 || got.Last.Summary != "f4.py" || got.Activity != "Write index.html · writing, 14.2k characters so far" {
		t.Fatalf("runs carry a count and the last step, not every step: %+v", got)
	}
	if len(a.RunSteps(r.ID)) != 5 {
		t.Fatal("the steps are there when asked for")
	}
	a.endRun(r, "done", nil)
	if r.child != nil {
		t.Fatal("a finished subagent's conversation is let go")
	}
}

func TestArgsFile(t *testing.T) {
	if got := argsFile(`{"file_path":"kyro-landing/index.html","content":"<!doctype`); got != "kyro-landing/index.html" {
		t.Fatal(got)
	}
	if argsFile(`{"content":"abc`) != "" {
		t.Fatal("no file named yet")
	}
}
