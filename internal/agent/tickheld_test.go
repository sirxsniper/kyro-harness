package agent

import (
	"fmt"
	"strings"
	"testing"
)

// An item Kyro held for proof is ticked by Kyro once the proof comes: at
// the turn's end no turn is spent asking the model to tick it, and the
// reply with the report stays the answer.
func TestProvenHeldItemTickedAtTheEnd(t *testing.T) {
	report := "Made app.py.\n\nChecked:\n- the project's check passed"
	a, ui, seen := runScript(t, "write app.py", []string{
		call("todo_write", map[string]string{"todos": `[{"content":"write app.py","status":"in_progress"}]`}),
		call("write_file", map[string]string{"file_path": "app.py", "content": "print(1)\nprint(2)\nprint(3)\n"}),
		call("todo_write", map[string]string{"todos": `[{"content":"write app.py","status":"completed"}]`}),
		report,
		"All items are now marked completed.",
		"Never sent.",
	}, nil)
	if res := lastText(seen[3]); !strings.Contains(res, `Not ticked: "write app.py". Files changed since it started, and nothing has proved them since: run verify with checks that run what you built, and Kyro marks it completed.`) {
		t.Fatalf("held: %s", res)
	}
	if len(seen) != 4 || len(guidesFired(ui)) != 0 {
		t.Fatalf("the report ends the turn: %d calls, guides %v", len(seen), guidesFired(ui))
	}
	if todos, _ := a.State().Snapshot(); len(todos) != 1 || todos[0].Status != "completed" || todos[0].Held {
		t.Fatalf("Kyro ticked it: %+v", todos)
	}
	if msgs := a.Messages(); fmt.Sprint(msgs[len(msgs)-1].Content) != report {
		t.Fatalf("the last reply: %v", msgs[len(msgs)-1].Content)
	}
}

// Ticked by Kyro as soon as a verify proves the work, the model is told
// so after that call, and needs no tick of its own.
func TestProvenHeldItemTickedAfterVerify(t *testing.T) {
	a, _, seen := runScript(t, "write app.py", []string{
		call("todo_write", map[string]string{"todos": `[{"content":"write app.py","status":"in_progress"}]`}),
		call("write_file", map[string]string{"file_path": "app.py", "content": "print(1)\nprint(2)\nprint(3)\n"}),
		call("todo_write", map[string]string{"todos": `[{"content":"write app.py","status":"completed"}]`}),
		call("verify", map[string]string{"checks": `["python app.py | grep -q 3"]`}),
		"Made app.py.\n\nChecked:\n- verify passed",
		"Never sent.",
	}, func(a *Agent, root string) { a.cfg.Checks, a.env.Checks = []string{"true"}, []string{"true"} })
	if note := noteIn(last(seen[4])); !strings.Contains(note, `The work is proven now, so Kyro marked "write app.py" completed.`) {
		t.Fatalf("told after the verify: %s", lastText(seen[4]))
	}
	if todos, _ := a.State().Snapshot(); todos[0].Status != "completed" || len(seen) != 5 {
		t.Fatalf("ticked, and the turn ends on the report: %+v, %d calls", todos, len(seen))
	}
}
