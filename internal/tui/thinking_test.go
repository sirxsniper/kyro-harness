package tui

import (
	"strings"
	"testing"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/provider"
)

func thinkingModel(t *testing.T) *model {
	c := provider.New("http://127.0.0.1:1", "")
	a := agent.New(agent.Config{Root: t.TempDir(), Main: agent.Model{Client: c, Info: provider.ModelInfo{ID: "m", Context: 262144}}}, NewBridge())
	m := newModel(Options{Agent: a, Root: t.TempDir(), Settings: &config.Settings{}})
	m.Update(teaSize(100, 30))
	return m
}

func think(m *model, text string, took time.Duration) {
	m.running, m.thinking = true, true
	m.reasonFeed(text)
	m.reason.start = time.Now().Add(-took)
}

func TestHidingThinkingHidesThoughtsAlreadyPrinted(t *testing.T) {
	m := thinkingModel(t)
	think(m, "first thought line\n", 13*time.Second)
	if m.reasonToggle() != nil || !m.reason.open {
		t.Fatal("ctrl+t while thinking shows it live; nothing printed yet to redraw")
	}
	if !strings.Contains(m.reasonLive(m.width), "first thought line") {
		t.Fatal("shown live")
	}
	m.reasonDone() // a tool call starts
	if out := screenText(m); !strings.Contains(out, "first thought line") || !strings.Contains(out, "Thought for 13s · ctrl+t to hide") {
		t.Fatalf("a thought that ends while shown is printed in full:\n%s", out)
	}
	think(m, "second thought line\n", 12*time.Second)
	if !strings.Contains(m.reasonLive(m.width), "second thought line") {
		t.Fatal("the next thought is shown live too")
	}
	if cmd := m.reasonToggle(); cmd == nil || m.reason.open {
		t.Fatal("hiding redraws the screen")
	}
	if m.reasonLive(m.width) != "" {
		t.Fatal("the live thought is hidden")
	}
	out := screenText(m)
	if strings.Contains(out, "first thought line") || !strings.Contains(out, "Thought for 13s · ctrl+t to read it") {
		t.Fatalf("the printed thought folds to one line:\n%s", out)
	}
	m.reasonDone()
	m.thinking = false
	if out := screenText(m); strings.Contains(out, "second thought line") || !strings.Contains(out, "Thought for 12s · ctrl+t to read it") {
		t.Fatalf("a thought that ends hidden is one line:\n%s", out)
	}
	if cmd := m.reasonToggle(); cmd == nil || !m.reason.open {
		t.Fatal("after the turn, ctrl+t shows every thought where it is")
	}
	if out := screenText(m); !strings.Contains(out, "first thought line") || !strings.Contains(out, "second thought line") || strings.Count(out, "first thought line") != 1 {
		t.Fatalf("both thoughts in full, once each:\n%s", out)
	}
}

func TestAMomentsThoughtShowsOnlyWhenThinkingIsShown(t *testing.T) {
	m := thinkingModel(t)
	think(m, "quick\n", 200*time.Millisecond)
	before := len(m.printed)
	m.reasonDone()
	m.thinking = false
	if len(m.printed) != before+1 || strings.Contains(screenText(m), "quick") || strings.Contains(screenText(m), "Thought for") {
		t.Fatal("kept, but no line while hidden")
	}
	m.reasonToggle()
	if !strings.Contains(screenText(m), "quick") {
		t.Fatal("shown with the rest")
	}
}

func TestCtrlTBeforeAnyThought(t *testing.T) {
	m := thinkingModel(t)
	m.reasonToggle()
	if m.reason.open || !strings.Contains(screenText(m), "No reasoning to show yet.") {
		t.Fatal("nothing to show says so")
	}
}
