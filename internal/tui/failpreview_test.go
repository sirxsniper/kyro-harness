package tui

import (
	"fmt"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/sirxsniper/kyro-harness/internal/agent"
)

func stripAll(lines []string) []string {
	out := make([]string, len(lines))
	for i, l := range lines {
		out[i] = ansi.Strip(l)
	}
	return out
}

const unittestFail = "exit_code: 1\nstdout:\n..F.....\nstderr:\n" +
	"======================================================================\n" +
	"FAIL: test_untag_missing (test_notes.TagTests.test_untag_missing)\n" +
	"----------------------------------------------------------------------\n" +
	"Traceback (most recent call last):\n" +
	"  File \"/home/sam/code/notes/test_notes.py\", line 812, in test_untag_missing\n" +
	"    self.assertEqual(rc, 1)\n" +
	"AssertionError: 0 != 1\n\n" +
	"----------------------------------------------------------------------\n" +
	"Ran 111 tests in 0.402s\n\n" +
	"FAILED (failures=1)\n" +
	"The command failed. Read the error above and fix its cause before running it again; do not repeat it unchanged.\n"

const goTestFail = "exit_code: 1\nstdout:\n--- FAIL: TestAdd (0.00s)\n    calc_test.go:7: Add(2, 3) = -1, want 5\nFAIL\nexit status 1\nFAIL\texample.com/calc\t0.002s\n" +
	"The command failed. Read the error above and fix its cause before running it again; do not repeat it unchanged.\n"

const pytestFail = "exit_code: 1\nstdout:\n" +
	"============================= test session starts ==============================\n" +
	"platform linux -- Python 3.12.3, pytest-8.0.0\ncollected 3 items\n\n" +
	"test_calc.py .F.                                                         [100%]\n\n" +
	"=================================== FAILURES ===================================\n" +
	"___________________________________ test_add ___________________________________\n\n" +
	"    def test_add():\n>       assert add(2, 3) == 5\nE       assert -1 == 5\n\n" +
	"test_calc.py:5: AssertionError\n" +
	"=========================== short test summary info ============================\n" +
	"FAILED test_calc.py::test_add - assert -1 == 5\n" +
	"========================= 1 failed, 2 passed in 0.03s ==========================\n"

func TestFailingRunsShowWhatFailed(t *testing.T) {
	got := stripAll(outputPreview(unittestFail, true, false, 0))
	want := []string{"FAIL: test_untag_missing (test_notes.TagTests.test_untag_missing)", "AssertionError: 0 != 1", "FAILED (failures=1)"}
	if len(got) != 4 || strings.Join(got[:3], "|") != strings.Join(want, "|") || !strings.HasPrefix(got[3], "… ") {
		t.Fatalf("unittest: %q", got)
	}
	got = stripAll(outputPreview(goTestFail, true, false, 0))
	if len(got) != 4 || got[0] != "--- FAIL: TestAdd (0.00s)" || strings.TrimSpace(got[1]) != "calc_test.go:7: Add(2, 3) = -1, want 5" || !strings.HasPrefix(got[2], "FAIL") {
		t.Fatalf("go test: %q", got)
	}
	got = stripAll(outputPreview(pytestFail, true, false, 0))
	if len(got) != 4 || got[0] != "test_calc.py:5: AssertionError" || got[1] != "FAILED test_calc.py::test_add - assert -1 == 5" || !strings.Contains(got[2], "1 failed, 2 passed") {
		t.Fatalf("pytest: %q", got)
	}
	// Nothing that says what failed: the last lines, as before, and never
	// Kyro's own note to the model.
	plain := "exit_code: -1\nstdout:\none\ntwo\nthree\nfour\nfive\nThe command timed out after 2m0s. If it needs longer, run it again with a longer timeout.\n"
	got = stripAll(outputPreview(plain, true, false, 0))
	if strings.Join(got[:3], "|") != "three|four|five" || strings.Contains(strings.Join(got, "|"), "timed out") {
		t.Fatalf("fallback: %q", got)
	}
	// One line left out would take the row that says so: all five show.
	five := "exit_code: 1\nstdout:\nFAIL: test_a (t.T)\nValueError: bad\nt.py:3: in test_a\nx\nFAILED (failures=1)\n"
	got = stripAll(outputPreview(five, true, false, 0))
	if strings.Join(got, "|") != "FAIL: test_a (t.T)|ValueError: bad|t.py:3: in test_a|x|FAILED (failures=1)" {
		t.Fatalf("five lines: %q", got)
	}
	// Lines cut from the output before it came still need the row.
	got = stripAll(outputPreview(five, true, false, 3))
	if len(got) != 5 || got[3] != "FAILED (failures=1)" || got[4] != "… 4 more lines · ctrl+o" {
		t.Fatalf("five lines and three cut: %q", got)
	}
	six := "exit_code: 1\nstdout:\nFAIL: test_a (t.T)\nValueError: bad\nt.py:3: in test_a\nx\ny\nFAILED (failures=1)\n"
	got = stripAll(outputPreview(six, true, false, 0))
	if strings.Join(got, "|") != "FAIL: test_a (t.T)|ValueError: bad|t.py:3: in test_a|FAILED (failures=1)|… 2 more lines · ctrl+o" {
		t.Fatalf("six lines: %q", got)
	}
	// What worked shows its start.
	got = stripAll(outputPreview("exit_code: 0\nstdout:\na\nb\nc\nd\ne\n", false, false, 0))
	if strings.Join(got[:3], "|") != "a|b|c" {
		t.Fatalf("success: %q", got)
	}
}

