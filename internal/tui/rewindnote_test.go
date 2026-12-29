package tui

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/provider"
)

// noteServer answers turns with "Done." and a note request with note;
// with block, the note request waits until its client goes away.
func noteServer(note string, block bool) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Messages []provider.Message `json:"messages"`
		}
		json.NewDecoder(r.Body).Decode(&body)
		reply := "Done."
		if strings.Contains(fmt.Sprint(body.Messages[len(body.Messages)-1].Content), "short note for yourself") {
			if block {
				select {
				case <-r.Context().Done():
				case <-time.After(10 * time.Second): // never left hanging
				}
				return
			}
			reply = note
		}
		b, _ := json.Marshal(reply)
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":%s}}]}\n\ndata: [DONE]\n\n", b)
	}))
}

func noteModel(t *testing.T, url string) (*model, *agent.Agent) {
	a := agent.New(agent.Config{
		Root: t.TempDir(), Main: agent.Model{Provider: "fake", Client: provider.New(url, ""), Info: provider.ModelInfo{ID: "m", Context: 100000}},
		Mode: permission.Full, Headless: true, TmpDir: t.TempDir(), MemDir: t.TempDir(),
	}, NewBridge())
	m := newModel(Options{Agent: a, Root: t.TempDir(), Settings: &config.Settings{}})
	m.width = 80
	m.emit(static("header"))
	for _, s := range []string{"first", "second", "third"} {
		m.markTurn()
		m.emit(func(w int) string { return renderUser(s, w) })
		if err := a.Run(context.Background(), s); err != nil {
			t.Fatal(err)
		}
		m.emit(static("reply to " + s))
	}
	return m, a
}

// pickNote opens the rewind's choices for the second message and picks
// the one that keeps a note, as the keys do.
func pickNote(t *testing.T, m *model) func() []any {
	m.rewindChoose(1)
	if m.pick == nil {
		t.Fatal("no choices")
	}
	var labels []string
	for i, it := range m.pick.items {
		labels = append(labels, it.Label)
		if it.Label != "Conversation, keeping a note" {
			continue
		}
		m.pick.sel = i
		_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
		if !m.running || m.noting == nil || m.pick != nil {
			t.Fatal("the note is written first, as work Esc can stop")
		}
		return func() []any {
			var out []any
			for _, msg := range runAll(cmd) {
				out = append(out, msg)
			}
			return out
		}
	}
	t.Fatalf("no choice to keep a note: %q", labels)
	return nil
}

// The second step says when the message was sent and how far it goes back.
func TestRewindSaysWhenAndHowFar(t *testing.T) {
	srv := noteServer("", false)
	defer srv.Close()
	m, _ := noteModel(t, srv.URL)
	m.rewindChoose(1)
	if m.pick == nil || !strings.HasPrefix(m.pick.note, "Sent at ") || !strings.Contains(m.pick.note, "goes back 2 turns") {
		t.Fatalf("note: %+v", m.pick)
	}
	var labels []string
	for _, it := range m.pick.items {
		labels = append(labels, it.Label)
	}
	if strings.Join(labels, "|") != "Conversation, keeping a note|Conversation only" {
		t.Fatalf("choices without a snapshot: %q", labels)
	}
}

func TestRewindKeepingANote(t *testing.T) {
	srv := noteServer("Tried the cache fix. Learned the lock is taken twice. Failed: the cache fix.", false)
	defer srv.Close()
	m, a := noteModel(t, srv.URL)
	run := pickNote(t, m)
	// The bar says what is being written.
	m.onCompactProgress(&agent.CompactProgress{Phase: "writing", Tokens: 900, Summary: 40, Expected: 600})
	bar := ansi.Strip(m.compactBar(80))
	if !strings.Contains(bar, "Writing a note, then rewinding") || !strings.Contains(bar, "Writing the note") {
		t.Fatalf("bar: %q", bar)
	}
	// A message sent meanwhile waits, then goes into the input box after
	// the rewound one.
	typeIn(m, "and check the log")
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if len(m.queued) != 1 {
		t.Fatalf("queued: %q", m.queued)
	}
	var done *rewindNoteMsg
	for _, msg := range run() {
		if d, ok := msg.(rewindNoteMsg); ok {
			done = &d
		}
	}
	if done == nil {
		t.Fatal("the note never came back")
	}
	m.Update(*done)
	if m.running || m.noting != nil || m.compact != nil {
		t.Fatal("the work ends with the rewind")
	}
	msgs := a.Messages()
	last, _ := msgs[len(msgs)-1].Content.(string)
	if len(a.Turns()) != 1 || !strings.Contains(last, "Learned the lock is taken twice") {
		t.Fatalf("rewound with the note: %d turns, last %q", len(a.Turns()), last)
	}
	got := strings.Join(printedText(m), "\n")
	if strings.Contains(got, "reply to second") || !strings.Contains(got, "note kept for Kyro") || !strings.Contains(got, "a note of what was tried is kept") {
		t.Fatalf("screen: %q", got)
	}
	if m.ta.Value() != "second\n\nand check the log" || !strings.Contains(got, "What you wrote meanwhile") {
		t.Fatalf("input box: %q", m.ta.Value())
	}
}

