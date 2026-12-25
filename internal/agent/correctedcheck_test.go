package agent

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// After a builder that wrote a corrected check, which it may not switch to
// itself, the main agent is told which script it wrote and how to switch to
// it. A script no check runs that was there before the builder began, and
// the scripts the checks run, are not its corrections.
func TestBuilderWakeNamesTheCorrectedCheck(t *testing.T) {
	a, root := newTestAgent(t, "http://127.0.0.1:1", permission.Full, &recUI{}, true)
	a.env.Ask = func(context.Context, tools.Question) (string, error) { return "", nil } // the user can be asked
	now := time.Now()
	a.State().Workflow = &tools.Workflow{Goal: "g", Phase: "build", Started: now, Checks: []string{"sh .kyro/checks/greeting.sh"},
		Results: map[string]string{}, PhaseStart: map[string]time.Time{"build": now}, PhaseEnd: map[string]time.Time{}}
	dir := filepath.Join(root, ".kyro", "checks")
	os.MkdirAll(dir, 0o755)
	start := now.Add(-time.Minute)
	before := start.Add(-time.Hour)
	os.WriteFile(filepath.Join(dir, "greeting.sh"), []byte("grep -q hello greeting.txt\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "old.sh"), []byte("true\n"), 0o644)
	os.Chtimes(filepath.Join(dir, "old.sh"), before, before)
	const note = "The builder wrote a corrected check (.kyro/checks/greeting-2.sh). First read its reason in the report. If the reason holds, change the checks to it with workflow action checks (the user approves), then run the verify tool yourself, and if it fails, start the builder again with what failed. If it does not hold, go on as follows."
	if got := a.wakePrompt(builderItem(start)); strings.Contains(got, "corrected check") {
		t.Fatalf("no correction written: %q", got)
	}
	os.WriteFile(filepath.Join(dir, "greeting-2.sh"), []byte("grep -qi hello greeting.txt\n"), 0o644)
	got := a.wakePrompt(builderItem(start))
	if !strings.HasPrefix(got, "[Kyro] The builder of the build step has ended; its report is above. "+note+" ") || strings.Contains(got, "old.sh") {
		t.Fatalf("after a builder that wrote a corrected check, the note comes first: %q", got)
	}
	// Once the checks run it, it is no correction to switch to.
	a.State().Workflow.Checks = append(a.State().Workflow.Checks, "sh .kyro/checks/greeting-2.sh")
	if got := a.wakePrompt(builderItem(start)); strings.Contains(got, "corrected check") {
		t.Fatalf("a script the checks run: %q", got)
	}
}

// Where no one can be asked, the main agent is told to add a builder's
// corrected check beside the one it corrects, as only that is taken.
func TestCorrectedCheckNoteWithNoOneToAsk(t *testing.T) {
	root := t.TempDir()
	wf := &tools.Workflow{Checks: []string{"sh .kyro/checks/a.sh"}}
	start := time.Now().Add(-time.Minute)
	os.MkdirAll(filepath.Join(root, ".kyro", "checks"), 0o755)
	for _, f := range []string{"a.sh", "a-2.sh"} {
		os.WriteFile(filepath.Join(root, ".kyro", "checks", f), []byte("true\n"), 0o644)
	}
	b := tools.BackgroundItem{Started: start, Ended: time.Now().Add(time.Minute)}
	if n := correctedCheckNote(root, wf, b, false); !strings.Contains(n, "add it beside the check it corrects with workflow action checks (no one can be asked here, so checks are only added)") {
		t.Fatalf("%q", n)
	}
	if n := correctedCheckNote(root, wf, b, true); !strings.Contains(n, "change the checks to it with workflow action checks (the user approves)") {
		t.Fatalf("%q", n)
	}
}