func verifyOut(pass int, fail bool) string {
	var b strings.Builder
	if fail {
		b.WriteString("FAIL  go test ./...  (1.2s)\n--- FAIL: TestAdd (0.00s)\n    calc_test.go:7: Add(2, 3) = -1, want 5\nFAIL\nFAIL\texample.com/calc\t0.002s\n\n")
	}
	for i := 1; i <= pass; i++ {
		fmt.Fprintf(&b, "PASS  sh .kyro/checks/c%d.sh  (300ms) · check %d: ok\n", i, i)
	}
	if fail {
		b.WriteString("\nVerify failed. Fix the failures above, then run verify again.")
	} else {
		b.WriteString("\nAll checks passed.")
	}
	return b.String()
}

func TestVerifyResultIsDrawnCheckByCheck(t *testing.T) {
	e := agent.Event{Kind: agent.EvToolEnd, Tool: "verify", Summary: "the project's checks", Display: "8 checks passed", Output: verifyOut(8, false)}
	rows := strings.Split(ansi.Strip(renderToolEnd(e, 120, false)), "\n")
	if len(rows) != 5 || rows[1] != "  │ ✓ sh .kyro/checks/c1.sh (300ms) · check 1: ok" || rows[4] != "  │ … and 5 more passed" {
		t.Fatalf("all pass, 4 rows under the line: %q", rows)
	}
	e.Output, e.IsError, e.Display = verifyOut(2, true), true, "2 of 3 checks passed"
	rows = strings.Split(ansi.Strip(renderToolEnd(e, 120, false)), "\n")
	want := []string{"  │ ✗ go test ./... (1.2s)", "  │     --- FAIL: TestAdd (0.00s)", "  │     calc_test.go:7: Add(2, 3) = -1, want 5", "  │ ✓ 2 passed",
		"  │ … 2 more lines · ctrl+o"}
	if strings.Join(rows[1:], "|") != strings.Join(want, "|") {
		t.Fatalf("a failure:\n%s", strings.Join(rows, "\n"))
	}
	// The row counts every line of a failure that is not drawn, one as a
	// line.
	e.Output = "FAIL  go test ./...  (1.2s)\n--- FAIL: TestAdd (0.00s)\n    calc_test.go:7: Add(2, 3) = -1, want 5\nFAIL\n\nVerify failed. Fix the failures above, then run verify again."
	if rows := strings.Split(ansi.Strip(renderToolEnd(e, 120, false)), "\n"); rows[len(rows)-1] != "  │ … 1 more line · ctrl+o" {
		t.Fatalf("one hidden line:\n%s", strings.Join(rows, "\n"))
	}
	// A check script changed since it was agreed is a failure of its own.
	e.Output = "FAIL  .kyro/checks/c1.sh changed since the checks were agreed with the plan: put it back as it was\n\n" + verifyOut(1, false)
	if rows := strings.Split(ansi.Strip(renderToolEnd(e, 120, false)), "\n"); len(rows) != 3 || !strings.HasPrefix(rows[1], "  │ ✗ .kyro/checks/c1.sh changed since") || rows[2] != "  │ ✓ 1 passed" {
		t.Fatalf("changed script: %q", rows)
	}
	// ctrl+o still shows everything.
	e.Output = verifyOut(2, true)
	if full := ansi.Strip(renderToolEnd(e, 120, true)); !strings.Contains(full, "example.com/calc") || !strings.Contains(full, "PASS  sh .kyro/checks/c2.sh") {
		t.Fatalf("expanded: %s", full)
	}
}

