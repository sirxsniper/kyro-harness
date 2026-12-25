package agent

import (
	"fmt"
	"strings"
	"testing"
)

// An item ticked on unproven code is kept in progress, and the finish note
// names it: it is done once its change is proven, or the reply says it is
// not verified. A reply that says so ends the turn with the list as it is.
func TestHeldItemIsNamedAtTheFinish(t *testing.T) {
	a, ui, seen := runScript(t, "write add.py", []string{
		call("todo_write", map[string]string{"todos": `[{"content":"write add.py","status":"in_progress"}]`}),
		call("write_file", map[string]string{"file_path": "add.py", "content": "import sys\nprint(int(sys.argv[1]) + int(sys.argv[2]))\n"}),
		call("todo_write", map[string]string{"todos": `[{"content":"write add.py","status":"completed"}]`}),
		"Done.", "Done.", "Done.", "Done.",
		"Not verified: Python is not installed here.",
		"Never sent.",
	}, func(a *Agent, root string) { a.cfg.Checks, a.env.Checks = nil, nil })
	if res := lastText(seen[3]); !strings.Contains(res, "Task list saved (0 of 1 done).\n[>] write add.py (held: not proven)") || !strings.Contains(res, `Not ticked: "write add.py".`) {
		t.Fatalf("the tick is held: %s", res)
	}
	if todos, _ := a.State().Snapshot(); len(todos) != 1 || todos[0].Status != "in_progress" || !todos[0].Held {
		t.Fatalf("the list: %+v", todos)
	}
	// Two asks for proof, then the finish note that names the held item,
	// then the note that the reply must say the work is not verified.
	finish := fmt.Sprint(last(seen[6]).Content)
	if !strings.Contains(finish, `[Kyro] Your task list still has unfinished items: "write add.py".`) || !strings.Contains(finish, `Kyro kept "write add.py" in progress, as nothing proved the files changed for it`) {
		t.Fatalf("the finish note: %s", finish)
	}
	if got := guidesFired(ui); strings.Join(got, ",") != "task-list-open" {
		t.Fatalf("guides: %v", got)
	}
	if len(seen) != 8 {
		t.Fatalf("the unproven-work note comes once, after the finish note, and the reply that says so ends the turn: %d calls", len(seen))
	}
}

// The note that the task list has not changed for a while is not given
// while Kyro holds an item for its proof: the model did tick it, and the
// hold says what it waits for. Without a held item it is given as before.
func TestStaleListNoteWaitsForAHeldItem(t *testing.T) {
	stale := func(tick string) ([]string, [][]string) {
		replies := []string{
			call("todo_write", map[string]string{"todos": `[{"content":"write add.py","status":"in_progress"}]`}),
			call("write_file", map[string]string{"file_path": "add.py", "content": "import sys\nprint(int(sys.argv[1]) + int(sys.argv[2]))\n"}),
			call("todo_write", map[string]string{"todos": `[{"content":"write add.py","status":"` + tick + `"}]`}),
		}
		for i := range staleTodoCalls + 1 {
			replies = append(replies, call("run_shell_command", map[string]string{"command": fmt.Sprintf("echo step %d", i)}))
		}
		replies = append(replies, "Not verified: Python is not installed here.", "Not verified: Python is not installed here.", "Never sent.")
		_, ui, seen := runScript(t, "write add.py", replies, func(a *Agent, root string) { a.cfg.Checks, a.env.Checks = nil, nil })
		var notes [][]string
		for _, req := range seen {
			notes = append(notes, []string{noteIn(last(req))})
		}
		return guidesFired(ui), notes
	}
	fired, notes := stale("completed")
	for i, n := range notes {
		if strings.Contains(n[0], "has not changed in the last") {
			t.Fatalf("request %d: the stale-list note while the item is held: %s", i, n[0])
		}
	}
	for _, g := range fired {
		if strings.HasPrefix(g, "task-list-update") {
			t.Fatalf("guides: %v", fired)
		}
	}
	fired, _ = stale("in_progress")
	found := false
	for _, g := range fired {
		found = found || strings.HasPrefix(g, "task-list-update")
	}
	if !found {
		t.Fatalf("an item left in progress, not held, gets the note: %v", fired)
	}
}
