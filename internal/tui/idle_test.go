package tui

import (
	"strings"
	"testing"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/product"
	"github.com/sirxsniper/kyro-harness/internal/provider"
)

func TestIdleCompactWaitsForQuiet(t *testing.T) {
	c := provider.New("http://127.0.0.1:1", "")
	a := agent.New(agent.Config{Root: t.TempDir(), Main: agent.Model{Client: c, Info: provider.ModelInfo{ID: "m", Context: 262144}}}, NewBridge())
	big := strings.Repeat("word ", 30000)
	a.LoadMessages([]provider.Message{{Role: "user", Content: "start"}, {Role: "assistant", Content: big}, {Role: "user", Content: "next"}, {Role: "assistant", Content: big}})
	m := newModel(Options{Agent: a, Root: t.TempDir(), Settings: &config.Settings{}})
	m.Update(teaSize(100, 30))
	if m.idleGen == 0 {
		t.Fatal("the wait starts with the screen")
	}
	if cmd := m.idleCheck(idleCheckMsg{gen: m.idleGen - 1}); cmd != nil {
		t.Fatal("a wait that is no longer current does nothing")
	}
	m.lastActive = time.Now().Add(-time.Minute)
	if cmd := m.idleCheck(idleCheckMsg{gen: m.idleGen}); cmd == nil || m.idleCompact {
		t.Fatal("something happened a minute ago: wait for the rest")
	}
	m.lastActive = time.Now().Add(-11 * time.Minute)
	m.ta.SetValue("half a message")
	if cmd := m.idleCheck(idleCheckMsg{gen: m.idleGen}); cmd == nil || m.idleCompact {
		t.Fatal("text in the input box: wait again")
	}
	m.ta.Reset()
	if cmd := m.idleCheck(idleCheckMsg{gen: m.idleGen}); cmd == nil || !m.idleCompact || !m.running || m.cancel == nil {
		t.Fatal("quiet and large: it compacts, as a run Esc can stop")
	}
	m.endRun()
	ten := 10
	m.o.Settings.IdleCompactMinutes, m.o.Settings.IdleCompactPercent = &ten, 50
	m.lastActive = time.Now().Add(-11 * time.Minute)
	if cmd := m.idleCheck(idleCheckMsg{gen: m.idleGen}); cmd != nil || m.idleCompact {
		t.Fatal("under the share set: nothing until the next turn")
	}
	zero := 0
	m.o.Settings.IdleCompactMinutes = &zero
	if m.armIdle() != nil {
		t.Fatal("0 minutes is off")
	}
}

func TestIdleCompactSettings(t *testing.T) {
	s := &config.Settings{}
	if mins, pct := s.IdleCompact(); mins != 10 || pct != 15 {
		t.Fatalf("defaults: %d min, %d%%", mins, pct)
	}
	if idleCompactText(s) != "after 10 min, above 15%" {
		t.Fatal(idleCompactText(s))
	}
	// Kyro Desktop's boards say it "from 15%" (it compacts at 15% too)
	product.Set(product.KyroDesktop)
	desk := idleCompactText(s)
	product.Set(product.KyroCode)
	if desk != "after 10 min, from 15%" {
		t.Fatal(desk)
	}
	zero := 0
	s.IdleCompactMinutes = &zero
	if idleCompactText(s) != "off" {
		t.Fatal(idleCompactText(s))
	}
}