func TestLongErrorReasonIsShownWhole(t *testing.T) {
	reason := "old_string not found in notes/cli.py: the text you gave appears nowhere in the file, not even with its spaces evened out"
	e := agent.Event{Kind: agent.EvToolEnd, Tool: "edit", Summary: "notes/cli.py", Display: reason, IsError: true, Output: reason + ". Read the lines again."}
	// The reason is read once, whole, under the line, which names the file.
	for _, w := range []int{80, 100, 120, 160} {
		for _, d := range []string{reason, reason[:80] + "…"} {
			e.Display = d
			rows := strings.Split(ansi.Strip(renderToolEnd(e, w, false)), "\n")
			if len(rows) == 1 && d == reason && strings.HasSuffix(rows[0], "notes/cli.py · "+reason) {
				continue // the line has room for all of it
			}
			if strings.TrimRight(rows[0], " ") != "  ✗ Edit        notes/cli.py" || len(rows) < 2 || len(rows) > 3 {
				t.Fatalf("%d: rows: %q", w, rows)
			}
			got := strings.TrimPrefix(rows[1], "  │ ")
			if len(rows) == 3 {
				got += " " + strings.TrimPrefix(rows[2], "  │ ")
			}
			if !strings.HasPrefix(got, reason) || strings.Count(strings.Join(rows, " "), "old_string not found") != 1 {
				t.Fatalf("%d: the reason is not whole, or shown twice: %q", w, rows)
			}
		}
	}
	// A display of its own stays on the line, the reason under it.
	e.Display, e.Output = "declined", reason
	rows := strings.Split(ansi.Strip(renderToolEnd(e, 120, false)), "\n")
	if !strings.HasSuffix(strings.TrimRight(rows[0], " "), "notes/cli.py · declined") || len(rows) < 2 || !strings.HasPrefix(rows[1], "  │ "+reason[:40]) {
		t.Fatalf("own display: %q", rows)
	}
}

// A command that worked keeps its own words, even when they read like
// Kyro's notes on a failure.
func TestSuccessKeepsItsOwnWords(t *testing.T) {
	e := agent.Event{Kind: agent.EvToolEnd, Tool: "run_shell_command", Summary: "ruff check .", Display: "exit 0 · 0.2s",
		Output: "exit_code: 0\nstdout:\nAll checks passed!\n"}
	rows := strings.Split(ansi.Strip(renderToolEnd(e, 100, false)), "\n")
	if len(rows) != 2 || rows[1] != "  │ All checks passed!" {
		t.Fatalf("rows: %q", rows)
	}
	// Kyro's note on a long output is never the command's.
	e.Output = "exit_code: 0\nstdout:\nbuilt\n[output was long; the full text is in /tmp/x.txt]\n"
	if out := ansi.Strip(renderToolEnd(e, 100, false)); strings.Contains(out, "output was long") || !strings.Contains(out, "built") {
		t.Fatalf("%s", out)
	}
	// A failed one drops Kyro's notes, and a check script's own pass line is
	// still read as its output.
	e.Output, e.IsError, e.Display = "exit_code: 1\nstdout:\nAll checks passed!\nnotes.py:4:1: F401 'os' imported but unused\n"+
		"The command failed. Read the error above and fix its cause before running it again; do not repeat it unchanged.\n", true, "exit 1 · 0.3s"
	if out := ansi.Strip(renderToolEnd(e, 100, false)); strings.Contains(out, "The command failed") || !strings.Contains(out, "F401") {
		t.Fatalf("%s", out)
	}
}
