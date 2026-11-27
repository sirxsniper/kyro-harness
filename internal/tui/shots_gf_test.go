package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/commands"
	"github.com/sirxsniper/kyro-harness/internal/snapshot"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// Not checks: these draw the frame (header, sidebar, status bar, menu and
// help) into recordings for screenshots (KYRO_RENDER_FRAME=folder). Each
// file is <scene>_<cols>x<rows>.ans.

func frameShotDir(t *testing.T) string {
	dir := os.Getenv("KYRO_RENDER_FRAME")
	if dir == "" {
		t.Skip("set KYRO_RENDER_FRAME")
	}
	lipgloss.SetColorProfile(termenv.TrueColor)
	lipgloss.SetHasDarkBackground(true)
	setTheme("kyro")
	t.Setenv("HOME", "/home/sam")
	return dir
}

func frameShot(t *testing.T, dir, name string, w, h int, view string) {
	t.Helper()
	path := filepath.Join(dir, fmt.Sprintf("%s_%dx%d.ans", name, w, h))
	if err := os.WriteFile(path, []byte("\x1b[H\x1b[2J"+strings.ReplaceAll(view, "\n", "\r\n")), 0o644); err != nil {
		t.Fatal(err)
	}
}

// frameScene is a full window on a project in ~/code/notes, 38 seconds
// into a session.
func frameScene(t *testing.T, w, h int, root string) *model {
	m := fullModel(t, w, h)
	m.o.Version = "v0.1.47"
	m.o.Root = root
	m.o.NotesName = "KYRO.md"
	m.git = gitState{branch: "main", dirty: 3}
	m.stats.Model = "kyro"
	m.stats.CtxUsed, m.stats.CtxMax, m.stats.CompactAt = 21_600, 1_048_576, 800_000
	m.stats.LastTPS, m.stats.PrefillTPS, m.stats.CachePct = 313.4, 8_800, 99
	m.sessStart = time.Now().Add(-38 * time.Second)
	m.o.Commands = commands.Load("", "")
	m.sideAt = time.Time{}
	m.fv.headAt = time.Time{}
	m.dirty()
	return m
}

// buildScene is a workflow five minutes into its build step, a builder at
// work in the background (t70 at 300 s).
func buildScene(t *testing.T, w, h int) *model {
	m := frameScene(t, w, h, "/home/sam/code/notes")
	now := time.Now()
	start := now.Add(-5*time.Minute - 4*time.Second)
	m.sentAt = start.Add(-2 * time.Second)
	m.a.State().Workflow = &tools.Workflow{Goal: "Add tags to notes: tag, untag and list --tag, stored with each note", Phase: "build",
		Started:    start,
		PhaseStart: map[string]time.Time{"plan": start, "build": now.Add(-1*time.Minute - 50*time.Second)},
		PhaseEnd:   map[string]time.Time{"plan": now.Add(-1*time.Minute - 51*time.Second)},
		Results:    map[string]string{"plan": "plan approved"}, PlanFile: ".kyro/plans/notes-tags.md"}
	run := agent.Run{ID: 2, Role: "builder", Phase: "build", Background: true, BgID: 2, State: "running", Started: now.Add(-1*time.Minute - 48*time.Second),
		Tokens: 336_400, Activity: "Shell python3 -m unittest -q test_notes.TagTests · writing, 140 lines so far", StepCount: 14}
	m.fr.runs = func() []agent.Run { return []agent.Run{run} }
	m.fr.bgItems = func() []tools.BackgroundItem {
		return []tools.BackgroundItem{{ID: 2, Kind: tools.KindAgent, Label: "builder · Build step", Role: "builder", Phase: "build", Started: run.Started, Running: true, State: "running", Activity: run.Activity, Tools: 14}}
	}
	m.running, m.agentTurn = true, true
	m.started = start
	m.mainTool = "workflow"
	m.emit(func(w int) string {
		return renderUser("Use a workflow: add tags to notes (tag, untag, list --tag).", w)
	})
	m.emit(static("  ◆ The plan is approved. The builder is on it now."))
	m.stats.Checks = "unchecked"
	m.sideAt = time.Time{}
	m.dirty()
	return m
}

