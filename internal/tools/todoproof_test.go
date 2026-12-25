package tools

import (
	"path/filepath"
	"strings"
	"testing"
)

// todoList is a task list of items, each "content=status".
func todoList(items ...string) map[string]any {
	var list []any
	for _, it := range items {
		c, st, _ := strings.Cut(it, "=")
		list = append(list, map[string]any{"content": c, "status": st})
	}
	return map[string]any{"todos": list}
}

// An item is ticked only once the work it changed is proven: marked
// completed after a change of code with no verify since, it stays in
// progress, held for proof, and the model is told what proves it. After a
// verify it is ticked.
func TestTodoTickedOnlyOnProvenWork(t *testing.T) {
	env := newEnv(t)
	env.Checks = []string{"true"}
	run(t, env, TodoWrite{}, todoList("add the parser=in_progress", "update the docs=pending"))
	run(t, env, WriteFile{}, map[string]any{"file_path": "parse.py", "content": "def parse(s):\n    return s.split(',')\n\nprint(parse('a,b'))\n"})
	r := run(t, env, TodoWrite{}, todoList("add the parser=completed", "update the docs=pending"))
	list, _ := env.State.Snapshot()
	if r.IsError || list[0].Status != "in_progress" || !list[0].Held || r.Display != "0 of 2 done · 1 held for proof" {
		t.Fatalf("held: %+v %+v", r, list)
	}
	for _, want := range []string{"[>] add the parser (held: not proven)\n[ ] update the docs", `Not ticked: "add the parser". Files changed since it started, and nothing has proved them since: run verify with checks that run what you built, then mark it completed.`, `end your reply with "Not verified:" and why`} {
		if !strings.Contains(r.Content, want) {
			t.Fatalf("the result lacks %q: %s", want, r.Content)
		}
	}
	// Sent again in progress, it stays held; a verify proves it, and the
	// tick holds.
	run(t, env, TodoWrite{}, todoList("add the parser=in_progress", "update the docs=pending"))
	if list, _ := env.State.Snapshot(); !list[0].Held {
		t.Fatal("still held while nothing proved it")
	}
	if r := run(t, env, Verify{}, nil); r.IsError {
		t.Fatal(r.Content)
	}
	r = run(t, env, TodoWrite{}, todoList("add the parser=completed", "update the docs=in_progress"))
	list, _ = env.State.Snapshot()
	if r.IsError || list[0].Status != "completed" || list[0].Held || r.Display != "1 of 2 done" || strings.Contains(r.Content, "Not ticked") {
		t.Fatalf("ticked after the verify: %+v", r)
	}
	// The docs need no proof.
	run(t, env, WriteFile{}, map[string]any{"file_path": "README.md", "content": "# Parser\n\nSplits on commas.\n"})
	if r := run(t, env, TodoWrite{}, todoList("add the parser=completed", "update the docs=completed")); r.Display != "2 of 2 done" || env.State.TodosOpen() {
		t.Fatalf("a change of the docs: %+v", r)
	}
}

// An item never started and ticked at once is the work since the list was
// last written; one done before the change stays done; and a subagent's own
// list is its own.
func TestTodoTickOfWorkSinceTheList(t *testing.T) {
	env := newEnv(t)
	env.Checks = []string{"true"}
	run(t, env, TodoWrite{}, todoList("plan it=completed", "build it=pending"))
	run(t, env, WriteFile{}, map[string]any{"file_path": "app.py", "content": "print('one')\nprint('two')\nprint('three')\n"})
	r := run(t, env, TodoWrite{}, todoList("plan it=completed", "build it=completed"))
	if list, _ := env.State.Snapshot(); list[0].Status != "completed" || list[1].Status != "in_progress" || r.Display != "1 of 2 done · 1 held for proof" {
		t.Fatalf("the item never started is held, the one done before is not: %+v", list)
	}
	sub := *env
	sub.Sub, sub.State = "builder", NewState()
	sub.State.MarkChanged(filepath.Join(env.Root, "app.py"))
	if r := run(t, &sub, TodoWrite{}, todoList("build it=completed")); r.Display != "1 of 1 done" {
		t.Fatalf("a subagent's own list: %+v", r)
	}
}

// A changed page held for proof names the pictures it needs.
func TestTodoHeldNamesThePictures(t *testing.T) {
	withBrowser(t, true)
	env := newEnv(t)
	env.Checks = []string{"true"}
	run(t, env, TodoWrite{}, todoList("make the page=in_progress"))
	run(t, env, WriteFile{}, map[string]any{"file_path": "index.html", "content": "<h1>Shop</h1>\n<p>Open daily.</p>\n<p>Call us.</p>\n"})
	run(t, env, Verify{}, nil)
	r := run(t, env, TodoWrite{}, todoList("make the page=completed"))
	if !strings.Contains(r.Content, "run verify with checks that run what you built, take "+ShotWideName+" and "+ShotNarrowName+" (screenshot tool), then mark it completed") {
		t.Fatalf("the pictures are named: %s", r.Content)
	}
	shootBoth(env.State)
	if r := run(t, env, TodoWrite{}, todoList("make the page=completed")); r.Display != "1 of 1 done" {
		t.Fatalf("pictured, it is ticked: %+v", r)
	}
}
