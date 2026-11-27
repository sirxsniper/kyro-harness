package tui

import (
	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"

	"os"
	"strings"
	"testing"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/snapshot"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// Not a check: draws a full window with a workflow in progress into a
// recording, for a screenshot (KYRO_RENDER_WF=path).
func TestRenderWorkflowScreen(t *testing.T) {
	out := os.Getenv("KYRO_RENDER_WF")
	if out == "" {
		t.Skip("set KYRO_RENDER_WF")
	}
	lipgloss.SetColorProfile(termenv.TrueColor)
	lipgloss.SetHasDarkBackground(true)
	setTheme("kyro")
	m := fullModel(t, 160, 45)
	m.o.Version = "v0.1.45"
	m.o.Root = "/home/sam/code/notes"
	now := time.Now()
	m.a.State().Workflow = &tools.Workflow{Goal: "Add tags to notes: tag, untag and list --tag, stored with each note", Phase: "build",
		Started:    now.Add(-6*time.Minute - 12*time.Second),
		PhaseStart: map[string]time.Time{"plan": now.Add(-6*time.Minute - 12*time.Second), "build": now.Add(-2*time.Minute - 40*time.Second)},
		PhaseEnd:   map[string]time.Time{"plan": now.Add(-2*time.Minute - 41*time.Second)},
		Results:    map[string]string{"plan": "plan approved: 6 changes, 9 checks"}}
	m.addChanges([]snapshot.Change{{Path: "notes/store.py", Added: 41, Removed: 6}, {Path: "notes/cli.py", Added: 58, Removed: 3}, {Path: "test_notes.py", Added: 112}})
	m.git = gitState{branch: "main", dirty: 3}
	m.stats.CtxUsed, m.stats.CtxMax, m.stats.LastTPS, m.stats.CachePct = 48_300, 1_048_576, 318, 96
	m.emit(func(w int) string {
		return renderUser("Use a workflow: add tags to notes (tag, untag, list --tag).", w)
	})
	m.emit(static("  ◆ The plan is approved. Building it now: the store keeps a list of tags per note, and the CLI gets three commands."))
	m.emit(static(""))
	m.emit(static("  ▸ Read        notes/store.py · 96 lines"))
	m.emit(static("  ▸ Edit        notes/store.py · +41 −6"))
	m.emit(static("  ▸ Edit        notes/cli.py · +58 −3"))
	m.emit(static("  ▸ Write       test_notes.py · 112 lines"))
	m.emit(static("  ▸ Shell       python3 -m unittest -q · exit 0 · 0.4s"))
	m.sideAt = time.Time{}
	v := m.View()
	os.WriteFile(out, []byte("\x1b[H\x1b[2J"+strings.ReplaceAll(v, "\n", "\r\n")), 0o644)
}