func TestRenderFrameStart(t *testing.T) {
	dir := frameShotDir(t)
	for _, sz := range [][2]int{{160, 45}, {120, 40}, {100, 30}, {80, 24}} {
		m := frameScene(t, sz[0], sz[1], "/home/sam/code/notes")
		frameShot(t, dir, "start", sz[0], sz[1], m.View())
	}
	m := frameScene(t, 200, 55, "/home/sam/code/notes")
	frameShot(t, dir, "start", 200, 55, m.View())
	// 3 seconds in, nothing measured yet: both figures are the estimate.
	m = frameScene(t, 160, 45, "/home/sam/code/notes")
	m.stats.CtxUsed, m.stats.LastTPS, m.stats.PrefillTPS, m.stats.CachePct = 0, 0, 0, 0
	frameShot(t, dir, "estimate", 160, 45, m.View())
	m = frameScene(t, 120, 40, "/home/sam/work/clients/acme/services/billing-api")
	frameShot(t, dir, "deep", 120, 40, m.View())
	m = frameScene(t, 80, 24, "/home/sam/work/clients/acme/services/billing-api")
	frameShot(t, dir, "deep", 80, 24, m.View())
}

func TestRenderFrameMenuAndHelp(t *testing.T) {
	dir := frameShotDir(t)
	m := frameScene(t, 120, 40, "/home/sam/code/notes")
	m.ta.SetValue("/")
	frameShot(t, dir, "menu", 120, 40, m.View())
	m.ta.SetValue("/sk")
	frameShot(t, dir, "menusk", 120, 40, m.View())
	help := m.helpBlock()(140)
	frameShot(t, dir, "help", 140, strings.Count(help, "\n")+2, help)
}

func TestRenderFrameWorkflowDone(t *testing.T) {
	dir := frameShotDir(t)
	m := frameScene(t, 160, 45, "/home/sam/code/notes")
	now := time.Now()
	start := now.Add(-9*time.Minute - 52*time.Second)
	m.sentAt = start.Add(-2 * time.Second)
	m.a.State().Workflow = &tools.Workflow{Goal: "Add tags to notes: tag, untag and list --tag, stored with each note", Phase: "done",
		Started: start,
		PhaseStart: map[string]time.Time{"plan": start, "build": start.Add(3 * time.Minute), "review": start.Add(6 * time.Minute),
			"critique": start.Add(7 * time.Minute), "fix": start.Add(8 * time.Minute), "final_checks": start.Add(9 * time.Minute)},
		PhaseEnd: map[string]time.Time{"plan": start.Add(3 * time.Minute), "build": start.Add(6 * time.Minute), "review": start.Add(7 * time.Minute),
			"critique": start.Add(8 * time.Minute), "fix": start.Add(9 * time.Minute), "final_checks": now, "done": now},
		Results: map[string]string{"plan": "plan approved"}}
	m.addChanges([]snapshot.Change{{Path: "notes/store.py", Added: 41, Removed: 6}, {Path: "notes/cli.py", Added: 58, Removed: 3}, {Path: "test_notes.py", Added: 112}})
	m.emit(func(w int) string {
		return renderUser("Use a workflow: add tags to notes (tag, untag, list --tag).", w)
	})
	m.emit(static("  ◆ Done: notes can be tagged, untagged and listed by tag."))
	m.sideAt = time.Time{}
	m.statusAt = time.Time{}
	frameShot(t, dir, "wfdone", 160, 45, m.View())
}

func TestRenderFrameBuild(t *testing.T) {
	dir := frameShotDir(t)
	for _, sz := range [][2]int{{160, 45}, {120, 40}, {100, 30}, {80, 24}} {
		m := buildScene(t, sz[0], sz[1])
		frameShot(t, dir, "build", sz[0], sz[1], m.View())
	}
	// The builder asks for a permission: its row says so.
	m := buildScene(t, 160, 45)
	m.perm = &permState{req: agent.PermissionRequest{Tool: "run_shell_command", Summary: "rm -f notes.db", Sub: "builder"}, shown: time.Now()}
	m.sideAt = time.Time{}
	frameShot(t, dir, "buildperm", 160, 45, m.View())
}

