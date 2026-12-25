package agent

import (
	"fmt"
	"strings"
	"testing"
)

// When a note of Kyro's that asks nothing of the work draws a shorter reply
// after the report (here the task list's open item), the turn delivers the
// report's words, then that reply, then the report's "Checked:" block.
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
	if got := a.Answer(); got != "Made app.py.\n\nRun it with python app.py.\n\nThe docs are not needed: app.py says it all.\n\nChecked:\n- the project's check passed" {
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
		// A heading of its own owns the paragraph under it.
		"Fixed the typo.\n\n### Checked\n\nI read the line back: it says \"install\".": "Fixed the typo.\n\n### Checked\n\nI read the line back: it says \"install\".",
		"Wrote add.py.\n\n**Not verified**\n\nPython is not installed here.":           "Wrote add.py.\n\n**Not verified**\n\nPython is not installed here.",
		"Checked:\n\nI ran it: 3 passed.\n\nRun it with sh app.sh.":                    "Run it with sh app.sh.\n\nChecked:\n\nI ran it: 3 passed.",
	} {
		if got := blockLast(in); got != want {
			t.Errorf("%q:\n%q\nwant\n%q", in, got, want)
		}
	}
}

// A note of Kyro's about the proof (not proven, checks failing) draws a
// reply that stands for itself: the answer is that reply, never the report
// before the note, which said the work was checked.
func TestAnswerAfterAProofNoteIsTheReply(t *testing.T) {
	const admit = "**Not verified** — Python is not installed here, so add.py never ran."
	a, _, seen := runScript(t, "write add.py", []string{
		call("write_file", map[string]string{"file_path": "add.py", "content": "import sys\nprint(int(sys.argv[1]) + int(sys.argv[2]))\n"}),
		"Done.\n\nChecked:\n- read the code",
		"Done, it works.\n\nChecked:\n- read the code again",
		"It is done.\n\nChecked:\n- add.py adds two numbers",
		admit,
		"Never sent.",
	}, func(a *Agent, _ string) { a.cfg.Checks, a.env.Checks = nil, nil })
	if len(seen) != 5 {
		t.Fatalf("%d calls", len(seen))
	}
	if got := a.Answer(); got != admit {
		t.Fatalf("the answer: %q", got)
	}

	// Asked for proof after saying it was not verified, the model proves
	// it: the answer is what it says then, not the admission before.
	a, _, _ = runScript(t, "write app.sh", []string{
		call("write_file", map[string]string{"file_path": "app.sh", "content": "echo 41\necho 42\necho 43\n"}),
		"Made app.sh.\n\nNot verified: I did not run it.",
		call("verify", map[string]string{"checks": `["sh app.sh | grep -qx 43"]`}),
		"Ran it: verify passed, app.sh prints 41, 42 and 43.",
		"Never sent.",
	}, func(a *Agent, _ string) { a.cfg.Checks, a.env.Checks = nil, nil })
	if got := a.Answer(); got != "Ran it: verify passed, app.sh prints 41, 42 and 43." {
		t.Fatalf("the answer after the proof: %q", got)
	}

	// The checks fail after the report, and the replies after it change
	// nothing: the answer is the last of them, not the report.
	a, _, _ = runScript(t, "write app.sh", []string{
		call("write_file", map[string]string{"file_path": "app.sh", "content": "echo 44\n"}),
		"Made app.sh.\n\nChecked:\n- the project's check passed",
		"44 is right; I leave it.",
		"44 is right; I leave it as it is.",
		"Never sent.",
	}, func(a *Agent, _ string) {
		a.cfg.Checks, a.env.Checks = []string{"sh app.sh | grep -qx 43"}, []string{"sh app.sh | grep -qx 43"}
	})
	if got := a.Answer(); got != "44 is right; I leave it as it is." || !a.state.ChecksFailed() {
		t.Fatalf("the answer with the checks failing: %q", got)
	}
}
