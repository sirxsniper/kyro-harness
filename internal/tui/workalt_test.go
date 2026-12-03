package tui

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"
)

// onAltScreen tells the model the renderer is on the alternate screen the
// work view was opened for, as the program does once the command that
// opened it has taken the renderer there.
func onAltScreen(m *model) {
	if m.work != nil {
		m.Update(workAltMsg{m.work})
	}
}

// On the classic screen the work view is drawn only once the renderer is
// on the alternate screen. The message that takes it there comes back
// behind whatever is waiting, a reply streaming in, and the renderer draws
// a frame meanwhile: that frame is the conversation's, so opening and
// closing the view leaves the window as it was, the conversation above
// the input box.
func TestWorkViewWaitsForTheAlternateScreen(t *testing.T) {
	lipgloss.SetColorProfile(termenv.TrueColor)
	t.Cleanup(func() { lipgloss.SetColorProfile(termenv.Ascii) })
	const w, h = 100, 30
	m := memoryModel(t)
	m.Update(teaSize(w, h))
	f, vt := inlineScreen(w, h, false)
	f.Draw(m.View())
	for i := 0; i < 60; i++ {
		if msg := m.emit(static(fmt.Sprintf("  conversation line %d", i)))(); msg != nil {
			f.Do(msg)
		}
		f.Draw(m.View())
	}
	before := vt.screen()
	if !strings.Contains(before[0], "conversation line") {
		t.Fatalf("setup: the conversation fills the window:\n%s", strings.Join(before, "\n"))
	}

	m.openWork()
	if m.workShown() || strings.Contains(m.View(), "esc back") {
		t.Fatal("the work view is drawn before the renderer is on the alternate screen")
	}
	f.Draw(m.View()) // the renderer's ticker, before the alternate screen
	f.Do(tea.EnterAltScreen())
	onAltScreen(m)
	if !m.workShown() {
		t.Fatal("the work view is not drawn on the alternate screen")
	}
	f.Draw(m.View())
	m.closeWork()
	f.Draw(m.View()) // the conversation, on the alternate screen still
	f.Do(tea.ExitAltScreen())
	f.Draw(m.View())
	after := vt.screen()
	for i := range before {
		if before[i] != after[i] {
			t.Fatalf("row %d changed across opening and closing the work view:\n  before: %q\n  after:  %q\n%s", i,
				strings.TrimRight(before[i], " "), strings.TrimRight(after[i], " "), strings.Join(after, "\n"))
		}
	}
}

// The message that lets the work view be drawn comes in one sequence with
// the move to the alternate screen, after it: the program carries out the
// move before the model reads the message.
func TestWorkViewOpensAfterTheAlternateScreen(t *testing.T) {
	m := memoryModel(t)
	leaves := cmdTree(t, m.openWork(), nil)
	var enter, onAlt *cmdLeaf
	for i := range leaves {
		switch l := &leaves[i]; {
		case l.msg == tea.EnterAltScreen():
			enter = l
		case reflect.TypeOf(l.msg) == reflect.TypeOf(workAltMsg{}):
			onAlt = l
		}
	}
	if enter == nil || onAlt == nil {
		t.Fatalf("opening the view moves to the alternate screen and says when it is there: %v", leaves)
	}
	if onAlt.msg.(workAltMsg).w != m.work {
		t.Fatal("the message names another view")
	}
	k := 0
	for k < len(enter.path) && k < len(onAlt.path) && enter.path[k] == onAlt.path[k] {
		k++
	}
	if k == len(enter.path) || k == len(onAlt.path) || !enter.path[k].seq || enter.path[k].i > onAlt.path[k].i {
		t.Fatalf("the message can come before the move to the alternate screen: %v then %v", enter.path, onAlt.path)
	}
}

// A view closed before its alternate screen came leaves it again (the move
// back may have been carried out before the move there); a view opened
// again meanwhile waits for its own.
func TestWorkViewClosedBeforeTheAlternateScreen(t *testing.T) {
	m := memoryModel(t)
	m.openWork()
	first := m.work
	m.closeWork()
	cmd := m.workOnAlt(first)
	var leftAlt bool
	for _, l := range cmdTree(t, cmd, nil) {
		leftAlt = leftAlt || l.msg == tea.ExitAltScreen()
	}
	if !leftAlt {
		t.Fatal("a view closed before its alternate screen came does not leave it")
	}
	m.openWork()
	if m.workOnAlt(first) != nil || m.workShown() {
		t.Fatal("the first view's message lets the second one be drawn")
	}
	onAltScreen(m)
	if !m.workShown() {
		t.Fatal("the second view is not drawn once its alternate screen comes")
	}
}

// cmdLeaf is a message a command gives, with the batches and sequences it
// came through: for each, whether it is a sequence and which of its
// commands gave the message.
type cmdLeaf struct {
	msg  tea.Msg
	path []cmdStep
}

type cmdStep struct {
	seq bool
	i   int
}

// cmdTree runs cmd and every command batched or sequenced in it, and gives
// the messages they produce with where each came from.
func cmdTree(t *testing.T, cmd tea.Cmd, path []cmdStep) []cmdLeaf {
	t.Helper()
	if cmd == nil {
		return nil
	}
	done := make(chan tea.Msg, 1)
	go func() { done <- cmd() }()
	var msg tea.Msg
	select {
	case msg = <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("a command did not return")
	}
	if rv := reflect.ValueOf(msg); rv.IsValid() && rv.Kind() == reflect.Slice && rv.Type().Elem() == reflect.TypeOf(tea.Cmd(nil)) {
		seq := fmt.Sprintf("%T", msg) == "tea.sequenceMsg"
		var out []cmdLeaf
		for i := 0; i < rv.Len(); i++ {
			sub := append(append([]cmdStep(nil), path...), cmdStep{seq, i})
			out = append(out, cmdTree(t, rv.Index(i).Interface().(tea.Cmd), sub)...)
		}
		return out
	}
	return []cmdLeaf{{msg, path}}
}
