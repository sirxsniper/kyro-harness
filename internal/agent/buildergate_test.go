package agent

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// builderRun starts a builder in the background in a workflow's build step,
// with sub as its replies, lets it work once the main agent's turn has
// ended, and returns what it was sent and its report.
func builderRun(t *testing.T, checks []string, sub ...string) (*twoFaced, *Agent, string) {
	t.Helper()
	f := &twoFaced{
		main: []string{
			call("agent", map[string]string{"role": "builder", "task": "build it", "background": "true"}),
			"The builder is on it.",
		},
		sub:     sub,
		subGate: make(chan struct{}),
	}
	a, _ := newTestAgent(t, f.serve(t).URL, permission.Full, &recUI{}, false)
	a.cfg.Checks, a.env.Checks = checks, checks
	a.SetSubagents(1)
	now := time.Now()
	a.State().Workflow = &tools.Workflow{Goal: "g", Phase: "build", Started: now, Results: map[string]string{}, PhaseStart: map[string]time.Time{"build": now}, PhaseEnd: map[string]time.Time{}}
	if err := a.Run(context.Background(), "build it"); err != nil {
		t.Fatal(err)
	}
	close(f.subGate)
	it := waitEnded(t, a, 1)
	return f, a, it.Report
}

// A builder is held to the proof of its work before its report goes back,
// as the main agent is before it finishes: the page it made is asked for
// its pictures, and its report is the reply that says it is not verified.
func TestBuilderPicturesItsPageBeforeItReports(t *testing.T) {
	withScreens(t)
	f, _, report := builderRun(t, []string{"true"},
		call("write_file", map[string]string{"file_path": "index.html", "content": "<!doctype html>\n<h1>Shop</h1>\n<p>Open daily.</p>\n"}),
		"Built index.html.",
		"Built index.html. Not verified: no browser could open it here.",
	)
	if len(f.subSeen) != 3 || !askedIn(f.subSeen, 2, "The project's checks pass. A file you changed draws a screen (index.html)") {
		for _, r := range f.subSeen {
			t.Logf("%.200s", lastText(r))
		}
		t.Fatalf("the builder is asked for its pictures before it reports: %d requests", len(f.subSeen))
	}
	if !strings.HasPrefix(report, "Built index.html. Not verified:") {
		t.Fatalf("the report is the reply after the ask: %q", report)
	}
}

// A builder whose change fails the project's checks is told so, and fixes
// it, before it reports.
func TestBuilderFixesFailingChecksBeforeItReports(t *testing.T) {
	f, _, report := builderRun(t, []string{"test -f fixed.flag"},
		call("write_file", map[string]string{"file_path": "calc.py", "content": "def add(a, b):\n    return a - b\n\nprint(add(2, 3))\n"}),
		"Built calc.py.",
		call("write_file", map[string]string{"file_path": "fixed.flag", "content": "1\n"}),
		"Fixed it. Checked: test -f fixed.flag passed.",
	)
	if !askedIn(f.subSeen, 2, "Kyro ran the project's checks after your change, and they failed") {
		t.Fatal("the builder is told its checks failed")
	}
	if len(f.subSeen) != 4 || !strings.HasPrefix(report, "Fixed it. Checked:") {
		t.Fatalf("the report comes once the checks pass: %d requests, %q", len(f.subSeen), report)
	}
}

// A reviewer changes nothing of the project's: it is not held to proof,
// whatever the main agent's work is.
func TestReviewerIsNotGated(t *testing.T) {
	f := &twoFaced{
		main:    []string{call("agent", map[string]string{"role": "reviewer", "task": "review it", "background": "true"}), "The reviewer is on it.", "I will carry on when it reports."},
		sub:     []string{"No findings."},
		subGate: make(chan struct{}),
	}
	a, root := newTestAgent(t, f.serve(t).URL, permission.Full, &recUI{}, false)
	a.cfg.Checks, a.env.Checks = nil, nil
	a.SetSubagents(1)
	a.State().MarkChange(filepath.Join(root, "add.py"), tools.Delta{Added: 9, Made: true, Sized: true})
	if err := a.Run(context.Background(), "review it"); err != nil {
		t.Fatal(err)
	}
	close(f.subGate)
	waitEnded(t, a, 1)
	if len(f.subSeen) != 1 {
		t.Fatalf("the reviewer's report goes back as it is: %d requests", len(f.subSeen))
	}
}
