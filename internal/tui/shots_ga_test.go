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
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// TestRenderReopenedWorkflow draws a session reopened during a workflow:
// the note on where it stood, the suggestion to carry on, and command lines
// that timed out, were stopped and failed, with their times. Set
// KYRO_RENDER_GA to a folder to write the frames there.
func TestRenderReopenedWorkflow(t *testing.T) {
	out := os.Getenv("KYRO_RENDER_GA")
	if out == "" {
		t.Skip("set KYRO_RENDER_GA")
	}
	lipgloss.SetColorProfile(termenv.TrueColor)
	lipgloss.SetHasDarkBackground(true)
	setTheme("kyro")
	for _, sz := range [][2]int{{160, 45}, {120, 40}, {100, 30}, {80, 24}} {
		m := fullModel(t, sz[0], sz[1])
		m.o.Version = "v0.1.47"
		m.o.Root = "/home/sam/code/notes"
		now := time.Now()
		m.a.State().Workflow = &tools.Workflow{Goal: "Add tags to notes: tag, untag and list --tag, stored with each note", Phase: "review",
			Started:    now.Add(-9 * time.Minute),
			PhaseStart: map[string]time.Time{"plan": now.Add(-9 * time.Minute), "build": now.Add(-6 * time.Minute), "review": now},
			PhaseEnd:   map[string]time.Time{"plan": now.Add(-6*time.Minute - time.Second), "build": now.Add(-2 * time.Minute)},
			Results:    map[string]string{"plan": "plan approved: 6 changes, 9 checks", "build": "built and verified"}}
		m.emit(func(w int) string {
			return renderUser("Use a workflow: add tags to notes (tag, untag, list --tag).", w)
		})
		for _, e := range []agent.Event{
			{Kind: agent.EvToolEnd, Tool: "run_shell_command", Summary: "python3 -m unittest -q", Display: "exit 1 · 0.2s", IsError: true,
				Output: "exit_code: 1\nstderr:\nFAIL: test_untag_missing\nAssertionError: 0 != 1\nFAILED (failures=1)\n"},
			{Kind: agent.EvToolEnd, Tool: "run_shell_command", Summary: "npm run e2e", Display: "timed out · 2m", IsError: true,
				Output: "exit_code: -1\nstdout:\nrunning 14 specs\n"},
			{Kind: agent.EvToolEnd, Tool: "run_shell_command", Summary: "python3 notes.py serve", Display: "stopped · 3.1s", IsError: true,
				Output: "exit_code: -1\nstdout:\nserving on :8000\n"},
			{Kind: agent.EvToolEnd, Tool: "jobs", Summary: "tell 3", Display: "passed to agent 3", Output: "Passed to agent 3 (reviewer); it reads it at its next step."},
		} {
			m.onEvent(e)
		}
		note := agent.Resumed{Phase: "review", Stopped: []agent.ClosedAgent{{ID: 3, Role: "reviewer"}}}.Notice()
		m.say(note, "info")
		m.setSuggest("carry on with the workflow")
		m.sideAt = time.Time{}
		v := m.View()
		name := fmt.Sprintf("resume_%dx%d", sz[0], sz[1])
		os.WriteFile(filepath.Join(out, name+".log"), []byte("\x1b[H\x1b[2J"+strings.ReplaceAll(v, "\n", "\r\n")), 0o644)
		os.WriteFile(filepath.Join(out, name+".size"), []byte(fmt.Sprintf("%d %d\n", sz[0], sz[1])), 0o644)
	}
}

// TestRenderCopyOfOpenSession draws kyro -c going on in a copy of a session
// another Kyro has open during a workflow: the warning, the note that the
// workflow stays in the other window, no workflow panel and no suggestion
// to carry it on. Set KYRO_RENDER_GA to a folder to write the frames there.
func TestRenderCopyOfOpenSession(t *testing.T) {
	out := os.Getenv("KYRO_RENDER_GA")
	if out == "" {
		t.Skip("set KYRO_RENDER_GA")
	}
	lipgloss.SetColorProfile(termenv.TrueColor)
	lipgloss.SetHasDarkBackground(true)
	setTheme("kyro")
	for _, sz := range [][2]int{{160, 45}, {120, 40}, {100, 30}, {80, 24}} {
		m := fullModel(t, sz[0], sz[1])
		m.o.Version = "v0.1.47"
		m.o.Root = "/home/sam/code/notes"
		m.emit(func(w int) string {
			return renderUser("Use a workflow: add tags to notes (tag, untag, list --tag).", w)
		})
		m.say("The last session is open in another Kyro window, so this one goes on in a copy of it.", "warn")
		m.say(agent.Resumed{Phase: "review", Elsewhere: true}.Notice(), "info")
		m.sideAt = time.Time{}
		v := m.View()
		name := fmt.Sprintf("copy_%dx%d", sz[0], sz[1])
		os.WriteFile(filepath.Join(out, name+".log"), []byte("\x1b[H\x1b[2J"+strings.ReplaceAll(v, "\n", "\r\n")), 0o644)
		os.WriteFile(filepath.Join(out, name+".size"), []byte(fmt.Sprintf("%d %d\n", sz[0], sz[1])), 0o644)
	}
}

// TestRenderBackFromCopy draws kyro -c going back from a copy to the
// session it copied, once the other window has closed: the warning that
// says so, the note on where the workflow stood and the suggestion to carry
// it on. Set KYRO_RENDER_GA to a folder to write the frames there.
func TestRenderBackFromCopy(t *testing.T) {
	out := os.Getenv("KYRO_RENDER_GA")
	if out == "" {
		t.Skip("set KYRO_RENDER_GA")
	}
	lipgloss.SetColorProfile(termenv.TrueColor)
	lipgloss.SetHasDarkBackground(true)
	setTheme("kyro")
	for _, sz := range [][2]int{{160, 45}, {120, 40}, {100, 30}, {80, 24}} {
		m := fullModel(t, sz[0], sz[1])
		m.o.Version = "v0.1.47"
		m.o.Root = "/home/sam/code/notes"
		now := time.Now()
		m.a.State().Workflow = &tools.Workflow{Goal: "Add tags to notes: tag, untag and list --tag, stored with each note", Phase: "review",
			Started:    now.Add(-9 * time.Minute),
			PhaseStart: map[string]time.Time{"plan": now.Add(-9 * time.Minute), "build": now.Add(-6 * time.Minute), "review": now},
			PhaseEnd:   map[string]time.Time{"plan": now.Add(-6*time.Minute - time.Second), "build": now.Add(-2 * time.Minute)},
			Results:    map[string]string{"plan": "plan approved: 6 changes, 9 checks", "build": "built and verified"}}
		m.emit(func(w int) string {
			return renderUser("Use a workflow: add tags to notes (tag, untag, list --tag).", w)
		})
		m.say("The last session is a copy made while this one was open in another Kyro window. This one holds the workflow, so Kyro goes on here; /resume opens the copy.", "warn")
		m.say(agent.Resumed{Phase: "review", Stopped: []agent.ClosedAgent{{ID: 3, Role: "reviewer"}}}.Notice(), "info")
		m.setSuggest("carry on with the workflow")
		m.sideAt = time.Time{}
		v := m.View()
		name := fmt.Sprintf("back_%dx%d", sz[0], sz[1])
		os.WriteFile(filepath.Join(out, name+".log"), []byte("\x1b[H\x1b[2J"+strings.ReplaceAll(v, "\n", "\r\n")), 0o644)
		os.WriteFile(filepath.Join(out, name+".size"), []byte(fmt.Sprintf("%d %d\n", sz[0], sz[1])), 0o644)
	}
}