// The plan's reviewer at work inside the workflow call (t70 at 100 s).
func TestRenderFramePlanReview(t *testing.T) {
	dir := frameShotDir(t)
	for _, sz := range [][2]int{{160, 45}, {100, 30}} {
		m := buildScene(t, sz[0], sz[1])
		now := time.Now()
		wf := m.a.State().Workflow
		wf.Phase, wf.PhaseStart, wf.PhaseEnd, wf.Results = "plan", map[string]time.Time{"plan": wf.Started}, map[string]time.Time{}, map[string]string{}
		run := agent.Run{ID: 1, Role: "reviewer", Phase: "plan", Background: true, BgID: 1, State: "running", Started: now.Add(-73 * time.Second), Tokens: 41_200, Activity: "Read notes/cli.py"}
		m.fr.runs = func() []agent.Run { return []agent.Run{run} }
		m.fr.bgItems = func() []tools.BackgroundItem { return nil }
		m.stats.Checks, m.stats.Phase = "unchecked", "plan"
		m.started = now.Add(-93 * time.Second)
		m.sideAt = time.Time{}
		m.dirty()
		frameShot(t, dir, "planreview", sz[0], sz[1], m.View())
	}
}

// The plan approval after a plan-phase checks change: no checks chip
// (t70-approve).
func TestRenderFramePlanApproval(t *testing.T) {
	dir := frameShotDir(t)
	m := buildScene(t, 160, 45)
	wf := m.a.State().Workflow
	wf.Phase, wf.PhaseStart, wf.PhaseEnd = "plan", map[string]time.Time{"plan": wf.Started}, map[string]time.Time{}
	m.fr.runs = func() []agent.Run { return nil }
	m.fr.bgItems = func() []tools.BackgroundItem { return nil }
	m.stats.Checks, m.stats.Phase = "unchecked", "plan"
	m.running = true
	m.ask = newAsk(tools.Question{Header: "Plan", Text: "Approve this plan (.kyro/plans/notes-tags.md)?", Options: []string{"Approve", "Change it"}, Recommended: 0}, nil)
	m.sideAt = time.Time{}
	m.dirty()
	frameShot(t, dir, "approve", 160, 45, m.View())
}

// The pinned panel, the compaction and the input box share the frame's
// edges; a short window's sidebar ends on a whole section.
func TestRenderFrameEdges(t *testing.T) {
	dir := frameShotDir(t)
	for _, sz := range [][2]int{{110, 30}, {80, 24}} {
		m := frameScene(t, sz[0], sz[1], "/home/sam/code/notes")
		now := time.Now()
		m.a.State().Todos = []tools.Todo{{Content: "Store tags with each note", Status: "completed", Started: now.Add(-123 * time.Second), Ended: now.Add(-40 * time.Second)},
			{Content: "Add the tag and untag commands", Status: "in_progress", Started: now.Add(-40 * time.Second)}, {Content: "List notes by tag", Status: "pending"}}
		m.dirty()
		frameShot(t, dir, "panel", sz[0], sz[1], m.View())
		m.compact = &compactState{started: time.Now().Add(-4 * time.Second), shown: 0.4}
		m.compact.p.Phase, m.compact.p.Tokens = "thinking", 182_000
		m.dirty()
		frameShot(t, dir, "compact", sz[0], sz[1], m.View())
	}
	m := frameScene(t, 160, 24, "/home/sam/code/notes")
	m.a.State().Todos = []tools.Todo{{Content: "Store tags with each note", Status: "completed"}, {Content: "Add the tag and untag commands", Status: "in_progress"}, {Content: "List notes by tag", Status: "pending"}, {Content: "Update the README", Status: "pending"}}
	m.addChanges([]snapshot.Change{{Path: "notes/store.py", Added: 41, Removed: 6}, {Path: "notes/cli.py", Added: 58, Removed: 3}})
	m.sideAt = time.Time{}
	frameShot(t, dir, "shortside", 160, 24, m.View())
}

// Long project names keep the mode beside them, and a narrow window's
// welcome keeps its tips whole.
func TestRenderFrameLongNames(t *testing.T) {
	dir := frameShotDir(t)
	for _, sz := range [][2]int{{120, 40}, {80, 24}} {
		m := frameScene(t, sz[0], sz[1], "/home/sam/code/customer-portal-web-and-admin-dashboard")
		frameShot(t, dir, "longname", sz[0], sz[1], m.View())
	}
	m := frameScene(t, 80, 24, "/home/sam/code/nexus-os-frontend")
	frameShot(t, dir, "midname", 80, 24, m.View())
	m = frameScene(t, 120, 16, "/home/sam/code/notes")
	frameShot(t, dir, "oneline", 120, 16, m.View())
	m = frameScene(t, 64, 24, "/home/sam/code/notes")
	frameShot(t, dir, "start", 64, 24, m.View())
}

