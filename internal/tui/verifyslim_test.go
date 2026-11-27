package tui

import (
	"fmt"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/sirxsniper/kyro-harness/internal/agent"
)

// twoLongFailures is a verify result whose two failures each print more
// lines than the conversation keeps.
func twoLongFailures() string {
	var b strings.Builder
	b.WriteString("PASS  go build ./...  (1.1s)\n")
	b.WriteString("FAIL  go test ./...  (2.0s)\n--- FAIL: TestCalc (0.00s)\n")
	for i := 0; i < 30; i++ {
		fmt.Fprintf(&b, "    calc_test.go:%d: case %d failed\n", i+1, i)
	}
	b.WriteString("FAIL\nFAIL\texample.com/calc\t0.002s\n\n")
	b.WriteString("FAIL  go vet ./...  (1.0s)\n# example.com/calc\n")
	for i := 0; i < 30; i++ {
		fmt.Fprintf(&b, "./calc.go:%d:2: vet problem %d\n", i+1, i)
	}
	b.WriteString("\nPASS  sh .kyro/checks/a.sh  (300ms) · ok\n")
	b.WriteString("\nVerify failed. Fix the failures above, then run verify again.")
	return b.String()
}

func TestLongVerifyKeepsEveryCheck(t *testing.T) {
	e := agent.Event{Kind: agent.EvToolEnd, Tool: "verify", Summary: "the project's checks", Display: "2 of 4 checks passed",
		IsError: true, Output: twoLongFailures()}
	full := strings.Split(ansi.Strip(renderToolEnd(e, 120, false)), "\n")
	slim := slimTool(e)
	if slim.OutMore == 0 || len(slim.Output) >= len(e.Output) {
		t.Fatalf("nothing was left out: %d more", slim.OutMore)
	}
	rows := strings.Split(ansi.Strip(renderToolEnd(slim, 120, false)), "\n")
	want := []string{
		"  │ ✗ go test ./... (2.0s)",
		"  │     --- FAIL: TestCalc (0.00s)",
		"  │     calc_test.go:1: case 0 failed",
		"  │ ✗ go vet ./... (1.0s)",
		"  │     ./calc.go:1:2: vet problem 0",
		"  │     ./calc.go:30:2: vet problem 29",
		"  │ ✓ 2 passed",
		// 33 and 31 lines of failures, 2 of each drawn
		"  │ … 60 more lines · ctrl+o",
	}
	if strings.Join(rows[1:], "\n") != strings.Join(want, "\n") {
		t.Fatalf("printed:\n%s", strings.Join(rows, "\n"))
	}
	// The kept lines draw the failures as the whole result does, and count
	// the same lines not drawn.
	if strings.Join(full, "\n") != strings.Join(rows, "\n") {
		t.Fatalf("whole:\n%s\nkept:\n%s", strings.Join(full, "\n"), strings.Join(rows, "\n"))
	}
	// The lines that say why a failure failed are kept wherever they are.
	var b strings.Builder
	b.WriteString("FAIL  python3 -m pytest -q  (4.0s)\n")
	for i := 0; i < 40; i++ {
		fmt.Fprintf(&b, "test_notes.py::test_%d PASSED\n", i)
	}
	b.WriteString("E       assert -1 == 5\ntest_calc.py:5: AssertionError\n1 failed, 40 passed\n\nVerify failed. Fix the failures above, then run verify again.")
	e.Output = b.String()
	whole := ansi.Strip(renderToolEnd(e, 120, false))
	kept := ansi.Strip(renderToolEnd(slimTool(e), 120, false))
	if !strings.Contains(kept, "test_calc.py:5: AssertionError") || !strings.HasPrefix(kept, whole) {
		t.Fatalf("whole:\n%s\nkept:\n%s", whole, kept)
	}
}

// A check's own output that reads like verify's closing words does not end
// the reading: the checks after it are still drawn.
func TestCheckOutputIsNotTheClosingWords(t *testing.T) {
	out := "FAIL  sh .kyro/checks/lint.sh  (0.5s)\nAll checks passed!\nnotes.py:4:1: F401 'os' imported but unused\n\n" +
		"FAIL  go test ./...  (1.2s)\n--- FAIL: TestAdd (0.00s)\n\nVerify failed. Fix the failures above, then run verify again."
	e := agent.Event{Kind: agent.EvToolEnd, Tool: "verify", Summary: "the project's checks", Display: "0 of 2 checks passed", IsError: true, Output: out}
	got := ansi.Strip(renderToolEnd(slimTool(e), 120, false))
	if !strings.Contains(got, "✗ sh .kyro/checks/lint.sh") || !strings.Contains(got, "✗ go test ./...") || !strings.Contains(got, "F401") {
		t.Fatalf("%s", got)
	}
	// The whole result in ctrl+o leaves out the words for the model.
	if full := ansi.Strip(renderToolEnd(e, 120, true)); strings.Contains(full, "Verify failed.") || !strings.Contains(full, "TestAdd") {
		t.Fatalf("expanded:\n%s", full)
	}
}

// A result that is not in verify's form is cut as any other output.
func TestOtherVerifyResultIsCutAsOutput(t *testing.T) {
	out := strings.Repeat("a line\n", 60)
	e := slimTool(agent.Event{Kind: agent.EvToolEnd, Tool: "verify", IsError: true, Output: out})
	if e.OutMore != 60+1-40 {
		t.Fatalf("more %d", e.OutMore)
	}
}
