package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/commands"
	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// The prompt typed at the start of a recorded workflow run: one long line.
const longPrompt = "Use a workflow: add tags to notes. `notes tag N WORD` adds a tag to note N, `notes untag N WORD` removes it, `notes list --tag WORD` shows only the notes with that tag, and `notes list` shows a note's tags after its text. Tags are stored with each note in the notes file."

// Not a check: draws the input box and the terminal signals' scenes into
// recordings, for screenshots (KYRO_SHOTS_GI=folder).
func TestRenderInputShots(t *testing.T) {
	dir := os.Getenv("KYRO_SHOTS_GI")
	if dir == "" {
		t.Skip("set KYRO_SHOTS_GI")
	}
	lipgloss.SetColorProfile(termenv.TrueColor)
	lipgloss.SetHasDarkBackground(true)
	setTheme("kyro")
	write := func(name, frame string) {
		frame = strings.ReplaceAll(frame, tea.FillPoint, "")
		os.WriteFile(filepath.Join(dir, name+".log"), []byte("\x1b[H\x1b[2J"+strings.ReplaceAll(frame, "\n", "\r\n")), 0o644)
	}
	scene := func(w, h int) *model {
		m := fullModel(t, w, h)
		m.o.Version = "v0.1.47"
		m.o.Root = "/home/sam/code/notes"
		m.git = gitState{branch: "main", dirty: 3, known: true}
		m.stats.CtxUsed, m.stats.CtxMax = 5_000, 1_048_576
		m.sideAt = time.Time{}
		return m
	}
	for _, sz := range [][2]int{{160, 45}, {120, 40}, {100, 30}, {80, 24}} {
		m := scene(sz[0], sz[1])
		m.setInput([]rune(longPrompt), len([]rune(longPrompt)))
		write(fmt.Sprintf("prompt-%dx%d", sz[0], sz[1]), m.View())
		// The same prompt typed a key at a time.
		m = scene(sz[0], sz[1])
		typeIn(m, longPrompt)
		write(fmt.Sprintf("typed-%dx%d", sz[0], sz[1]), m.View())
	}

	// Lines made with ctrl+j, one under another from the first.
	m0 := scene(100, 30)
	for i, l := range []string{"Three things:", "1. the tags", "2. the list filter", "3. the README"} {
		if i > 0 {
			m0.Update(tea.KeyMsg{Type: tea.KeyCtrlJ})
		}
		typeIn(m0, l)
	}
	m0.Update(tea.KeyMsg{Type: tea.KeyCtrlJ})
	write("lines-100x30", m0.View())

	// A long paste is one token in the box.
	m := scene(160, 45)
	var trace strings.Builder
	for i := 1; i <= 3000; i++ {
		fmt.Fprintf(&trace, "\tat notes.store.load (store.py:%d)\n", i)
	}
	typeIn(m, "Why does the import fail here? ")
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(trace.String()), Paste: true})
	typeIn(m, " The file is in UTF-8.")
	write("paste-160x45", m.View())

	// Up brings the message with the paste back as it was in the box, and
	// one from an earlier session with a tab comes back as one token.
	for _, sz := range [][2]int{{160, 45}, {80, 24}} {
		m := scene(sz[0], sz[1])
		typeIn(m, "Why does the import fail here? ")
		m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(trace.String()), Paste: true})
		m.Update(tea.KeyMsg{Type: tea.KeyEnter})
		m.endRun()
		m.Update(tea.KeyMsg{Type: tea.KeyUp})
		write(fmt.Sprintf("recall-%dx%d", sz[0], sz[1]), m.View())
	}
	// A work command with a long paste shows it as one token on its line.
	m = scene(160, 45)
	m.o.Commands = map[string]*commands.Command{"review": {Name: "review", Body: "Review this: $ARGUMENTS"}}
	typeIn(m, "/review ")
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(strings.Repeat("\tat retry (client.go:12)\n", 60)), Paste: true})
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	write("command-paste-160x45", m.View())

	// A paste over the choices a turn left writes a message of one's own,
	// the paste a token.
	m = scene(120, 40)
	m.offer = &tools.Question{Text: "Which next?", Options: []string{"Run the tests", "Update the README"}, Recommended: 0}
	m.openOffer()
	write("offer-120x40", m.View())
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(trace.String()), Paste: true})
	typeIn(m, " Why does this fail?")
	write("offer-paste-120x40", m.View())

	// While Kyro works: a paste told with Enter, a line kept with Tab, then
	// a paste of only tabs and line ends, which neither key sends, so the
	// status line offers neither.
	for _, sz := range [][2]int{{160, 45}, {80, 24}} {
		m := scene(sz[0], sz[1])
		m.running, m.agentTurn = true, true
		m.started, m.turnStart = time.Now(), time.Now()
		m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("\tif err != nil {\n\t\treturn err\n\t}\n"), Paste: true})
		m.Update(tea.KeyMsg{Type: tea.KeyEnter})
		typeIn(m, "and keep it short")
		m.Update(tea.KeyMsg{Type: tea.KeyTab})
		m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("\t\n\t\n"), Paste: true})
		m.Update(tea.KeyMsg{Type: tea.KeyTab})
		write(fmt.Sprintf("told-blank-%dx%d", sz[0], sz[1]), m.View())
	}

	// A token's name typed and its value pasted: the paste stays a token
	// and a line says the token was kept out of the chat.
	m = scene(160, 45)
	typeIn(m, "Call the staging API with it, my token is ")
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("eyJhbGciOiJSUzI1NiJ9." + strings.Repeat("aB3dE5fG7h", 110)), Paste: true})
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	write("paste-secret-160x45", m.View())

	m = scene(120, 40)
	m.history = []string{"build:\n\tgo build ./...\n\tgo vet ./..."}
	m.Update(tea.KeyMsg{Type: tea.KeyUp})
	write("recall-tab-120x40", m.View())

	// Typing at the top of a 1,500-line message shows the cursor's row,
	// the first, at the top of the box.
	m = scene(100, 30)
	long := longMessage(m.ta.Width())
	m.setInput([]rune(long), 0)
	typeIn(m, "Fix the import: ")
	write("longtop-100x30", m.View())

	// Ctrl+C clears the box and says how to get it back.
	m = scene(160, 45)
	typeIn(m, "half written thought about the tags")
	m.Update(tea.KeyMsg{Type: tea.KeyCtrlC})
	write("cleared-160x45", m.View())

	// The empty box names the new-line key.
	write("empty-80x24", scene(80, 24).View())

	// Quitting while a workflow runs says what it would stop.
	m = scene(120, 40)
	now := time.Now()
	m.a.State().Workflow = &tools.Workflow{Goal: "Add tags to notes", Phase: "review", Started: now.Add(-9 * time.Minute),
		PhaseStart: map[string]time.Time{"plan": now.Add(-9 * time.Minute), "build": now.Add(-6 * time.Minute), "review": now.Add(-time.Minute)},
		PhaseEnd:   map[string]time.Time{"plan": now.Add(-6 * time.Minute), "build": now.Add(-time.Minute)}}
	old := backgroundOf
	backgroundOf = func(*agent.Agent) []tools.BackgroundItem {
		return []tools.BackgroundItem{
			{ID: 3, Kind: tools.KindAgent, Role: "reviewer", Running: true},
			{ID: 4, Kind: tools.KindShell, Label: "npm run dev", Running: true},
		}
	}
	m.Update(tea.KeyMsg{Type: tea.KeyCtrlD})
	m.sideAt = time.Time{}
	write("quitwarn-120x40", m.View())
	backgroundOf = old

	// The classic layout: its header, then the box with the long prompt.
	c := provider.New("http://127.0.0.1:1", "")
	a := agent.New(agent.Config{Root: t.TempDir(), Main: agent.Model{Client: c, Info: provider.ModelInfo{ID: "kyro", Context: 1_048_576}}}, NewBridge())
	cm := newModel(Options{Agent: a, Root: "/home/sam/code/notes", Settings: &config.Settings{}, Version: "v0.1.47"})
	cm.Update(teaSize(120, 40))
	cm.setInput([]rune(longPrompt), len([]rune(longPrompt)))
	write("classic-120x40", cm.header(120)+"\n"+cm.view())
}
