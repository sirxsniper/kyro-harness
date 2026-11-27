package tui

import (
	"context"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/provider"
)

// answeringModel is a model whose agent gets an answer for every turn from
// a local test server.
func answeringModel(t *testing.T) (*model, *agent.Agent) {
	srv := fakeServer()
	t.Cleanup(srv.Close)
	a := agent.New(agent.Config{
		Root: t.TempDir(), Main: agent.Model{Provider: "fake", Client: provider.New(srv.URL, ""), Info: provider.ModelInfo{ID: "m", Context: 100000}},
		Mode: permission.Full, Headless: true, TmpDir: t.TempDir(), MemDir: t.TempDir(),
	}, NewBridge())
	m := newModel(Options{Agent: a, Root: t.TempDir(), Settings: &config.Settings{}, NewSession: func() error { return nil }})
	m.Update(teaSize(120, 40))
	return m, a
}

// sendWithPaste sends "explain " and a pasted rule with a tab, lets the turn
// run to its end, and returns what the box held.
func sendWithPaste(t *testing.T, m *model, a *agent.Agent) string {
	typeIn(m, "explain ")
	m.Update(pasted("build:\n\tgo build ./...\n"))
	box := m.ta.Value()
	m.Update(press1(tea.KeyEnter))
	if err := a.RunInput(context.Background(), m.sentInput); err != nil {
		t.Fatal(err)
	}
	m.endRun()
	return box
}

// Rewinding to before a message puts it back as the box held it, the paste a
// token, so Enter sends it again with its tab.
func TestRewoundMessageKeepsItsPaste(t *testing.T) {
	m, a := answeringModel(t)
	box := sendWithPaste(t, m, a)
	if !strings.Contains(a.Turns()[0].Text, "\tgo build") {
		t.Fatalf("the turn holds %q", a.Turns()[0].Text)
	}
	m.doRewind(0, a.Turns()[0].Text, false, true)
	if v := m.ta.Value(); v != box {
		t.Fatalf("back in the box as %q, want %q", v, box)
	}
	m.Update(press1(tea.KeyEnter))
	if m.sentInput.Text != "explain build:\n\tgo build ./...\n" {
		t.Fatalf("sent again as %q", m.sentInput.Text)
	}
}

// A message from an earlier session that holds tabs and many lines comes
// back from a rewind as one token, and goes again exactly.
func TestRewoundEarlierMessageIsOneToken(t *testing.T) {
	m, a := answeringModel(t)
	text := "explain\n" + strings.Repeat("\tat load (store.py:1)\n", 3000)
	if err := a.Run(context.Background(), text); err != nil {
		t.Fatal(err)
	}
	m.doRewind(0, a.Turns()[0].Text, false, true)
	if v := m.ta.Value(); !pasteTokenRe.MatchString(v) || m.ta.Height() != 1 {
		t.Fatalf("back in the box as %.80q, %d rows", v, m.ta.Height())
	}
	m.Update(press1(tea.KeyEnter))
	if m.sentInput.Text != text {
		t.Fatalf("sent %d bytes, want %d", len(m.sentInput.Text), len(text))
	}
}

// Forking from before a message puts it in the box the same way.
func TestForkedMessageKeepsItsPaste(t *testing.T) {
	m, a := answeringModel(t)
	box := sendWithPaste(t, m, a)
	m.doFork(0)
	if v := m.ta.Value(); v != box {
		t.Fatalf("in the box as %q, want %q", v, box)
	}
	m.Update(press1(tea.KeyEnter))
	if m.sentInput.Text != "explain build:\n\tgo build ./...\n" {
		t.Fatalf("sent again as %q", m.sentInput.Text)
	}
}
