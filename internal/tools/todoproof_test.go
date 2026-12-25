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
	for _, want := range []string{"[>] add the parser (held: not proven)\n[ ] update the docs", `Not ticked: "add the parser". Files changed since it started, and nothing has proved them since: run verify with checks that run what you built, and Kyro marks it completed.`, `end your reply with "Not verified:" and why`} {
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

// A changed page held for proof names what its proof still lacks: after a
// verify that passed, only the pictures to take and the review of those
// taken. Once they are done Kyro ticks it itself.
func TestTodoHeldNamesThePictures(t *testing.T) {
	withBrowser(t, true)
	env := newEnv(t)
	env.Checks = []string{"true"}
	run(t, env, TodoWrite{}, todoList("make the page=in_progress"))
	run(t, env, WriteFile{}, map[string]any{"file_path": "index.html", "content": "<h1>Shop</h1>\n<p>Open daily.</p>\n<p>Call us.</p>\n"})
	run(t, env, Verify{}, nil)
	r := run(t, env, TodoWrite{}, todoList("make the page=completed"))
	if !strings.Contains(r.Content, `Not ticked: "make the page". verify passed after the last change; still to do: take `+ShotWideName+" of index.html and "+ShotNarrowName+" of index.html (screenshot tool), and Kyro marks it completed") || strings.Contains(r.Content, "run verify") {
		t.Fatalf("the pictures are named: %s", r.Content)
	}
	env.State.AddPicture(Pic{Place: "index.html", W: 1280, H: 800, Own: true})
	env.State.AddPicture(Pic{Place: "index.html", W: 390, H: 844, Own: true})
	r = run(t, env, TodoWrite{}, todoList("make the page=completed"))
	if !strings.Contains(r.Content, "verify passed after the last change; still to do: write seen:, wrong: and missing: for the pictures #1 and #2, and Kyro marks it completed") || strings.Contains(r.Content, "take ") || strings.Contains(r.Content, "run verify") {
		t.Fatalf("taken, the pictures' list is named: %s", r.Content)
	}
	if done := env.State.TickProven(); len(done) != 0 {
		t.Fatalf("not proven yet: %v", done)
	}
	env.State.ReviewPictures("", reviewed+"\n"+reviewed)
	if done := env.State.TickProven(); len(done) != 1 || done[0] != "make the page" || env.State.TodosOpen() {
		t.Fatalf("pictured and reviewed, Kyro ticks it: %v", done)
	}
	if r := run(t, env, TodoWrite{}, todoList("make the page=completed")); r.Display != "1 of 1 done" {
		t.Fatalf("pictured, it is ticked: %+v", r)
	}
}

// A tick held while the model went on twice from its pictures without
// writing what it saw puts that review first, as the pictures and verify
// wait for it, then what the proof still lacks; Kyro ticks it itself.
func TestTodoHeldPutsAnOwedReviewFirst(t *testing.T) {
	withBrowser(t, true)
	env := newEnv(t)
	env.Checks = []string{"true"}
	run(t, env, TodoWrite{}, todoList("make the page=in_progress"))
	run(t, env, WriteFile{}, map[string]any{"file_path": "index.html", "content": "<h1>Shop</h1>\n<p>Open daily.</p>\n<p>Call us.</p>\n"})
	env.State.AddPicture(Pic{Place: "index.html", W: 1280, H: 800, Own: true})
	env.State.ReviewPictures("", "Looks right.")
	env.State.ReviewPictures("", "Now the phone.")
	r := run(t, env, TodoWrite{}, todoList("make the page=completed"))
	want := `Not ticked: "make the page". You went on twice without writing what you saw in #1 index.html 1280×800: write seen:, wrong: and missing: (none where none) for each in your next message, then run verify with checks that run what you built, take ` + ShotNarrowName + " of index.html (screenshot tool), and Kyro marks it completed."
	if !strings.Contains(r.Content, want) || strings.Contains(r.Content, "Not run:") {
		t.Fatalf("the review first: %s", r.Content)
	}
}

// A change of pages alone, in a project with no checks of its own, is
// proven by its pictures: a tick held for it names only the pictures and
// their review, never verify, which refuses a check that only fetches a
// page's files and says so; once they are taken and reviewed, the tick
// holds.
func TestTodoHeldOnPagesNamesOnlyThePictures(t *testing.T) {
	withBrowser(t, true)
	env := newEnv(t)
	run(t, env, TodoWrite{}, todoList("make the page=in_progress"))
	run(t, env, WriteFile{}, map[string]any{"file_path": "index.html", "content": "<h1>Shop</h1>\n<p>Open daily.</p>\n<p>Call us.</p>\n"})
	r := run(t, env, TodoWrite{}, todoList("make the page=completed"))
	want := `Not ticked: "make the page". Its pictures prove a change of pages; still to do: take ` + ShotWideName + " of index.html and " + ShotNarrowName + " of index.html (screenshot tool), and Kyro marks it completed."
	if !strings.Contains(r.Content, want) || strings.Contains(r.Content, "verify") {
		t.Fatalf("the pictures alone: %s", r.Content)
	}
	v := run(t, env, Verify{}, map[string]any{"checks": []any{"curl -fsS http://localhost:8262/index.html | grep -q Shop"}})
	if !v.IsError || !strings.Contains(v.Content, "a page is proven by its pictures") || strings.Contains(v.Content, "curl -fsS localhost:$KYRO_PORT/route") {
		t.Fatalf("verify of a page's file: %+v", v)
	}
	env.State.AddPicture(Pic{Place: "index.html", W: 1280, H: 800, Own: true})
	env.State.AddPicture(Pic{Place: "index.html", W: 390, H: 844, Own: true})
	env.State.ReviewPictures("", reviewed+"\n"+reviewed)
	if r := run(t, env, TodoWrite{}, todoList("make the page=completed")); r.Display != "1 of 1 done" {
		t.Fatalf("pictured and reviewed, it is ticked: %+v", r)
	}
}

// A held item sent as completed again, with nothing proved since, stays
// held: it is held to the same changes as at the first tick, whether it
// was started or ticked at once.
func TestHeldTickSentAgainStaysHeld(t *testing.T) {
	for _, first := range []string{"pending", "in_progress"} {
		env := newEnv(t)
		env.Checks = []string{"true"}
		run(t, env, TodoWrite{}, todoList("build it="+first))
		run(t, env, WriteFile{}, map[string]any{"file_path": "app.py", "content": "print('one')\nprint('two')\nprint('three')\n"})
		for try := 1; try <= 2; try++ {
			r := run(t, env, TodoWrite{}, todoList("build it=completed"))
			if list, _ := env.State.Snapshot(); list[0].Status != "in_progress" || !list[0].Held || r.Display != "0 of 1 done · 1 held for proof" {
				t.Fatalf("%s, tick %d: held while nothing proved it: %+v %+v", first, try, r, list)
			}
		}
		if r := run(t, env, Verify{}, nil); r.IsError {
			t.Fatal(r.Content)
		}
		if r := run(t, env, TodoWrite{}, todoList("build it=completed")); r.Display != "1 of 1 done" {
			t.Fatalf("%s: proven, it is ticked: %+v", first, r)
		}
	}
}

// An item marked in progress only after its work was done changed nothing
// since it started: its work is what changed since the list was last
// written before it started, and it is held to it. Items each with a small
// change of their own after they started are ticked, as before.
func TestTodoMarkedInProgressAfterItsWork(t *testing.T) {
	env := newEnv(t)
	env.Checks = []string{"true"}
	run(t, env, TodoWrite{}, todoList("plan it=completed", "build it=pending"))
	run(t, env, WriteFile{}, map[string]any{"file_path": "app.py", "content": "print('one')\nprint('two')\nprint('three')\n"})
	run(t, env, TodoWrite{}, todoList("plan it=completed", "build it=in_progress"))
	r := run(t, env, TodoWrite{}, todoList("plan it=completed", "build it=completed"))
	if list, _ := env.State.Snapshot(); list[1].Status != "in_progress" || !list[1].Held || r.Display != "1 of 2 done · 1 held for proof" {
		t.Fatalf("held to the work done before it started: %+v %+v", r, list)
	}

	env = newEnv(t)
	env.Checks = []string{"true"}
	run(t, env, TodoWrite{}, todoList("fix a=in_progress", "fix b=pending"))
	env.State.MarkChange(filepath.Join(env.Root, "a.go"), Delta{Added: 1, Removed: 1, Sized: true})
	if r := run(t, env, TodoWrite{}, todoList("fix a=completed", "fix b=in_progress")); r.Display != "1 of 2 done" {
		t.Fatalf("a one-line fix is ticked: %+v", r)
	}
	env.State.MarkChange(filepath.Join(env.Root, "b.go"), Delta{Added: 1, Removed: 1, Sized: true})
	if r := run(t, env, TodoWrite{}, todoList("fix a=completed", "fix b=completed")); r.Display != "2 of 2 done" {
		t.Fatalf("each item's own one-line fix is ticked: %+v", r)
	}
}
