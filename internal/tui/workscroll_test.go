package tui

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// longReport is a critic's report of n lines, its last line marked.
func longReport(n int) string {
	var b strings.Builder
	b.WriteString("## Findings\n\n")
	for i := 1; i < n-2; i++ {
		fmt.Fprintf(&b, "- finding %d: the tag command accepts an empty word\n", i)
	}
	b.WriteString("\nLast line of the report.")
	return b.String()
}

// reportedModel is a model whose agent ran one explorer, which reported
// report; the task list holds one step, so the work view has two items.
func reportedModel(t *testing.T, report string) *model {
	t.Helper()
	var mu sync.Mutex
	n := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		n++
		k := n
		mu.Unlock()
		w.Header().Set("Content-Type", "text/event-stream")
		text := "Done."
		switch k {
		case 1:
			b, _ := json.Marshal(map[string]any{"role": "explorer", "task": "Find where tags are parsed."})
			text = `<tool_call>{"name": "agent", "arguments": ` + string(b) + `}</tool_call>`
		case 2:
			text = report
		}
		q, _ := json.Marshal(text)
		fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":%s}}]}\n\ndata: [DONE]\n\n", q)
	}))
	t.Cleanup(srv.Close)
	a := agent.New(agent.Config{
		Root: t.TempDir(), Main: agent.Model{Provider: "fake", Client: provider.New(srv.URL, ""), Info: provider.ModelInfo{ID: "m", Context: 100000}},
		Mode: permission.Full, Headless: true, TmpDir: t.TempDir(), MemDir: t.TempDir(), MaxSubagents: 2, System: "s",
	}, NewBridge())
	if err := a.Run(context.Background(), "explore"); err != nil {
		t.Fatal(err)
	}
	runs := a.Runs()
	if len(runs) != 1 || !strings.Contains(runs[0].Report, "Last line of the report.") {
		t.Fatalf("the explorer should have reported: %+v", runs)
	}
	a.State().Todos = []tools.Todo{{Content: "look at the tags", Status: "in_progress"}}
	m := newModel(Options{Agent: a, Root: t.TempDir(), Settings: &config.Settings{}})
	m.Update(teaSize(160, 40))
	return m
}

// The detail pane scrolls: a long report is read to its end.
func TestWorkViewReportScrollsToItsEnd(t *testing.T) {
	m := reportedModel(t, longReport(120))
	m.Update(tea.KeyMsg{Type: tea.KeyTab})
	onAltScreen(m)
	if m.work == nil {
		t.Fatal("tab opens the work view")
	}
	m.Update(tea.KeyMsg{Type: tea.KeyDown}) // the tasks, then the agent
	v := ansi.Strip(m.View())
	if !strings.Contains(v, "AGENT") || !strings.Contains(v, "more lines · pgdn") || strings.Contains(v, "Last line of the report.") {
		t.Fatalf("the agent's pane starts at its top, with more below:\n%s", v)
	}
	if !strings.Contains(v, "Findings") || strings.Contains(v, "## Findings") {
		t.Fatalf("the report is drawn as Markdown:\n%s", v)
	}
	for i := 0; i < 10 && !strings.Contains(ansi.Strip(m.View()), "Last line of the report."); i++ {
		m.Update(tea.KeyMsg{Type: tea.KeyPgDown})
	}
	v = ansi.Strip(m.View())
	if !strings.Contains(v, "Last line of the report.") || strings.Contains(v, "more lines · pgdn") {
		t.Fatalf("pgdn reaches the report's last line:\n%s", v)
	}
	if lines := strings.Split(m.View(), "\n"); len(lines) != 40 {
		t.Fatalf("the view fills the window: %d rows", len(lines))
	}
	m.Update(tea.KeyMsg{Type: tea.KeyHome})
	if v := ansi.Strip(m.View()); !strings.Contains(v, "ITS TASK") {
		t.Fatalf("home goes back to the top:\n%s", v)
	}
	m.Update(tea.KeyMsg{Type: tea.KeyUp})
	m.View()
	if m.work.scroll != 0 {
		t.Fatal("a new choice starts at its top")
	}
}

// The wheel over the pane scrolls it; over the list it moves the choice.
func TestWorkViewWheelScrollsThePaneOrMovesTheChoice(t *testing.T) {
	m := reportedModel(t, longReport(120))
	m.Update(tea.KeyMsg{Type: tea.KeyTab})
	onAltScreen(m)
	m.Update(tea.KeyMsg{Type: tea.KeyDown})
	m.View()
	sel := m.work.sel
	m.Update(tea.MouseMsg{X: 120, Y: 10, Button: tea.MouseButtonWheelDown, Action: tea.MouseActionPress})
	if m.work.scroll != 3 || m.work.sel != sel {
		t.Fatalf("the wheel over the right half scrolls: scroll %d, sel %d", m.work.scroll, m.work.sel)
	}
	m.Update(tea.MouseMsg{X: 10, Y: 10, Button: tea.MouseButtonWheelDown, Action: tea.MouseActionPress})
	if m.work.sel == sel {
		t.Fatal("the wheel over the left half changes the choice")
	}
}

func TestWorkViewCopiesTheReport(t *testing.T) {
	var got string
	old := copyText
	copyText = func(s string) string { got = s; return "terminal" }
	defer func() { copyText = old }()
	report := longReport(30)
	m := reportedModel(t, report)
	m.Update(tea.KeyMsg{Type: tea.KeyTab})
	onAltScreen(m)
	m.Update(tea.KeyMsg{Type: tea.KeyDown})
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("c")})
	if !strings.HasPrefix(got, "## Findings") || !strings.HasSuffix(got, "Last line of the report.") {
		t.Fatalf("c copies the report as written: %q", got)
	}
	want := fmt.Sprintf("Sent the report (%d lines) to your terminal's clipboard", strings.Count(report, "\n")+1)
	if v := ansi.Strip(m.View()); !strings.Contains(v, want) {
		t.Fatalf("the copy is said:\n%s", v)
	}
}
