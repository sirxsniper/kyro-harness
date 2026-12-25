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

// A builder that changes a page verifies it with its checks and then a
// screenshot: the files its checks passed on are recorded, so the main
// agent is told the step is verified.
func TestBuilderWakeAfterScreenshotSaysVerified(t *testing.T) {
	// Where Kyro asks for a screenshot only when a browser can take one,
	// this one counts as installed.
	self, _ := os.Executable()
	t.Setenv("KYRO_BROWSER", self)
	for _, phase := range []string{"build", "fix"} {
		a, root := snapAgent(t, phase)
		start := time.Now()
		b := a.child("builder", &recUI{})
		page := filepath.Join(root, "index.html")
		if r := (tools.WriteFile{}).Run(context.Background(), b.env, map[string]any{"file_path": page, "content": "<h1>Notes</h1>\n"}); r.IsError {
			t.Fatalf("write: %s", r.Content)
		}
		r := (tools.Verify{}).Run(context.Background(), b.env, map[string]any{"checks": []any{"sh -c 'exit 0'"}})
		if r.IsError {
			t.Fatalf("verify: %s", r.Content)
		}
		if !strings.Contains(r.Content, "take a screenshot") {
			t.Fatalf("%s: a changed page needs its screenshots: %s", phase, r.Content)
		}
		for _, w := range []int{1280, 390} {
			b.state.AddPicture(tools.Pic{Place: "index.html", W: w, H: 800, Own: true, Owner: b.env.Owner})
		}
		if b.state.ReviewPictures(b.env.Owner, "1280: seen: the title; wrong: none; missing: none\n390: seen: the title; wrong: none; missing: none"); b.state.Unverified() {
			t.Fatalf("%s: the screenshots, reviewed, complete the verify", phase)
		}
		if a.state.Unverified() {
			t.Fatalf("%s: checks and screenshot both passed after the change", phase)
		}
		got := a.wakePrompt(builderItem(start))
		if !strings.Contains(got, "advance without running verify again") || strings.Contains(got, "run the verify tool yourself") {
			t.Fatalf("%s: a builder verified with a screenshot: %q", phase, got)
		}

		// A change after the screenshot still needs a verify.
		shellIn(t, b.env, "echo '<p>more</p>' >> index.html")
		if got := a.wakePrompt(builderItem(start)); !strings.Contains(got, "It changed files after its last passing verify") {
			t.Fatalf("%s: a change after the screenshot: %q", phase, got)
		}
	}
}

