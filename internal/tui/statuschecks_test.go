package tui

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// checksModel is a project with a check Kyro can run, at 100 columns so the
// bar has its two lines.
func checksModel(t *testing.T) *model {
	c := provider.New("http://127.0.0.1:1", "")
	a := agent.New(agent.Config{Root: t.TempDir(), Checks: []string{"true"}, Main: agent.Model{Client: c, Info: provider.ModelInfo{ID: "m", Context: 262144}}}, NewBridge())
	m := newModel(Options{Agent: a, Root: t.TempDir(), Settings: &config.Settings{}})
	m.Update(teaSize(100, 30))
	return m
}

// barNow is the status bar with the agent's figures as they are now.
func barNow(m *model) string {
	m.stats = m.a.Stats()
	return ansi.Strip(m.statusBar())
}

func TestChecksChipSaysOnlyWhatIsTrue(t *testing.T) {
	m := checksModel(t)
	st := m.a.State()

	// A workflow started from its plan forgets the proof: nothing has
	// failed, and its checks have not run yet.
	st.Workflow = &tools.Workflow{Goal: "tags", Phase: "build", Started: time.Now(), PhaseStart: map[string]time.Time{"build": time.Now()}}
	st.ResetProof()
	if bar := barNow(m); strings.Contains(bar, "checks failing") || !strings.Contains(bar, "not checked yet") {
		t.Fatalf("as the workflow starts: %q", bar)
	}
	st.Workflow = nil

	// A change with no run, once idle.
	st.MarkChanged("notes/cli.py")
	if bar := barNow(m); !strings.Contains(bar, "not checked yet") || strings.Contains(bar, "failing") {
		t.Fatalf("after a change with no run: %q", bar)
	}
	// Not while Kyro works, nor while an agent does.
	m.running = true
	if bar := barNow(m); strings.Contains(bar, "not checked yet") {
		t.Fatalf("while Kyro works: %q", bar)
	}
	m.running = false
	m.fr.bgItems = func() []tools.BackgroundItem {
		return []tools.BackgroundItem{{ID: 2, Kind: tools.KindAgent, Role: "builder", Running: true, State: "running", Started: time.Now()}}
	}
	if bar := barNow(m); strings.Contains(bar, "not checked yet") || strings.Contains(bar, "failing") {
		t.Fatalf("while a builder works: %q", bar)
	}
	m.fr.bgItems = func() []tools.BackgroundItem { return nil }

	// A failed run on the files as they are now.
	st.MarkChecksFailed()
	if bar := barNow(m); !strings.Contains(bar, "checks failing") {
		t.Fatalf("after a failing verify: %q", bar)
	}
	// A passing run clears it.
	if ok, _ := st.RecordChecks(true, "", "PASS  true"); !ok {
		t.Fatal("the checks should count as passed")
	}
	if bar := barNow(m); strings.Contains(bar, "checks failing") || strings.Contains(bar, "not checked yet") {
		t.Fatalf("after a passing verify: %q", bar)
	}
}

// The chip follows the state the agent reports, beside the sidebar too.
func TestChecksChipBesideTheSidebar(t *testing.T) {
	m := frameScene(t, 160, 45, t.TempDir())
	m.stats.Checks = "failing"
	if bar := ansi.Strip(m.statusBar()); !strings.Contains(bar, "checks failing") {
		t.Fatalf("failing: %q", bar)
	}
	m.stats.Checks, m.stats.NoChecks = "failing", true
	if bar := ansi.Strip(m.statusBar()); strings.Contains(bar, "checks failing") {
		t.Fatalf("a project with no checks never fails them: %q", bar)
	}
	m.stats.Checks, m.stats.NoChecks = "shot", false
	if bar := ansi.Strip(m.statusBar()); !strings.Contains(bar, "screenshot due") {
		t.Fatalf("shot: %q", bar)
	}
	m.stats.Checks = ""
	if bar := ansi.Strip(m.statusBar()); strings.Contains(bar, "check") || strings.Contains(bar, "screenshot") {
		t.Fatalf("checked: %q", bar)
	}
}