// Esc while the note is written rewinds at once, without it; the call's
// late end changes nothing.
func TestRewindNoteEscRewindsWithoutIt(t *testing.T) {
	srv := noteServer("", true)
	defer srv.Close()
	m, a := noteModel(t, srv.URL)
	run := pickNote(t, m)
	late := make(chan []any, 1)
	go func() { late <- run() }()
	time.Sleep(50 * time.Millisecond)
	pressEsc(m)
	if m.running || m.noting != nil {
		t.Fatal("Esc ends the work at once")
	}
	msgs := a.Messages()
	last, _ := msgs[len(msgs)-1].Content.(string)
	if len(a.Turns()) != 1 || !strings.HasPrefix(last, "[Kyro] The user went back to this point") {
		t.Fatalf("rewound without the note: %d turns, last %q", len(a.Turns()), last)
	}
	if got := strings.Join(printedText(m), "\n"); !strings.Contains(strings.Join(strings.Fields(got), " "), "none was kept") {
		t.Fatalf("screen: %q", got)
	}
	select {
	case out := <-late:
		for _, msg := range out {
			if d, ok := msg.(rewindNoteMsg); ok {
				m.Update(d)
			}
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the stopped call did not end")
	}
	if len(a.Messages()) != len(msgs) || m.ta.Value() != "second" {
		t.Fatal("the stopped call's end changes nothing")
	}
}

// A note that cannot be written still rewinds, and says why.
func TestRewindNoteFailsStillRewinds(t *testing.T) {
	srv := noteServer(" ", false) // an empty note
	defer srv.Close()
	m, a := noteModel(t, srv.URL)
	run := pickNote(t, m)
	for _, msg := range run() {
		if d, ok := msg.(rewindNoteMsg); ok {
			m.Update(d)
		}
	}
	if m.running || len(a.Turns()) != 1 {
		t.Fatalf("running %v, turns %d", m.running, len(a.Turns()))
	}
	if got := strings.Join(strings.Fields(strings.Join(printedText(m), " ")), " "); !strings.Contains(got, "No note was kept: the note came back empty.") {
		t.Fatalf("screen: %q", got)
	}
}

// noteDone runs the note's call and hands its end to the model.
func noteDone(t *testing.T, m *model, run func() []any) {
	t.Helper()
	for _, msg := range run() {
		if d, ok := msg.(rewindNoteMsg); ok {
			m.Update(d)
			return
		}
	}
	t.Fatal("the note never came back")
}

// Text typed while the note is written, and not sent, stays: it goes into
// the input box after the rewound message and what was sent meanwhile.
func TestRewindNoteKeepsWhatIsTyped(t *testing.T) {
	srv := noteServer("Tried the cache fix. Failed: the cache fix.", false)
	defer srv.Close()
	m, a := noteModel(t, srv.URL)
	run := pickNote(t, m)
	typeIn(m, "and check the log")
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	typeIn(m, "my unsent draft")
	noteDone(t, m, run)
	if len(a.Turns()) != 1 {
		t.Fatalf("turns: %d", len(a.Turns()))
	}
	if got := m.ta.Value(); got != "second\n\nand check the log\n\nmy unsent draft" {
		t.Fatalf("input box: %q", got)
	}
}

// The same when Esc stops the note: the rewind happens at once and the
// text typed meanwhile is kept; the call's late end changes nothing.
func TestRewindNoteEscKeepsWhatIsTyped(t *testing.T) {
	srv := noteServer("", true)
	defer srv.Close()
	m, a := noteModel(t, srv.URL)
	run := pickNote(t, m)
	late := make(chan []any, 1)
	go func() { late <- run() }()
	typeIn(m, "my unsent draft")
	pressEsc(m)
	if m.running || len(a.Turns()) != 1 {
		t.Fatalf("running %v, turns %d", m.running, len(a.Turns()))
	}
	if got := m.ta.Value(); got != "second\n\nmy unsent draft" {
		t.Fatalf("input box after Esc: %q", got)
	}
	select {
	case out := <-late:
		for _, msg := range out {
			if d, ok := msg.(rewindNoteMsg); ok {
				m.Update(d)
			}
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the stopped call did not end")
	}
	if got := m.ta.Value(); got != "second\n\nmy unsent draft" {
		t.Fatalf("input box after the late end: %q", got)
	}
}

// A message shown from the history while the note is written stays in the
// history; the draft put aside for it is what comes back.
func TestRewindNoteKeepsTheDraftBehindTheHistory(t *testing.T) {
	srv := noteServer("Tried the cache fix.", false)
	defer srv.Close()
	m, _ := noteModel(t, srv.URL)
	m.history = []string{"an older message"}
	run := pickNote(t, m)
	typeIn(m, "my unsent draft")
	m.Update(tea.KeyMsg{Type: tea.KeyUp})
	if m.ta.Value() != "an older message" {
		t.Fatalf("Up shows the history: %q", m.ta.Value())
	}
	noteDone(t, m, run)
	if got := m.ta.Value(); got != "second\n\nmy unsent draft" || m.draft != "" || m.histIdx != -1 {
		t.Fatalf("input box: %q, draft %q, history at %d", got, m.draft, m.histIdx)
	}
	if len(m.history) != 1 || m.history[0] != "an older message" {
		t.Fatalf("history: %q", m.history)
	}
}

// A page's Rewind to here and Fork from here choose the message pressed by
// its turn, not by its words: /rewind's and /fork's options say each
// message's turn (counted from 1, as a user message's own turn says it),
// so an older "fix it" is told from a newer one, and from "fix it again"
// (kd-014 review: the dialog took the newest option whose words began the
// same).
func TestRewindAndForkOptionsSayTheirTurn(t *testing.T) {
	srv := noteServer("", false)
	defer srv.Close()
	a := agent.New(agent.Config{
		Root: t.TempDir(), Main: agent.Model{Provider: "fake", Client: provider.New(srv.URL, ""), Info: provider.ModelInfo{ID: "m", Context: 100000}},
		Mode: permission.Full, Headless: true, TmpDir: t.TempDir(), MemDir: t.TempDir(),
	}, NewBridge())
	m := newModel(Options{Agent: a, Root: t.TempDir(), Settings: &config.Settings{}})
	m.width = 80
	for _, s := range []string{"fix it", "fix it again", "fix it"} {
		m.markTurn()
		if err := a.Run(context.Background(), s); err != nil {
			t.Fatal(err)
		}
	}
	turnsOf := func() []string {
		var out []string
		for _, o := range m.rcPicker(m.pick)["options"].([]any) {
			one := o.(map[string]any)
			out = append(out, fmt.Sprintf("%v=%v", one["label"], one["turn"]))
		}
		return out
	}
	m.cmdRewind()
	if got := strings.Join(turnsOf(), "|"); got != "fix it=3|fix it again=2|fix it=1" {
		t.Fatalf("/rewind's options: %s", got)
	}
	m.pick = nil
	m.cmdFork()
	if got := strings.Join(turnsOf(), "|"); got != "All of it=<nil>|Before fix it=3|Before fix it again=2|Before fix it=1" {
		t.Fatalf("/fork's options: %s", got)
	}
	// Any other picker says no turn.
	m.pick = &picker{title: "x", items: []pickItem{{Label: "a", Value: 0}}}
	if got := strings.Join(turnsOf(), "|"); got != "a=<nil>" {
		t.Fatalf("another picker: %s", got)
	}
	// The next user message's own turn follows the last option's.
	f := m.rcUserFields("next", "", false, false)
	m.rcUserAdd(f)
	if f["turn"] != 4 {
		t.Fatalf("the next message's turn: %v", f["turn"])
	}
}
