package agent

import (
	"fmt"
	"strings"
	"testing"
)

// When a note of Kyro's draws a shorter reply after the report (here the
// task list's open item), the report is what the turn delivers, with its
// "Checked:" block put last.
func TestReportKeptAsTheAnswer(t *testing.T) {
	a, ui, seen := runScript(t, "write app.py", []string{
		call("todo_write", map[string]string{"todos": `[{"content":"write app.py","status":"in_progress"},{"content":"write the docs","status":"pending"}]`}),
		call("write_file", map[string]string{"file_path": "app.py", "content": "print(1)\nprint(2)\nprint(3)\n"}),
		"Made app.py.\n\nChecked:\n- the project's check passed\n\nRun it with python app.py.",
		"The docs are not needed: app.py says it all.",
		"Never sent.",
	}, nil)
	if fired := guidesFired(ui); strings.Join(fired, ",") != "task-list-open" || len(seen) != 4 {
		t.Fatalf("the open item is asked about once: %v, %d calls", fired, len(seen))
	}
	if got := a.Answer(); got != "Made app.py.\n\nRun it with python app.py.\n\nChecked:\n- the project's check passed" {
		t.Fatalf("the answer: %q", got)
	}
	msgs := a.Messages()
	if got := fmt.Sprint(msgs[len(msgs)-1].Content); got != "The docs are not needed: app.py says it all." {
		t.Fatalf("the conversation keeps the reply as it came: %q", got)
	}
}

// What a reply says after its block goes before it; a reply with the block
// last, or with none, stays as it is.
func TestBlockLast(t *testing.T) {
	for in, want := range map[string]string{
		"Done.\n\nChecked:\n- verify passed\n\nRun it with php -S localhost:8000.": "Done.\n\nRun it with php -S localhost:8000.\n\nChecked:\n- verify passed",
		"Checked:\n- verify passed\n\n```\nphp -S x\n```\n\nRun it so.":            "Run it so.\n\nChecked:\n- verify passed\n\n```\nphp -S x\n```",
		"Done.\n\nChecked:\n- verify passed":                                       "Done.\n\nChecked:\n- verify passed",
		"All good.":                                                                "All good.",
	} {
		if got := blockLast(in); got != want {
			t.Errorf("%q:\n%q\nwant\n%q", in, got, want)
		}
	}
}
