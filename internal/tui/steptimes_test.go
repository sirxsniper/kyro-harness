package tui

import (
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// stepRow is the work view's heading row of a step, found by its name.
func stepRow(t *testing.T, rows []string, name string) string {
	t.Helper()
	for _, r := range rows {
		if strings.HasPrefix(r, name+" ") && (strings.HasSuffix(r, "›") || strings.HasSuffix(r, "⌄")) {
			return r
		}
	}
	t.Fatalf("no %s row:\n%s", name, strings.Join(rows, "\n"))
	return ""
}

// reSpan finds a time as span writes one of a minute or more.
var reSpan = regexp.MustCompile(`\d+m \d+s`)

// endOf is the cell just after the last cell of sub in s.
func endOf(t *testing.T, s, sub string) int {
	t.Helper()
	i := strings.LastIndex(s, sub)
	if i < 0 {
		t.Fatalf("%q not in %q", sub, s)
	}
	return ansi.StringWidth(s[:i+len(sub)])
}

// The work view's steps keep their times in one column and their counts in
// another, whatever each count says: a finished step, a running one with
// no agent, one with agents and one skipped.
func TestWorkViewStepTimesLineUp(t *testing.T) {
	m := memoryModel(t)
	now := time.Now()
	m.a.State().Workflow = &tools.Workflow{Goal: "Add tags", Phase: "review", Started: now.Add(-10 * time.Minute), PlanFile: ".kyro/plans/tags.md",
		PhaseStart: map[string]time.Time{"build": now.Add(-10 * time.Minute), "critique": now.Add(-6*time.Minute - 47*time.Second), "review": now.Add(-110 * time.Second)},
		PhaseEnd:   map[string]time.Time{"build": now.Add(-6*time.Minute - 47*time.Second), "critique": now.Add(-110 * time.Second)}}
	m.fr.runs = func() []agent.Run {
		return []agent.Run{{ID: 1, Role: "builder", Phase: "build", State: "done", Started: now.Add(-9 * time.Minute)}}
	}
	m.work = &workView{}
	for _, w := range []int{80, 60, 44} {
		rows := strings.Split(ansi.Strip(strings.Join(m.workflowDetail(w), "\n")), "\n")
		// The critique is finished and the review runs.
		build, critique, review := stepRow(t, rows, "Build"), stepRow(t, rows, "Critique"), stepRow(t, rows, "Review")
		at := endOf(t, build, span(3*time.Minute+13*time.Second))
		if b := endOf(t, critique, span(4*time.Minute+57*time.Second)); b != at {
			t.Fatalf("%d: the Critique time ends at %d, the Build time at %d:\n%s\n%s", w, b, at, build, critique)
		}
		// The running step's time is read as it is drawn, so a slow run
		// cannot move it on a second.
		if r := endOf(t, review, reSpan.FindString(review)); r != at {
			t.Fatalf("%d: the Review time ends at %d, the Build time at %d:\n%s\n%s", w, r, at, build, review)
		}
		if c, d := endOf(t, critique, "✓"), endOf(t, build, "1/1"); c != d {
			t.Fatalf("%d: the counts end at %d and %d:\n%s\n%s", w, c, d, critique, build)
		}
		for _, r := range []string{build, critique, review} {
			if ansi.StringWidth(r) != w {
				t.Fatalf("%d: a row %d wide: %q", w, ansi.StringWidth(r), r)
			}
		}
		plan := false
		for _, r := range rows {
			if strings.HasPrefix(r, "Plan ") && (strings.HasSuffix(r, "›") || strings.HasSuffix(r, "⌄")) {
				t.Fatalf("%d: no Plan step: %q", w, r)
			}
			plan = plan || r == "Plan · .kyro/plans/tags.md"
		}
		if !plan {
			t.Fatalf("%d: the plan it builds is named:\n%s", w, strings.Join(rows, "\n"))
		}
	}

	// A step with nothing to fix says so after its name; the times hold.
	m.a.State().Workflow.Phase = "final_checks"
	m.a.State().Workflow.PhaseEnd["review"] = now.Add(-75 * time.Second)
	m.a.State().Workflow.PhaseStart["final_checks"] = now.Add(-75 * time.Second)
	rows := strings.Split(ansi.Strip(strings.Join(m.workflowDetail(80), "\n")), "\n")
	fix := stepRow(t, rows, "Fix")
	if !strings.HasPrefix(fix, "Fix · nothing to fix") {
		t.Fatalf("the skipped step: %q", fix)
	}
	final := stepRow(t, rows, "Final checks")
	if a, b := endOf(t, stepRow(t, rows, "Build"), span(3*time.Minute+13*time.Second)), endOf(t, final, reSpan.FindString(final)); a != b {
		t.Fatalf("the times end at %d and %d:\n%s", a, b, strings.Join(rows, "\n"))
	}
}
