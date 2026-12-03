package tui

import (
	"fmt"
	"os"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// Not checks: scenes of the permission box's keys and choices, a failed
// tool's reason, the status bar's state and gauges, the work view, the
// settings and the 16 colours, drawn into recordings for screenshots
// (KYRO_SHOTS_POLISH=dir). Each writes name.log and name.size.
func TestShotsPolish(t *testing.T) {
	dir := os.Getenv("KYRO_SHOTS_POLISH")
	if dir == "" {
		t.Skip("set KYRO_SHOTS_POLISH")
	}
	t.Setenv("KYRO_SHOTS_FIT", dir)
	fitShotDir(t)
	push := func(m *model) {
		req := shellReq("git push")
		req.Remember = "`git push`"
		askPerm(m, req)
	}
	fitShot(t, dir, "permrule", fitSizes, push)
	fitShot(t, dir, "permrulesel", fitSizes, func(m *model) {
		push(m)
		m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("j")})
	})
	fitShot(t, dir, "permlong", append(fitSizes, [2]int{53, 24}, [2]int{50, 45}, [2]int{44, 16}, [2]int{40, 12}), func(m *model) {
		askPerm(m, shellReq(longScript(40, 0, "")))
	})
	fitShot(t, dir, "permfull", append(fitSizes, [2]int{50, 14}, [2]int{60, 30}), func(m *model) {
		askPerm(m, shellReq(longScript(100, 0, "")))
		m.View()
		m.Update(boxKey("ctrl+o"))
	})
	fitShot(t, dir, "permtyping", [][2]int{{80, 24}, {44, 16}}, func(m *model) {
		askPerm(m, shellReq(longScript(40, 0, "")))
		m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("3")})
	})

	// Failed tools: the reason is read once, whole, under the line.
	reason := "old_string not found in notes/cli.py: the text you gave appears nowhere in the file, not even with its spaces evened out; read the lines again and copy them exactly as they are, then try the edit once more."
	for _, sz := range fitSizes {
		m := shotModel(t, sz[0], sz[1])
		m.emit(func(w int) string { return renderUser("Tag the notes and run the tests.", w) })
		ev := func(e agent.Event) { m.onEvent(e) }
		ev(agent.Event{Kind: agent.EvToolEnd, Tool: "read_file", Summary: "notes/missing.py", Display: "no such file: notes/missing.py", IsError: true, Output: "no such file: notes/missing.py. Use glob to find it."})
		ev(agent.Event{Kind: agent.EvToolEnd, Tool: "edit", Summary: "notes/cli.py", Display: reason[:80] + "…", IsError: true, Output: reason})
		ev(agent.Event{Kind: agent.EvToolEnd, Tool: "edit", Summary: "notes/store.py", Display: "blocked: the file is outside the project", IsError: true})
		ev(agent.Event{Kind: agent.EvToolEnd, Tool: "run_shell_command", Summary: "rm -rf build", Display: "declined", IsError: true, Output: "The user declined: keep the build folder, it holds the release."})
		ev(agent.Event{Kind: agent.EvToolEnd, Tool: "read_file", Summary: "notes/store.py", Display: "notes/store.py · 109 lines"})
		shotWrite(t, dir, fmt.Sprintf("toolfail_%dx%d", sz[0], sz[1]), m)
	}

	// The one-row status bar beside the sidebar, in each state, and the
	// two-row bar without it.
	for _, sz := range fitSizes {
		for _, st := range []struct {
			name string
			set  func(m *model)
		}{
			{"ready", func(m *model) {}},
			{"working", func(m *model) { m.running, m.started = true, time.Now().Add(-12*time.Second) }},
			{"writing", func(m *model) { m.running, m.started, m.stats.LiveTPS = true, time.Now().Add(-12*time.Second), 9.8 }},
			{"writingfast", func(m *model) { m.running, m.started, m.stats.LiveTPS = true, time.Now().Add(-12*time.Second), 102.4 }},
			{"waiting", func(m *model) {
				m.ask = newAsk(tools.Question{Text: "Which way?", Options: []string{"Keep it", "Change it"}}, make(chan string, 1))
			}},
			{"full", func(m *model) { m.stats.CtxUsed = 700_000 }},
		} {
			m := frameScene(t, sz[0], sz[1], "/home/sam/code/notes")
			for i := range 40 {
				m.emit(static(fmt.Sprintf("  conversation line %d", i)))
			}
			st.set(m)
			shotWrite(t, dir, fmt.Sprintf("status-%s_%dx%d", st.name, sz[0], sz[1]), m)
		}
		a := agent.New(agent.Config{Root: t.TempDir()}, NewBridge())
		m := newModel(Options{Agent: a, Root: "/home/sam/code/notes", Settings: &config.Settings{}, MemDir: t.TempDir(), Version: "v0.1.47"})
		m.full = true
		m.Update(tea.WindowSizeMsg{Width: sz[0], Height: sz[1]})
		m.stats.CtxMax = 262_144
		shotWrite(t, dir, fmt.Sprintf("status-nomodel_%dx%d", sz[0], sz[1]), m)
		m.connecting = true
		m.dirty()
		shotWrite(t, dir, fmt.Sprintf("status-connecting_%dx%d", sz[0], sz[1]), m)
	}

	for _, sz := range fitSizes {
		m := reportedModel(t, "Tags are parsed in notes/cli.py, in parse_tags, which splits on commas.\n\nLast line of the report.")
		m.o.Version = "v0.1.47"
		m.Update(teaSize(sz[0], sz[1]))
		m.Update(tea.KeyMsg{Type: tea.KeyTab})
		onAltScreen(m)
		m.Update(tea.KeyMsg{Type: tea.KeyDown})
		shotWrite(t, dir, fmt.Sprintf("work_%dx%d", sz[0], sz[1]), m)
	}

	fitShot(t, dir, "settings", fitSizes, func(m *model) { m.cmdConfig() })

	// A light 16-colour terminal: a change that went through is never red.
	lipgloss.SetColorProfile(termenv.ANSI)
	lipgloss.SetHasDarkBackground(false)
	buildStyles()
	t.Cleanup(func() {
		lipgloss.SetHasDarkBackground(true)
		applyTheme(builtinThemes[0])
	})
	for _, sz := range [][2]int{{120, 40}, {80, 24}} {
		m := shotModel(t, sz[0], sz[1])
		m.emit(func(w int) string { return renderUser("Tag the notes and run the tests.", w) })
		m.onEvent(agent.Event{Kind: agent.EvToolEnd, Tool: "write_file", Summary: "test_notes.py", Display: "test_notes.py · 112 lines"})
		shotTools(m)
		shotWrite(t, dir, fmt.Sprintf("tools16light_%dx%d", sz[0], sz[1]), m)
	}
}
