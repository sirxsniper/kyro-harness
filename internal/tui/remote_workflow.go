package tui

import (
	"archive/zip"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/remote"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// rcWorkflow puts the workflow as its work-view item ("workflow" in the
// console's kyro-harness-remote.md), from its real state: added as it
// starts, updated at each change of phase and as it ends (finished; failed,
// its final checks failed; stopped, by the user, dropped by a rewind or a
// new goal, or with the session: ending), so a page never shows an ended
// workflow as running. It is cheap when nothing changed.
func (m *model) rcWorkflow(ending bool) {
	s := m.a.State()
	if s == nil {
		return
	}
	_, wf := s.Snapshot()
	it := &m.rc.items
	if last := it.wfLast; last != nil && (wf == nil || !sameWorkflow(wf, last)) {
		// The one shown is gone or another took its place: it ends where
		// it was, unless it had ended already.
		if last.Phase != "done" {
			m.rcWorkflowPut(last, true)
		}
		it.wf, it.wfKey, it.wfLast = "", "", nil
	}
	if wf == nil {
		return
	}
	m.rcWorkflowPut(wf, ending && wf.Phase != "done")
}

// rcWorkflowPut adds or updates the item of wf; cut: it ended with nothing
// to run it (stopped in its phase).
func (m *model) rcWorkflowPut(wf *tools.Workflow, cut bool) {
	f := workflowFields(wf, cut, time.Now())
	key, _ := json.Marshal(f)
	mr := m.mirror()
	it := &m.rc.items
	same := it.wf != "" && mr.Has(it.wf) && it.wfLast != nil && sameWorkflow(it.wfLast, wf)
	if same && string(key) == it.wfKey {
		return
	}
	if same {
		mr.Update(it.wf, f)
	} else {
		it.wf = mr.Add("wf", "workflow", "", f)
	}
	it.wfKey, it.wfLast = string(key), wf
}

// sameWorkflow is a and b as one workflow: started at the same moment for
// the same goal.
func sameWorkflow(a, b *tools.Workflow) bool {
	return a.Started.Equal(b.Started) && a.Goal == b.Goal && a.PlanFile == b.PlanFile
}

// workflowFields is the workflow item: its state (running, finished,
// failed or stopped) and each phase's (done, running, stopped, failed,
// skipped or todo) with its times.
func workflowFields(wf *tools.Workflow, cut bool, now time.Time) remote.Fields {
	state, in := "running", ""
	switch {
	case cut:
		state, in = "stopped", wf.Phase
	case wf.Phase != "done":
	case wf.Stopped == tools.FinalChecksFailed:
		state, in = "failed", wf.StoppedIn
	case wf.Stopped != "":
		state, in = "stopped", wf.StoppedIn
	default:
		state = "finished"
	}
	order := tools.Phases[:len(tools.Phases)-1] // "done" is no phase of its own
	reached := -1
	for i, name := range order {
		if _, ok := wf.PhaseStart[name]; ok {
			reached = i
		}
	}
	var phases []any
	for i, name := range order {
		st, started := wf.PhaseStart[name]
		en, ended := wf.PhaseEnd[name]
		p := map[string]any{"name": name}
		ps := "todo"
		switch {
		case name == in && state == "failed":
			ps = "failed"
		case name == in:
			ps = "stopped"
		case name == wf.Phase && state == "running":
			ps = "running"
		case started && ended:
			ps = "done"
		case !started && (i < reached || state == "finished"):
			ps = "skipped"
		}
		p["state"] = ps
		if started {
			p["started_at"] = st.UnixMilli()
			end := en
			if !ended && (ps == "stopped" || ps == "failed") {
				end, ended = now, true
			}
			if ended && !end.Before(st) {
				p["ended_at"] = end.UnixMilli()
				p["took_ms"] = end.Sub(st).Milliseconds()
			}
		}
		if r := wf.Results[name]; r != "" {
			p["result"] = firstOf(r, 300)
		}
		phases = append(phases, p)
	}
	f := remote.Fields{"view": "work", "goal": wf.Goal, "phase": wf.Phase, "phases": phases, "state": state,
		"started_at": wf.Started.UnixMilli()}
	if wf.PlanFile != "" {
		f["plan_file"] = wf.PlanFile
	}
	if len(wf.Checks) > 0 {
		f["checks"] = anyStrings(wf.Checks)
	}
	if len(wf.Confirmed) > 0 {
		f["confirmed"] = anyStrings(wf.Confirmed)
	}
	if len(wf.ReviewFails) > 0 {
		f["review_fails"] = anyStrings(wf.ReviewFails)
	}
	if in != "" {
		f["stopped_in"] = in
	}
	if state != "running" {
		end := now
		if t, ok := wf.PhaseEnd["done"]; ok && !cut {
			end = t
		} else if t, ok := wf.PhaseStart["done"]; ok && !cut {
			end = t
		}
		f["ended_at"] = end.UnixMilli()
	}
	return f
}

// uploadNote tells the model of a file from the page that is neither a
// picture nor a small text: where it was saved, its size and its kind (a
// .zip's entries and top-level names, read from its directory: nothing is
// extracted). The model uses it with its tools, under the same rules.
func uploadNote(root string, f remote.FileRef) string {
	p := f.Path
	if r, err := filepath.Rel(root, p); err == nil && !strings.HasPrefix(r, "..") {
		p = filepath.ToSlash(r)
	}
	return fmt.Sprintf("[A file from the console page, saved at %s: %s, %s. Nothing was unpacked or run: use it with your tools as the task needs.]", p, sizeText(f.Size), fileKind(f))
}

// fileKind is what a saved file is, in words.
func fileKind(f remote.FileRef) string {
	ct := strings.ToLower(strings.TrimSpace(strings.Split(f.ContentType, ";")[0]))
	if strings.EqualFold(filepath.Ext(f.Name), ".zip") || ct == "application/zip" || ct == "application/x-zip-compressed" {
		z, err := zip.OpenReader(f.Path)
		if err != nil {
			return "a ZIP archive that could not be read (" + firstOf(err.Error(), 100) + ")"
		}
		defer z.Close()
		return zipKind(z.File)
	}
	if ct == "" || ct == "application/octet-stream" {
		if fh, err := os.Open(f.Path); err == nil {
			head := make([]byte, 512)
			n, _ := io.ReadFull(fh, head)
			fh.Close()
			ct = strings.Split(http.DetectContentType(head[:n]), ";")[0]
		}
	}
	if ct == "application/octet-stream" {
		return "a binary file"
	}
	return "a file of type " + ct
}

// zipKind is a ZIP archive's entries in words: how many, and the names at
// its top (at most 15).
func zipKind(files []*zip.File) string {
	var tops []string
	seen := map[string]bool{}
	more := 0
	for _, e := range files {
		name := strings.TrimLeft(strings.ReplaceAll(e.Name, "\\", "/"), "/")
		top, _, dir := strings.Cut(name, "/")
		top = remote.CleanLine(top)
		if r := []rune(top); len(r) > 80 {
			top = string(r[:80]) + "…"
		}
		if top == "" {
			continue
		}
		if dir {
			top += "/"
		}
		if seen[top] {
			continue
		}
		seen[top] = true
		if len(tops) == 15 {
			more++
			continue
		}
		tops = append(tops, top)
	}
	entries := fmt.Sprintf("%d entries", len(files))
	if len(files) == 1 {
		entries = "1 entry"
	}
	if len(tops) == 0 {
		return "a ZIP archive of " + entries
	}
	list := strings.Join(tops, ", ")
	if more > 0 {
		list += fmt.Sprintf(" and %d more", more)
	}
	return "a ZIP archive of " + entries + ", at its top: " + list
}
