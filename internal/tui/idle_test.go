package tui

import (
	"errors"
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

// kd-014: ten minutes after the owner's last turn, with nobody there, the
// compaction Kyro starts by itself found velo not loaded (his console
// loads models only when he says so): nothing was sent, yet the window got
// a red error line and a failure alert for work nobody asked for. It waits
// again, quietly; a compaction asked for (/compact) still says why it
// failed.
func TestIdleCompactWithTheModelNotLoadedWaitsQuietly(t *testing.T) {
	m, got := alertModel(t, "")
	for _, err := range []error{&provider.NotLoadedError{Model: "velo"}, &provider.ConnError{URL: "https://kyro.example/v1", Err: errors.New("connection refused")}} {
		m.printed = nil
		m.lastAlertText = ""
		m.workStart = time.Now().Add(-11 * time.Minute)
		m.lastInput = m.workStart
		m.running, m.compacting, m.idleCompact = true, true, true
		m.turnID++
		gen := m.idleGen
		m.Update(turnDoneMsg{id: m.turnID, err: err})
		if out := printed(m); strings.Contains(out, "not loaded") || strings.Contains(out, "refused") || strings.Contains(out, "does not answer") {
			t.Errorf("%v: said %q", err, out)
		}
		if m.lastAlertText != "" || len(*got) != 0 {
			t.Errorf("%v: called you: %q %v", err, m.lastAlertText, *got)
		}
		if m.idleGen == gen || m.running || m.idleCompact {
			t.Errorf("%v: does not wait again (gen %d -> %d, running %v)", err, gen, m.idleGen, m.running)
		}
	}
	m.printed = nil
	m.running, m.compacting, m.idleCompact = true, true, false
	m.turnID++
	m.Update(turnDoneMsg{id: m.turnID, err: &provider.NotLoadedError{Model: "velo"}})
	if out := printed(m); !strings.Contains(out, "velo is not loaded on the server") {
		t.Errorf("/compact: %q", out)
	}
}
