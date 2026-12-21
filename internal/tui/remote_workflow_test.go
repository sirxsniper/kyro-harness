package tui

import (
	"archive/zip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/remote"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// workflowItems are the mirror's workflow items.
func workflowItems(m *model) []remote.Item {
	var out []remote.Item
	for _, it := range m.mirror().Items() {
		if it.Kind == "workflow" {
			out = append(out, it)
		}
	}
	return out
}

// phaseStates is each phase's state, "build:done critique:running ...".
func phaseStates(f remote.Fields) string {
	var out []string
	ps, _ := f["phases"].([]any)
	for _, p := range ps {
		pm := p.(map[string]any)
		out = append(out, pm["name"].(string)+":"+pm["state"].(string))
	}
	return strings.Join(out, " ")
}

// The Work sidebar's workflow comes from the workflow's real state, not a
// guess from the phase lines (the owner, 21 December 2026: "Running 1 ·
// Workflow" after it ended): one item through its phases, finished at its
// end, stopped where it was stopped, failed when its final checks failed,
// and stopped when it is dropped by a rewind or the session ends.
func TestWorkflowItemFollowsItsPhases(t *testing.T) {
	m, _ := rcModel(t, nil)
	s := m.a.State()
	t0 := time.Now().Add(-10 * time.Minute)
	at := func(min int) time.Time { return t0.Add(time.Duration(min) * time.Minute) }
	wf := &tools.Workflow{Goal: "Ship the upload", Phase: "build", PlanFile: ".kyro/plans/upload.md", Checks: []string{"go test ./..."},
		Results: map[string]string{}, Started: t0, PhaseStart: map[string]time.Time{"build": t0}, PhaseEnd: map[string]time.Time{}}
	s.Workflow = wf
	m.rcWorkflow(false)
	items := workflowItems(m)
	if len(items) != 1 {
		t.Fatalf("%d workflow items", len(items))
	}
	id := items[0].ID
	f := items[0].Fields
	if f["view"] != "work" || f["state"] != "running" || f["goal"] != "Ship the upload" || f["ended_at"] != nil ||
		phaseStates(f) != "build:running critique:todo review:todo fix:todo final_checks:todo" {
		t.Fatalf("a workflow building: %v", f)
	}
	step := func(from, to string, min int) {
		wf.PhaseEnd[from], wf.PhaseStart[to], wf.Phase = at(min), at(min), to
		wf.Results[from] = from + " went well"
		m.rcWorkflow(false)
	}
	step("build", "critique", 4)
	step("critique", "review", 5)
	step("review", "final_checks", 6) // nothing confirmed: no fix
	f = m.mirror().Get(id)
	if f["state"] != "running" || phaseStates(f) != "build:done critique:done review:done fix:skipped final_checks:running" {
		t.Fatalf("in the final checks: %v", phaseStates(f))
	}
	if b := f["phases"].([]any)[0].(map[string]any); b["took_ms"] != int64(4*time.Minute/time.Millisecond) || b["result"] != "build went well" {
		t.Fatalf("the build phase: %v", b)
	}
	step("final_checks", "done", 7)
	wf.PhaseEnd["done"] = at(7)
	m.rcWorkflow(false)
	f = m.mirror().Get(id)
	if f["state"] != "finished" || f["ended_at"] != at(7).UnixMilli() || f["stopped_in"] != nil ||
		phaseStates(f) != "build:done critique:done review:done fix:skipped final_checks:done" {
		t.Fatalf("finished: %v %v", f["state"], phaseStates(f))
	}
	if n := len(workflowItems(m)); n != 1 {
		t.Fatalf("%d items for one workflow", n)
	}

	// A new one, stopped by the user in its critique: an item of its own.
	t1 := at(20)
	s.Workflow = &tools.Workflow{Goal: "Second", Phase: "done", Stopped: "the user asked", StoppedIn: "critique", Started: t1,
		PhaseStart: map[string]time.Time{"build": t1, "critique": t1.Add(time.Minute)}, PhaseEnd: map[string]time.Time{"build": t1.Add(time.Minute), "critique": t1.Add(2 * time.Minute), "done": t1.Add(2 * time.Minute)}}
	m.rcWorkflow(false)
	items = workflowItems(m)
	if len(items) != 2 || m.mirror().Get(id)["state"] != "finished" {
		t.Fatalf("a second workflow: %d items, the first %v", len(items), m.mirror().Get(id)["state"])
	}
	f = items[1].Fields
	if f["state"] != "stopped" || f["stopped_in"] != "critique" || phaseStates(f) != "build:done critique:stopped review:todo fix:todo final_checks:todo" {
		t.Fatalf("stopped: %v %v", f["state"], phaseStates(f))
	}

	// Final checks that failed.
	s.Workflow.Stopped, s.Workflow.StoppedIn = tools.FinalChecksFailed, "final_checks"
	m.rcWorkflow(false)
	if f = workflowItems(m)[1].Fields; f["state"] != "failed" || !strings.Contains(phaseStates(f), "final_checks:failed") {
		t.Fatalf("failed: %v %v", f["state"], phaseStates(f))
	}

	// A running one dropped by a rewind, and one running as the session ends.
	t2 := at(40)
	s.Workflow = &tools.Workflow{Goal: "Third", Phase: "build", Started: t2, PhaseStart: map[string]time.Time{"build": t2}, PhaseEnd: map[string]time.Time{}}
	m.rcWorkflow(false)
	s.Workflow = nil
	m.rcWorkflow(false)
	if f = workflowItems(m)[2].Fields; f["state"] != "stopped" || f["stopped_in"] != "build" || f["ended_at"] == nil {
		t.Fatalf("dropped by a rewind: %v", f)
	}
	t3 := at(60)
	s.Workflow = &tools.Workflow{Goal: "Fourth", Phase: "review", Started: t3, PhaseStart: map[string]time.Time{"build": t3, "critique": t3, "review": t3},
		PhaseEnd: map[string]time.Time{"build": t3, "critique": t3}}
	m.rcWorkflow(false)
	m.rcWorkflow(true)
	if f = workflowItems(m)[3].Fields; f["state"] != "stopped" || f["stopped_in"] != "review" || !strings.Contains(phaseStates(f), "review:stopped") {
		t.Fatalf("with the session's end: %v %v", f["state"], phaseStates(f))
	}
}

// The model is told where a page's other file was saved, its size and
// kind: a .zip's entries and top-level names, read without extracting.
func TestUploadNoteDescribesTheFile(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, ".kyro", "uploads")
	os.MkdirAll(dir, 0o700)
	p := filepath.Join(dir, "plan.zip")
	out, _ := os.Create(p)
	zw := zip.NewWriter(out)
	for _, name := range []string{"plan/README.md", "plan/steps.txt", "resources/logo.png", "notes.txt", "../escape.txt"} {
		w, _ := zw.Create(name)
		w.Write([]byte("x"))
	}
	zw.Close()
	out.Close()
	note := uploadNote(root, remote.FileRef{Path: p, Name: "plan.zip", Size: 42 << 20, ContentType: "application/zip"})
	for _, want := range []string{".kyro/uploads/plan.zip", "42.0 MB", "ZIP archive of 5 entries", "plan/, resources/, notes.txt, ../", "Nothing was unpacked"} {
		if !strings.Contains(note, want) {
			t.Fatalf("the note %q lacks %q", note, want)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "plan")); err == nil {
		t.Fatal("the zip was extracted")
	}
	bin := filepath.Join(dir, "tool.bin")
	os.WriteFile(bin, []byte{0x7f, 'E', 'L', 'F', 0, 1, 2, 3}, 0o600)
	if note := uploadNote(root, remote.FileRef{Path: bin, Name: "tool.bin", Size: 8}); !strings.Contains(note, "a binary file") || !strings.Contains(note, "8 B") {
		t.Fatalf("a binary's note: %q", note)
	}
}
