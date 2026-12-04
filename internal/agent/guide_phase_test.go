package agent

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/ext"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// A phase guide fires for the phase an advance reaches, also when the
// advance leaves the phase out because only one can come next.
func TestPhaseGuideOnAdvanceWithoutAPhase(t *testing.T) {
	for _, named := range []bool{false, true} {
		user := t.TempDir()
		os.WriteFile(filepath.Join(user, "crit.md"), []byte("---\nwhen: phase\nmatch: [critique]\n---\nCritique against the issue text."), 0o644)
		advance := map[string]string{"action": "advance", "result": "built"}
		if named {
			advance["phase"] = "critique"
		}
		a, ui, _ := runScript(t, "build it", []string{
			call("write_file", map[string]string{"file_path": "a.txt", "content": "a"}),
			call("verify", map[string]string{}),
			call("workflow", advance),
			"Done.",
		}, func(a *Agent, root string) {
			a.cfg.Ext = ext.New(root, t.TempDir(), "sh")
			a.cfg.Ext.Guides.Load(user, "")
			a.State().Workflow = &tools.Workflow{Goal: "g", Phase: "build", Started: time.Now(), Results: map[string]string{},
				PhaseStart: map[string]time.Time{}, PhaseEnd: map[string]time.Time{}}
		})
		if _, wf := a.State().Snapshot(); wf == nil || wf.Phase != "critique" {
			t.Fatalf("phase given %v: the workflow is in critique: %+v", named, wf)
		}
		if got := strings.Join(guidesFired(ui), ","); !strings.Contains(got, "user:crit") {
			t.Fatalf("phase given %v: the critique guide fired: %q", named, got)
		}
	}
}

// The tool line names the phase an advance asks for, or says advance when
// it names none.
func TestWorkflowAdvanceSummary(t *testing.T) {
	if s := Summarise("workflow", map[string]any{"action": "advance", "phase": "review"}); s != "→ review" {
		t.Fatalf("with a phase: %q", s)
	}
	if s := Summarise("workflow", map[string]any{"action": "advance", "result": "built"}); s != "advance" {
		t.Fatalf("without one: %q", s)
	}
}

// A workflow starts at build from its approved plan, so a guide for the
// build phase fires as it starts.
func TestPhaseGuideOnStart(t *testing.T) {
	user := t.TempDir()
	os.WriteFile(filepath.Join(user, "small.md"), []byte("---\nwhen: phase\nmatch: [build]\n---\nKeep the change small."), 0o644)
	a, ui, _ := runScript(t, "build it", []string{
		call("workflow", map[string]string{"action": "start", "plan_file": ".kyro/plans/x.md"}),
		"Started.",
	}, func(a *Agent, root string) {
		a.cfg.Ext = ext.New(root, t.TempDir(), "sh")
		a.cfg.Ext.Guides.Load(user, "")
		plan := filepath.Join(root, ".kyro", "plans", "x.md")
		os.MkdirAll(filepath.Dir(plan), 0o755)
		os.WriteFile(plan, []byte("# X\n"), 0o644)
		a.env.Approvals.Record(plan)
	})
	if _, wf := a.State().Snapshot(); wf == nil || wf.Phase != "build" {
		t.Fatalf("started at build: %+v", wf)
	}
	if got := strings.Join(guidesFired(ui), ","); !strings.Contains(got, "user:small") {
		t.Fatalf("the build guide fired: %q", got)
	}
}

// Started again on the plan it is building, a workflow goes on as it was:
// its token count keeps counting from its own start, and no build guide
// fires, since no phase started. Another plan, once that workflow is done,
// does start one (while it runs, another is refused).
func TestStartAgainOnTheRunningPlanStartsNothing(t *testing.T) {
	for _, again := range []bool{true, false} {
		user := t.TempDir()
		os.WriteFile(filepath.Join(user, "small.md"), []byte("---\nwhen: phase\nmatch: [build]\n---\nKeep the change small."), 0o644)
		file := ".kyro/plans/y.md"
		if again {
			file = ".kyro/plans/x.md"
		}
		began := time.Now().Add(-time.Hour)
		a, ui, _ := runScript(t, "go on", []string{
			call("workflow", map[string]string{"action": "start", "plan_file": file}),
			"Going on.",
		}, func(a *Agent, root string) {
			a.cfg.Ext = ext.New(root, t.TempDir(), "sh")
			a.cfg.Ext.Guides.Load(user, "")
			for _, name := range []string{"x.md", "y.md"} {
				plan := filepath.Join(root, ".kyro", "plans", name)
				os.MkdirAll(filepath.Dir(plan), 0o755)
				os.WriteFile(plan, []byte("# "+name+"\n"), 0o644)
				a.env.Approvals.Record(plan)
			}
			phase := "review"
			if !again {
				phase = "done"
			}
			a.State().Workflow = &tools.Workflow{Goal: "x", PlanFile: ".kyro/plans/x.md", Phase: phase, Started: began, Results: map[string]string{},
				PhaseStart: map[string]time.Time{"build": began, "review": began}, PhaseEnd: map[string]time.Time{"build": began}}
			a.session.Store(4200)
			a.wfBase = 1050
		})
		_, wf := a.State().Snapshot()
		fired := strings.Contains(strings.Join(guidesFired(ui), ","), "user:small")
		if again {
			if wf.Phase != "review" || !wf.Started.Equal(began) || fired || a.WorkflowTokens() != a.session.Load()-1050 {
				t.Fatalf("again: phase %s, guide fired %v, tokens %d of %d", wf.Phase, fired, a.WorkflowTokens(), a.session.Load())
			}
			continue
		}
		if wf.Phase != "build" || wf.PlanFile != file || !fired || a.WorkflowTokens() >= a.session.Load()-1050 {
			t.Fatalf("another plan: phase %s, guide fired %v, tokens %d of %d", wf.Phase, fired, a.WorkflowTokens(), a.session.Load())
		}
	}
}
