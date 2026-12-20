package tui

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/sirxsniper/kyro-harness/internal/bg"
	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/remote"
	"github.com/sirxsniper/kyro-harness/internal/remote/remotetest"
)

// ended waits up to 10 seconds for the session to end.
func (r *hlRun) ended() Ended {
	r.t.Helper()
	select {
	case end := <-r.done:
		return end
	case <-time.After(10 * time.Second):
		r.t.Fatalf("the session did not end\nsession.log:\n%s", r.sessionLog())
	}
	return Ended{}
}

func (r *hlRun) connected() {
	r.t.Helper()
	r.wait("connected", func() bool { e := r.entry(); return e.Remote != nil && e.Remote.State == remote.Connected })
}

// Signing out of the remote's own server, or removing it, from the page
// (through /settings) leaves nothing that could reach a session without a
// screen: it ends, after the bye, saying how to bring it back. Before, it
// ran on cut off for up to 24 hours.
func TestHeadlessCutOffFromThePage(t *testing.T) {
	for _, tc := range []struct {
		name string
		do   func(m *model) tea.Cmd
		why  string
	}{
		{"sign out", func(m *model) tea.Cmd { return m.signOut("kyro") }, "Signed out of kyro from the page: ended. kyro login, then kyro --rc in "},
		{"remove", func(m *model) tea.Cmd {
			p, _ := m.o.Settings.Provider("kyro")
			return m.removeServer(p)
		}, "Removed kyro from the page: ended. kyro login, then kyro --rc in "},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := startHeadless(t, permission.Ask, "")
			r.connected()
			r.b.send(funcMsg(tc.do))
			end := r.ended()
			if !strings.HasPrefix(end.Why, tc.why) || end.By != "signed_out" || end.Exit != 0 || !end.Bye {
				t.Fatalf("end: %+v", end)
			}
			if !strings.Contains(stripJSON(r.c.All()), `"type":"bye"`) {
				t.Fatal("no bye")
			}
			log := r.sessionLog()
			if !strings.Contains(log, "ended     "+tc.why) {
				t.Fatalf("session.log:\n%s", log)
			}
			if en, err := bg.ReadEnded(r.id); err != nil || en.By != "signed_out" {
				t.Fatalf("ended.json: %+v %v", en, err)
			}
		})
	}
}

// A console that refuses the session after it started (here a two-step
// sign-in required on the next connection) ends it with exit 1, and its log
// says why, not "saved".
func TestHeadlessRefusalExitsOne(t *testing.T) {
	r := startHeadless(t, permission.Ask, "")
	r.connected()
	r.c.RefuseNext(remotetest.Refusal{Status: 403, Code: "two_step_required", Message: "Turn on two-step sign-in first."})
	r.c.Drop()
	end := r.ended()
	if end.Exit != 1 || end.By != "refused" {
		t.Fatalf("end: %+v", end)
	}
	if en, err := bg.ReadEnded(r.id); err != nil || en.Exit != 1 || en.By != "refused" {
		t.Fatalf("ended.json: %+v %v", en, err)
	}
	log := r.sessionLog()
	if strings.Contains(log, "ended     saved") || !strings.Contains(log, "ended     "+end.Why) {
		t.Fatalf("session.log:\n%s", log)
	}
}

// A session stopped while the console cannot be reached says no bye went
// out (it said "said bye" before), and its lost connection is one line in
// its log however many tries it takes.
func TestHeadlessStopWhileNotConnected(t *testing.T) {
	r := startHeadless(t, permission.Ask, "")
	r.connected()
	r.c.Srv.Close()
	r.c.Drop()
	r.wait("not connected", func() bool { e := r.entry(); return e.Remote != nil && e.Remote.State == remote.Retrying })
	time.Sleep(3500 * time.Millisecond) // tries again after 1 and 2 seconds
	end := r.stopped("kyro stop (PID 9)")
	if end.Bye || end.By != "stop" {
		t.Fatalf("end: %+v", end)
	}
	log := r.sessionLog()
	if n := strings.Count(log, "not connected ("); n != 1 {
		t.Fatalf("%d lines for the lost connection:\n%s", n, log)
	}
	if !strings.Contains(log, "stop      not connected to the console, so no bye") || strings.Contains(log, "said bye") {
		t.Fatalf("session.log:\n%s", log)
	}
	if en, err := bg.ReadEnded(r.id); err != nil || en.Bye {
		t.Fatalf("ended.json: %+v %v", en, err)
	}
}

// The lost connection and its coming back: one line each, the second with
// how long it took and how many tries.
func TestHeadlessRetryLines(t *testing.T) {
	dir := t.TempDir()
	m := &model{hl: &headless{logged: map[string]bool{}, log: openSessionLog(dir, nil)}}
	m.hlStatus(remote.Status{State: remote.Connecting})
	m.hlStatus(remote.Status{State: remote.Connected, URL: "https://c/remote/x"})
	for i := 0; i < 50; i++ {
		m.hlStatus(remote.Status{State: remote.Retrying, Why: "connection refused"})
		m.hlStatus(remote.Status{State: remote.Connecting})
	}
	m.hlStatus(remote.Status{State: remote.Connected, URL: "https://c/remote/x"})
	m.hl.log.close()
	b, _ := os.ReadFile(filepath.Join(dir, "session.log"))
	got := string(b)
	lines := strings.Split(strings.TrimSpace(got), "\n")
	if len(lines) != 3 || !strings.Contains(lines[0], "connected: https://c/remote/x") ||
		!strings.Contains(lines[1], "not connected (connection refused); trying again until it is") ||
		!strings.Contains(lines[2], "connected again after 0s (50 tries): https://c/remote/x") {
		t.Fatalf("session.log:\n%s", got)
	}
}

// session.log moves aside to session.1.log past its size; where a reader
// keeps it in place (Windows, a reader that does not share deletion), the
// move is tried again a minute later, never by starting over in the same
// file.
func TestSessionLogMovesAside(t *testing.T) {
	was := logMax
	logMax = 400
	t.Cleanup(func() { logMax = was })
	dir := t.TempDir()
	l := openSessionLog(dir, nil)
	defer l.close()
	path := filepath.Join(dir, "session.log")
	for i := 0; i < 8; i++ {
		l.line("message", strings.Repeat("x", 60))
	}
	if _, err := os.Stat(filepath.Join(dir, "session.1.log")); err != nil {
		t.Fatal("not moved aside")
	}
	if fi, _ := os.Stat(path); fi.Size() > 400 {
		t.Fatalf("session.log is %d bytes", fi.Size())
	}
	if runtime.GOOS != "windows" {
		return
	}
	os.Remove(filepath.Join(dir, "session.1.log"))
	held, err := os.Open(path) // Go's own open shares no deletion: the move fails
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 8; i++ {
		l.line("message", strings.Repeat("y", 60))
	}
	if _, err := os.Stat(filepath.Join(dir, "session.1.log")); err == nil {
		t.Fatal("moved while held")
	}
	if l.size < 400 {
		t.Fatalf("the size started over while the file stayed: %d", l.size)
	}
	held.Close()
	l.line("message", "within the minute")
	if _, err := os.Stat(filepath.Join(dir, "session.1.log")); err == nil {
		t.Fatal("tried again within the minute")
	}
	l.triedMove = time.Now().Add(-2 * time.Minute)
	l.line("message", "a minute later")
	if _, err := os.Stat(filepath.Join(dir, "session.1.log")); err != nil {
		t.Fatal("not moved a minute later")
	}
}