// A builder whose checks passed after its last change, on the files as
// they still are, but that ended before the screenshot of the page it
// changed: the main agent is told to take the screenshot, not that files
// changed or that it must verify again.
func TestBuilderWakeAsksForTheMissingScreenshot(t *testing.T) {
	self, _ := os.Executable()
	t.Setenv("KYRO_BROWSER", self)
	for _, phase := range []string{"build", "fix"} {
		a, root := snapAgent(t, phase)
		start := time.Now()
		b := a.child("builder", &recUI{})
		if r := (tools.WriteFile{}).Run(context.Background(), b.env, map[string]any{"file_path": filepath.Join(root, "index.html"), "content": "<h1>Notes</h1>\n"}); r.IsError {
			t.Fatalf("write: %s", r.Content)
		}
		r := (tools.Verify{}).Run(context.Background(), b.env, map[string]any{"checks": []any{"sh -c 'exit 0'"}})
		if r.IsError || !strings.Contains(r.Content, "take a screenshot") {
			t.Fatalf("%s: verify of a changed page: %s", phase, r.Content)
		}
		if !a.state.ShotDue() {
			t.Fatalf("%s: only the screenshot is due", phase)
		}
		got := a.wakePrompt(builderItem(start))
		if !strings.Contains(got, "take a wide one (1280×800) of index.html and a narrow one (390×844) of index.html (all of the page: screenshot tool, or browser screenshot with full), which completes the verify; do not run verify again.") {
			t.Fatalf("%s: no screenshot asked for: %q", phase, got)
		}
		if strings.Contains(got, "It changed files") || strings.Contains(got, "run the verify tool yourself") || strings.Contains(got, "advance without running verify") {
			t.Fatalf("%s: says what is not so: %q", phase, got)
		}

		// A change after the checks is a change, screenshot or not.
		shellIn(t, b.env, "echo '<p>more</p>' >> index.html")
		if a.state.ShotDue() {
			t.Fatalf("%s: a change after the checks needs them again", phase)
		}
		if got := a.wakePrompt(builderItem(start)); !strings.Contains(got, "It changed files after its last passing verify") {
			t.Fatalf("%s: a change after the checks: %q", phase, got)
		}
	}

	// Without snapshots the files cannot be compared: the main agent runs
	// verify itself, but is not told that files changed.
	a, root := newTestAgent(t, "http://127.0.0.1:1", permission.Full, &recUI{}, true)
	now := time.Now()
	a.State().Workflow = &tools.Workflow{Goal: "g", Phase: "build", Started: now, Results: map[string]string{}, PhaseStart: map[string]time.Time{"build": now}, PhaseEnd: map[string]time.Time{}}
	b := a.child("builder", &recUI{})
	if r := (tools.WriteFile{}).Run(context.Background(), b.env, map[string]any{"file_path": filepath.Join(root, "index.html"), "content": "<h1>Notes</h1>\n"}); r.IsError {
		t.Fatalf("write: %s", r.Content)
	}
	verifyIn(t, b.env)
	if !a.state.ShotDue() {
		t.Fatal("only the screenshot is due")
	}
	got := a.wakePrompt(builderItem(now))
	if !strings.Contains(got, "Kyro cannot compare the files here: run the verify tool yourself") || strings.Contains(got, "It changed files") {
		t.Fatalf("without snapshots: %q", got)
	}
}

// Without snapshots Kyro cannot compare the files: after a builder whose
// verify passed, the wake says so rather than that files changed, and the
// main agent runs verify itself. What Kyro did see is still said as it is.
func TestBuilderWakeWithoutSnapshotsIsNeutral(t *testing.T) {
	a, root := newTestAgent(t, "http://127.0.0.1:1", permission.Full, &recUI{}, true)
	now := time.Now()
	a.State().Workflow = &tools.Workflow{Goal: "g", Phase: "build", Started: now, Results: map[string]string{}, PhaseStart: map[string]time.Time{"build": now}, PhaseEnd: map[string]time.Time{}}
	b := a.child("builder", &recUI{})
	if b.env.Tree != nil {
		t.Fatal("this test needs a folder without snapshots")
	}

	// No verify since the builder started: Kyro knows that much.
	if got := a.wakePrompt(builderItem(now)); !strings.Contains(got, "It changed files after its last passing verify, or none passed") {
		t.Fatalf("no verify yet: %q", got)
	}

	verifyIn(t, b.env)
	got := a.wakePrompt(builderItem(now))
	if !strings.Contains(got, "Kyro cannot compare the files here: run the verify tool yourself; if it fails, start the builder again with what failed.") {
		t.Fatalf("a passed verify without snapshots: %q", got)
	}
	if strings.Contains(got, "It changed files") || strings.Contains(got, "advance without running verify") {
		t.Fatalf("says what Kyro cannot know: %q", got)
	}

	// A change Kyro recorded after the verify is said as it is.
	if r := (tools.WriteFile{}).Run(context.Background(), b.env, map[string]any{"file_path": filepath.Join(root, "b.txt"), "content": "two\n"}); r.IsError {
		t.Fatalf("write: %s", r.Content)
	}
	if got := a.wakePrompt(builderItem(now)); !strings.Contains(got, "It changed files after its last passing verify") {
		t.Fatalf("a recorded change after the verify: %q", got)
	}
}
