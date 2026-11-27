package tui

import (
	"fmt"
	"strings"
	"testing"
	"time"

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
	out := ansiStrip(renderMarkdown("Here:\n\n| Name | Where |\n|---|---|\n| main | main.go:5 |\n| total | main.go:10 |\n\nDone.", 100, true))
	if strings.Contains(out, "|---|") || !strings.Contains(out, "─┼─") || !strings.Contains(out, "total │ main.go:10") {
		t.Fatalf("table not drawn:\n%s", out)
	}
	wide := "| a | b |\n|---|---|\n| " + strings.Repeat("x", 200) + " | y |"
	if out := ansiStrip(renderMarkdown(wide, 80, true)); strings.Contains(out, "| a | b |") || !strings.Contains(out, "─┼─") {
		t.Fatalf("a table too wide for the screen is fitted to it:\n%s", out)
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

func TestThinkingIsCollapsedUntilAsked(t *testing.T) {
	srv := fakeServer()
	defer srv.Close()
	a := agent.New(agent.Config{
		Root: t.TempDir(), Main: agent.Model{Provider: "fake", Client: provider.New(srv.URL, ""), Info: provider.ModelInfo{ID: "m", Context: 100000}},
		Mode: permission.Full, Headless: true, TmpDir: t.TempDir(), MemDir: t.TempDir(),
	}, NewBridge())
	m := newModel(Options{Agent: a, Root: t.TempDir(), Settings: &config.Settings{}})
	m.width, m.height = 100, 40
	m.thinking = true
	var long []string
	for i := 0; i < 60; i++ {
		long = append(long, fmt.Sprintf("step %d of the reasoning", i))
	}
	m.reasonFeed(strings.Join(long, "\n"))
	if m.reasonLive(m.width) != "" {
		t.Fatal("collapsed by default: no reasoning text until asked")
	}
	m.reasonToggle() // ctrl+t while thinking
	live := ansi.Strip(m.reasonLive(m.width))
	lines := strings.Split(live, "\n")
	if len(lines) < 20 || !strings.Contains(live, "step 59") || !strings.Contains(live, "earlier lines above") {
		t.Fatalf("open: it must grow to the room the screen has and keep the newest lines (%d lines):\n%s", len(lines), live)
	}
	if len(lines) > m.height {
		t.Fatalf("never taller than the screen: %d lines", len(lines))
	}
	m.reasonToggle()
	if m.reasonLive(m.width) != "" {
		t.Fatal("ctrl+t again closes it")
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
	m := thinkingModel(t)
	m.onEvent(agent.Event{Kind: agent.EvCompacted, Text: "At 5k of 524k context."})
	if got := strings.Join(printedText(m), "\n"); !strings.Contains(got, "Conversation compacted automatically") {
		t.Fatalf("one Kyro started itself is automatic:\n%s", got)
	}
	m.compacting = true
	m.onEvent(agent.Event{Kind: agent.EvCompacted, Text: "At 5k of 524k context."})
	if got := strings.Join(printedText(m), "\n"); !strings.Contains(got, "Conversation compacted") || strings.Contains(got, "automatically") {
		t.Fatalf("one the user asked for is not, and the screen starts again from it:\n%s", got)
	}
	m.endRun()
	if m.compacting {
		t.Fatal("the end of a run must clear the /compact flag")
	}
}

func TestLongPickerFitsTheScreen(t *testing.T) {
	srv := fakeServer()
	defer srv.Close()
	a := agent.New(agent.Config{
		Root: t.TempDir(), Main: agent.Model{Provider: "fake", Client: provider.New(srv.URL, ""), Info: provider.ModelInfo{ID: "m", Context: 100000}},
		Mode: permission.Full, Headless: true, TmpDir: t.TempDir(), MemDir: t.TempDir(),
	}, NewBridge())
	m := newModel(Options{Agent: a, Root: t.TempDir(), Settings: &config.Settings{}})
	m.width, m.height = 100, 24
	var items []pickItem
	for i := 0; i < 30; i++ {
		items = append(items, pickItem{fmt.Sprintf("item %d", i), "", i})
	}
	m.pick = &picker{title: "Many", items: items, sel: 20}
	v := ansi.Strip(m.viewPicker())
	if n := len(strings.Split(v, "\n")); n > m.height-4 {
		t.Fatalf("picker is %d lines on a %d-line screen:\n%s", n, m.height, v)
	}
	if !strings.Contains(v, "item 20") || !strings.Contains(v, "more") {
		t.Fatalf("the choice and the hidden count must show:\n%s", v)
	}
}

func TestAgentDetailKeepsItsFiguresAndSaysItIsThinking(t *testing.T) {
	srv := fakeServer()
	defer srv.Close()
	a := agent.New(agent.Config{
		Root: t.TempDir(), Main: agent.Model{Provider: "fake", Client: provider.New(srv.URL, ""), Info: provider.ModelInfo{ID: "m", Context: 100000}},
		Mode: permission.Full, Headless: true, TmpDir: t.TempDir(), MemDir: t.TempDir(),
	}, NewBridge())
	m := newModel(Options{Agent: a, Root: t.TempDir(), Settings: &config.Settings{}})
	r := agent.Run{Role: "critic", Task: "Try to break the change.", Phase: "review", BgID: 6, State: "running", Started: time.Now().Add(-6 * time.Second), Tokens: 1200}
	for _, w := range []int{120, 70, 50} {
		out := ansi.Strip(strings.Join(m.agentDetail(r, w), "\n"))
		if !strings.Contains(out, "agent 6") || !strings.Contains(out, "1.2k tokens") || !strings.Contains(out, "0 tools · ") {
			t.Errorf("width %d: the title or its figures are missing:\n%s", w, out)
		}
		if strings.Contains(out, "starting…") || !strings.Contains(out, "thinking…") {
			t.Errorf("width %d: a running agent with no step yet is thinking:\n%s", w, out)
		}
		for i, l := range strings.Split(out, "\n") {
			if lipgloss.Width(l) > w {
				t.Errorf("width %d: line %d is %d wide: %q", w, i, lipgloss.Width(l), l)
			}
		}
	}
}

// A stopped workflow shows where it stopped, never as done.
func TestStoppedWorkflowReadsAsStopped(t *testing.T) {
	now := time.Now()
	wf := &tools.Workflow{Goal: "Add pin", Phase: "done", Stopped: "the user asked", StoppedIn: "review", Started: now.Add(-time.Minute),
		PhaseStart: map[string]time.Time{"plan": now.Add(-time.Minute), "build": now.Add(-50 * time.Second), "review": now.Add(-10 * time.Second)},
		PhaseEnd:   map[string]time.Time{"plan": now.Add(-50 * time.Second), "build": now.Add(-10 * time.Second), "review": now, "done": now}}
	marks := ansi.Strip(phaseMarks(wf))
	if marks != "✓ ✓ ■ ○ ○ ○  Stopped in Review" {
		t.Fatalf("marks: %q", marks)
	}
	if d := ansi.Strip(phaseDivider("stopped · review · 2 agents stopped", 80)); !strings.HasPrefix(d, "── ■ Workflow stopped in Review ── 2 agents stopped ─") || lipgloss.Width(d) > 80 {
		t.Fatalf("divider: %q", d)
	}
	srv := fakeServer()
	defer srv.Close()
	a := agent.New(agent.Config{
		Root: t.TempDir(), Main: agent.Model{Provider: "fake", Client: provider.New(srv.URL, ""), Info: provider.ModelInfo{ID: "m", Context: 100000}},
		Mode: permission.Full, Headless: true, TmpDir: t.TempDir(), MemDir: t.TempDir(),
	}, NewBridge())
	a.State().Workflow = wf
	m := newModel(Options{Agent: a, Root: t.TempDir(), Settings: &config.Settings{}})
	m.work = &workView{}
	for _, w := range []int{100, 60} {
		out := ansi.Strip(strings.Join(m.workflowDetail(w), "\n"))
		for _, want := range []string{"■ Add pin", "Stopped in Review · the user asked", "stopped", "main · stopped here"} {
			if !strings.Contains(out, want) {
				t.Fatalf("width %d: missing %q:\n%s", w, want, out)
			}
		}
		if strings.Contains(out, "working on it") {
			t.Fatalf("width %d: a stopped workflow is not working:\n%s", w, out)
		}
		for _, l := range strings.Split(out, "\n") {
			if (strings.HasPrefix(l, "Review") || strings.HasPrefix(l, "Done")) && strings.Contains(l, "✓") {
				t.Fatalf("width %d: phases after the stop are not done: %q", w, l)
			}
		}
		for i, l := range strings.Split(out, "\n") {
			if lipgloss.Width(l) > w {
				t.Fatalf("width %d: line %d too wide: %q", w, i, l)
			}
		}
	}
}

// A plan review's findings are work to do, not a failure: no red cross.
func TestPlanReviewResultIsNotDrawnAsAFailure(t *testing.T) {
	out := ansi.Strip(renderToolEnd(agent.Event{Tool: "approve_plan", Summary: ".kyro/plans/x.md", Display: "plan review round 1 · 3 findings", IsError: true}, 100, false))
	if strings.Contains(out, "✗") || !strings.Contains(out, "? Approve") {
		t.Fatalf("findings: %q", out)
	}
	out = ansi.Strip(renderToolEnd(agent.Event{Tool: "run_shell_command", Summary: "false", Display: "exit 1", IsError: true}, 100, false))
	if !strings.Contains(out, "✗") {
		t.Fatalf("a failed command still shows as failed: %q", out)
	}
}
