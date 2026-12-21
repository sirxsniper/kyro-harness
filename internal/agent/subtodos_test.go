package agent

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

func todoArgs(items ...[2]string) map[string]any {
	var list []map[string]any
	for _, it := range items {
		list = append(list, map[string]any{"content": it[0], "status": it[1]})
	}
	return map[string]any{"todos": list}
}

// A subagent's todo_write keeps a list of its own: it answers as the main
// agent's does, and the main agent's task list, which the screen shows,
// never changes, even for a builder that works on the main agent's record
// and while a workflow runs.
func TestASubagentKeepsItsOwnTaskList(t *testing.T) {
	a, _ := newTestAgent(t, "http://127.0.0.1:1", permission.Auto, &recUI{}, true)
	runTool(a, "todo_write", todoArgs([2]string{"the main step", "in_progress"}))
	ui := &recUI{}
	b := a.child("builder", ui)
	if b.state != a.state {
		t.Fatal("a builder works on the main agent's record")
	}
	out := runTool(b, "todo_write", todoArgs([2]string{"write the parser", "completed"}, [2]string{"wire it in", "in_progress"}))
	if want := "Task list saved (1 of 2 done).\n[x] write the parser\n[>] wire it in\n"; fmt.Sprint(out.Content) != want {
		t.Fatalf("it answers as todo_write does: %q", out.Content)
	}
	todos, _ := a.State().Snapshot()
	if len(todos) != 1 || todos[0].Content != "the main step" {
		t.Fatalf("the main task list is untouched: %+v", todos)
	}
	for _, e := range ui.events {
		if e.Kind == EvToolEnd && e.IsError {
			t.Fatalf("not refused: %+v", e)
		}
	}

	// In a workflow the main agent has no task list; a builder still keeps its own.
	runTool(a, "todo_write", map[string]any{"todos": []any{}})
	a.State().Workflow = &tools.Workflow{Goal: "a parser", Phase: "build"}
	out = runTool(b, "todo_write", todoArgs([2]string{"write the parser", "completed"}, [2]string{"wire it in", "completed"}))
	if !strings.HasPrefix(fmt.Sprint(out.Content), "Task list saved (2 of 2 done).") {
		t.Fatalf("a builder's list during a workflow: %q", out.Content)
	}
	if todos, _ := a.State().Snapshot(); len(todos) != 0 {
		t.Fatalf("the main task list stays empty: %+v", todos)
	}
	if out := runTool(a, "todo_write", todoArgs([2]string{"x", "pending"})); !strings.Contains(fmt.Sprint(out.Content), "A workflow is running (a parser, in its build phase)") {
		t.Fatalf("the main agent's own call is refused as before: %q", out.Content)
	}

	// Its compaction keeps its own list, never the main agent's.
	b.todos.Todos = []tools.Todo{{Content: "wire it in", Status: "in_progress"}}
	a.State().Workflow = nil
	runTool(a, "todo_write", todoArgs([2]string{"the main step", "in_progress"}))
	if got := b.trackingNow(); !strings.Contains(got, "[~] wire it in") || strings.Contains(got, "the main step") {
		t.Fatalf("its own list: %q", got)
	}

	// A reviewer, on a record of its own, keeps its list apart too.
	r := a.child("reviewer", &recUI{})
	runTool(r, "todo_write", todoArgs([2]string{"read the diff", "in_progress"}))
	if own, _ := r.todos.Snapshot(); len(own) != 1 {
		t.Fatalf("the reviewer's list: %+v", own)
	}
	if rs, _ := r.state.Snapshot(); len(rs) != 0 {
		t.Fatalf("kept apart from its record: %+v", rs)
	}
}

