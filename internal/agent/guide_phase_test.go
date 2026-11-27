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
		os.WriteFile(filepath.Join(user, "rev.md"), []byte("---\nwhen: phase\nmatch: [review]\n---\nReview against the issue text."), 0o644)
		advance := map[string]string{"action": "advance", "result": "built"}
		if named {
			advance["phase"] = "review"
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
		if _, wf := a.State().Snapshot(); wf == nil || wf.Phase != "review" {
			t.Fatalf("phase given %v: the workflow is in review: %+v", named, wf)
		}
		if got := strings.Join(guidesFired(ui), ","); !strings.Contains(got, "user:rev") {
			t.Fatalf("phase given %v: the review guide fired: %q", named, got)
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