// namedScene is frameScene with a model of a usual name length, its
// reasoning set to xhigh.
func namedScene(t *testing.T, w, h int, root string) *model {
	m := frameScene(t, w, h, root)
	mm := m.a.Model()
	mm.Info.ID, mm.Info.Context = "qwen3.8-35b-a3b", 1_048_576
	mm.Info.EffortLevels = []string{"none", "low", "medium", "high", "xhigh"}
	m.a.SetModel(mm)
	m.a.SetEffort("xhigh")
	m.stats.Model = mm.Info.ID
	m.fv.headAt = time.Time{}
	m.dirty()
	return m
}

// The model and its reasoning stay in the header, beside the machine or
// in its place; the working line and the menu keep whole parts.
func TestRenderFrameModelName(t *testing.T) {
	dir := frameShotDir(t)
	deep, notes := "/home/sam/work/clients/acme/services/billing-api", "/home/sam/code/notes"
	frameShot(t, dir, "named-deep", 120, 16, namedScene(t, 120, 16, deep).View())
	for _, w := range []int{80, 90} {
		frameShot(t, dir, "named-notes", w, 16, namedScene(t, w, 16, notes).View())
	}
	for _, w := range []int{120, 130} {
		frameShot(t, dir, "named-tall", w, 40, namedScene(t, w, 40, notes).View())
	}
	// The plan's reviewer, agent 12, twelve minutes into the turn.
	for _, sz := range [][2]int{{80, 24}, {160, 45}} {
		m := buildScene(t, sz[0], sz[1])
		now := time.Now()
		wf := m.a.State().Workflow
		wf.Phase, wf.PhaseStart, wf.PhaseEnd, wf.Results = "plan", map[string]time.Time{"plan": wf.Started}, map[string]time.Time{}, map[string]string{}
		run := agent.Run{ID: 1, Role: "reviewer", Phase: "plan", Background: true, BgID: 12, State: "running", Started: now.Add(-73 * time.Second), Tokens: 41_200, Activity: "Read notes/cli.py"}
		m.fr.runs = func() []agent.Run { return []agent.Run{run} }
		m.fr.bgItems = func() []tools.BackgroundItem { return nil }
		m.stats.Checks, m.stats.Phase = "unchecked", "plan"
		m.started = now.Add(-(12*time.Minute + 33*time.Second))
		m.sideAt = time.Time{}
		m.dirty()
		frameShot(t, dir, "review12", sz[0], sz[1], m.View())
	}
	m := frameScene(t, 120, 40, notes)
	m.ta.SetValue("/terminal")
	frameShot(t, dir, "menuterm", 120, 40, m.View())
	m = frameScene(t, 120, 40, notes)
	m.cmdHotkeys()
	frameShot(t, dir, "hotkeys", 120, 40, m.View())
	m = frameScene(t, 120, 40, notes)
	m.userKeys = map[string]string{"newline": "ctrl+n"}
	m.cmdHotkeys()
	frameShot(t, dir, "hotkeysuser", 120, 40, m.View())
}

// /hotkeys and /help as a Mac has them: the note under the new-line row,
// beside the sidebar and on an 80-column window.
func TestRenderFrameNewLineNote(t *testing.T) {
	dir := frameShotDir(t)
	asOn(t, "darwin")
	for _, sz := range [][2]int{{160, 45}, {120, 40}, {100, 30}, {80, 24}} {
		m := frameScene(t, sz[0], sz[1], "/home/sam/code/notes")
		m.cmdHotkeys()
		frameShot(t, dir, "hotkeysmac", sz[0], sz[1], m.View())
		m = frameScene(t, sz[0], sz[1], "/home/sam/code/notes")
		m.slash("/help")
		m.fv.follow, m.fv.top = false, 0 // the start of /help: its keys
		m.dirty()
		frameShot(t, dir, "helpmac", sz[0], sz[1], m.View())
	}
	m := frameScene(t, 120, 40, "/home/sam/code/notes")
	m.userKeys = map[string]string{"newline": "ctrl+shift+alt+n", "thinking": "ctrl+shift+alt+t"}
	m.cmdHotkeys()
	frameShot(t, dir, "hotkeysmacuser", 120, 40, m.View())

	// Linux and Windows on an 80-column window, with keys of the user's own.
	for _, goos := range []string{"linux", "windows"} {
		asOn(t, goos)
		m = frameScene(t, 80, 24, "/home/sam/code/notes")
		m.userKeys = map[string]string{"newline": "ctrl+n", "copy_reply": "ctrl+y"}
		m.cmdHotkeys()
		frameShot(t, dir, "hotkeysuser"+goos, 80, 24, m.View())
	}
}