// A custom agent whose file lists its tools keeps exactly those, and
// todo_write besides, which no file can list: its own task list, answered
// as usual, while the main task list stays as it was. One with no tools
// line has it as well.
func TestACustomAgentKeepsItsOwnTaskList(t *testing.T) {
	a, _ := newTestAgent(t, "http://127.0.0.1:1", permission.Auto, &recUI{}, true)
	runTool(a, "todo_write", todoArgs([2]string{"the main step", "in_progress"}))
	a.SetAgents([]CustomAgent{
		{Name: "docs", Description: "writes docs", Prompt: "You write docs.", Tools: agentTools("read, todo_write, edit")},
		{Name: "checker", Description: "checks", Prompt: "You check."},
	})
	if got := agentTools("read, todo_write, edit"); len(got) != 2 || !got["read_file"] || !got["edit"] {
		t.Fatalf("a tools line takes the tools it names that a file may list: %v", got)
	}
	for _, role := range []string{"docs", "checker"} {
		ui := &recUI{}
		c := a.child(role, ui)
		if role == "docs" {
			if c.subTools == nil || c.mayUse("grep_search") || !c.mayUse("edit") {
				t.Fatalf("the %s keeps the tools its file lists: %v", role, c.subTools)
			}
			if own := c.ownTools(); !slices.Contains(own, "todo_write") || !slices.Contains(own, "read_file") || slices.Contains(own, "grep_search") {
				t.Fatalf("the %s is told its tools: %v", role, own)
			}
		}
		out := runTool(c, "todo_write", todoArgs([2]string{"write the page", "in_progress"}))
		if want := "Task list saved (0 of 1 done).\n[>] write the page\n"; fmt.Sprint(out.Content) != want {
			t.Fatalf("the %s is answered as todo_write does: %q", role, out.Content)
		}
		for _, e := range ui.events {
			if e.Kind == EvToolEnd && e.IsError {
				t.Fatalf("the %s is not refused: %+v", role, e)
			}
		}
		if own, _ := c.todos.Snapshot(); len(own) != 1 || own[0].Content != "write the page" {
			t.Fatalf("the %s keeps its own list: %+v", role, own)
		}
		if todos, _ := a.State().Snapshot(); len(todos) != 1 || todos[0].Content != "the main step" {
			t.Fatalf("the main task list is untouched by the %s: %+v", role, todos)
		}
	}
}

// A subagent that calls todo_write is answered, is told it has the tool,
// and nothing shows in the main agent's task list.
func TestASubagentsTaskListStaysOffTheScreen(t *testing.T) {
	var seen [][]provider.Message
	srv := fakeQwen(t, []string{
		call("agent", map[string]string{"role": "reviewer", "task": "Review the parser"}),
		call("todo_write", map[string]string{"todos": `[{"content":"read the diff","status":"in_progress"}]`}), // the reviewer
		"No findings.",
		"Reviewed: no findings.",
	}, &seen)
	defer srv.Close()
	ui := &recUI{}
	a, _ := newTestAgent(t, srv.URL, permission.Full, ui, true)
	a.SetSubagents(1)
	if err := a.Run(context.Background(), "review the parser"); err != nil {
		t.Fatal(err)
	}
	if len(seen) != 4 {
		t.Fatalf("want 4 model calls, got %d", len(seen))
	}
	if first := fmt.Sprint(seen[1][1].Content); !strings.Contains(first, "todo_write") {
		t.Fatalf("its tools name todo_write: %q", first)
	}
	if got := fmt.Sprint(seen[2][len(seen[2])-1].Content); !strings.HasPrefix(got, "Task list saved (0 of 1 done).") {
		t.Fatalf("answered as todo_write does: %q", got)
	}
	if todos, _ := a.State().Snapshot(); len(todos) != 0 {
		t.Fatalf("nothing in the main task list: %+v", todos)
	}
	ui.mu.Lock()
	defer ui.mu.Unlock()
	for _, e := range ui.events {
		if e.Kind == EvToolEnd && e.Tool == "todo_write" && e.IsError {
			t.Fatalf("not refused: %+v", e)
		}
	}
}
