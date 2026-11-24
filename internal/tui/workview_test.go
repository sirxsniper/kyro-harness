package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

func TestWorkViewFitsTheScreen(t *testing.T) {
	srv := fakeServer()
	defer srv.Close()
	a := agent.New(agent.Config{
		Root: t.TempDir(), Main: agent.Model{Provider: "fake", Client: provider.New(srv.URL, ""), Info: provider.ModelInfo{ID: "m", Context: 100000}},
		Mode: permission.Full, Headless: true, TmpDir: t.TempDir(), MemDir: t.TempDir(),
	}, NewBridge())
	a.State().Todos = []tools.Todo{{Content: "first step", Status: "completed"}, {Content: "second step", Status: "in_progress"}}
	m := newModel(Options{Agent: a, Root: t.TempDir(), Settings: &config.Settings{}})
	for _, size := range [][2]int{{150, 40}, {100, 30}, {80, 24}} {
		m.width, m.height = size[0], size[1]
		m.work = &workView{}
		v := m.viewWork()
		lines := strings.Split(v, "\n")
		if len(lines) != size[1] {
			t.Errorf("%dx%d: %d lines", size[0], size[1], len(lines))
		}
		for i, l := range lines {
			if w := lipgloss.Width(l); w >= size[0] {
				t.Errorf("%dx%d: line %d is %d wide: %q", size[0], size[1], i, w, l)
			}
		}
		if !strings.Contains(v, "WORK") || !strings.Contains(v, "second step") {
			t.Errorf("%dx%d: header or tasks missing:\n%s", size[0], size[1], v)
		}
	}
}

func TestBurstTextKeepsWordsThatAreKeyNames(t *testing.T) {
	srv := fakeServer()
	defer srv.Close()
	a := agent.New(agent.Config{
		Root: t.TempDir(), Main: agent.Model{Provider: "fake", Client: provider.New(srv.URL, ""), Info: provider.ModelInfo{ID: "m", Context: 100000}},
		Mode: permission.Full, Headless: true, TmpDir: t.TempDir(), MemDir: t.TempDir(),
	}, NewBridge())
	m := newModel(Options{Agent: a, Root: t.TempDir(), Settings: &config.Settings{}})
	m.width = 100
	for _, w := range []string{"go", " ", "to", " ", "the", " ", "end", " ", "and", " ", "up"} {
		k := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(w)}
		if w == " " {
			k = tea.KeyMsg{Type: tea.KeySpace, Runes: []rune(" ")}
		}
		m.Update(k)
	}
	if got := m.ta.Value(); got != "go to the end and up" {
		t.Fatalf("input = %q", got)
	}
}

func TestRepliesDrawMarkdownTables(t *testing.T) {
	out := ansiStrip(renderReply("Here:\n\n| Name | Where |\n|---|---|\n| main | main.go:5 |\n| total | main.go:10 |\n\nDone.", 100))
	if strings.Contains(out, "|---|") || !strings.Contains(out, "─┼─") || !strings.Contains(out, "total │ main.go:10") {
		t.Fatalf("table not drawn:\n%s", out)
	}
	wide := "| a | b |\n|---|---|\n| " + strings.Repeat("x", 200) + " | y |"
	if !strings.Contains(ansiStrip(renderReply(wide, 80)), "| a | b |") {
		t.Fatal("a table too wide for the screen must stay as it was written")
	}
}

func ansiStrip(s string) string { return ansi.Strip(s) }

func TestStreamedTableIsDrawnWhenItEnds(t *testing.T) {
	srv := fakeServer()
	defer srv.Close()
	a := agent.New(agent.Config{
		Root: t.TempDir(), Main: agent.Model{Provider: "fake", Client: provider.New(srv.URL, ""), Info: provider.ModelInfo{ID: "m", Context: 100000}},
		Mode: permission.Full, Headless: true, TmpDir: t.TempDir(), MemDir: t.TempDir(),
	}, NewBridge())
	m := newModel(Options{Agent: a, Root: t.TempDir(), Settings: &config.Settings{}})
	m.width = 100
	m.streamFeed("The functions:\n| Name | Line |\n|---|---|\n| main | 5 |\n")
	m.streamFeed("| total | 10 |\nThat is all.\n")
	m.streamFlush()
	var all []string
	for _, b := range m.printed {
		all = append(all, ansi.Strip(b(100)))
	}
	out := strings.Join(all, "\n")
	if !strings.Contains(out, "─┼─") || strings.Contains(out, "|---|") || !strings.Contains(out, "total │ 10") || !strings.Contains(out, "That is all.") {
		t.Fatalf("streamed table:\n%s", out)
	}
}

func TestStepDetailDropsTheRepeatedSummary(t *testing.T) {
	cases := []struct{ summary, display, want string }{
		{"calc.go", "calc.go · 16 lines", "16 lines"},
		{"go test ./...", "exit 0 · 200ms", "exit 0 · 200ms"},
		{"calc.go", "calc.go", ""},
		{"calc.go", "", ""},
	}
	for _, c := range cases {
		if got := stepDetail(c.summary, c.display); got != c.want {
			t.Errorf("stepDetail(%q, %q) = %q, want %q", c.summary, c.display, got, c.want)
		}
	}
}

func TestAskedCompactionIsNotCalledAutomatic(t *testing.T) {
	m := &model{width: 80}
	m.onEvent(agent.Event{Kind: agent.EvCompacted, Text: "Context compacted at 5k of 524k."})
	m.compacting = true
	m.onEvent(agent.Event{Kind: agent.EvCompacted, Text: "Context compacted at 5k of 524k."})
	got := strings.Join(printedText(m), "\n")
	if strings.Count(got, "Context compacted automatically") != 1 {
		t.Fatalf("only the compaction Kyro started itself is automatic, got:\n%s", got)
	}
	m.endRun()
	if m.compacting {
		t.Fatal("the end of a run must clear the /compact flag")
	}
}
