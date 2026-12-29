package ui

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sirxsniper/kyro-harness/desktop/internal/api"
	"github.com/sirxsniper/kyro-harness/internal/desktop/home"
)

// TestMain lets this test program stand in for a session core
// (KD_UI_FAKE_CORE=1): it says hello, waits for the window's quit (or its
// input closing), then, as a real core does while it stops its jobs, sends
// its last frames a moment later and ends.
func TestMain(m *testing.M) {
	if os.Getenv("KD_UI_FAKE_CORE") == "1" {
		fakeCore()
		return
	}
	os.Exit(m.Run())
}

func fakeCore() {
	fmt.Println(`{"t":"hello","v":1}`)
	fmt.Println(`{"t":"events","events":[{"type":"state","status":{"state":"idle","title":"serve it"}}]}`)
	in := bufio.NewScanner(os.Stdin)
	for in.Scan() {
		if strings.Contains(in.Text(), `"quit"`) {
			break
		}
	}
	time.Sleep(400 * time.Millisecond) // stopping its background job
	fmt.Println(`{"t":"events","events":[{"type":"state","status":{"state":"idle","title":"serve it"}}]}`)
	fmt.Println(`{"t":"bye"}`)
	os.Exit(0)
}

// A session closed from the window ends with why "closed", and its last
// frames and its end come after CloseSession returned: the frontend gets
// them for a session it already took off its list (kd-014: the closed
// session came back as "New session · ended").
func TestClosedSessionEndsAsClosed(t *testing.T) {
	d := testDesktop(t, nil)
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	d.Paths.CoreExe = exe
	d.Paths.Env = append(os.Environ(), "KD_UI_FAKE_CORE=1")
	var mu sync.Mutex
	var seen []string // in order: "session <what> <why>", "frame <t>", "returned"
	ended := make(chan api.SessionEvent, 1)
	d.emitHook = func(name string, data any) {
		mu.Lock()
		defer mu.Unlock()
		switch e := data.(type) {
		case api.SessionEvent:
			seen = append(seen, "session "+e.What+" "+e.Info.Why)
			if e.What == "ended" {
				ended <- e
			}
		case api.FrameEvent:
			var f struct {
				T string `json:"t"`
			}
			json.Unmarshal(e.Frame, &f)
			seen = append(seen, "frame "+f.T)
		}
	}
	project := t.TempDir()
	info, err := d.start(project, project, []string{"-C", project}, "", "")
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(15 * time.Second)
	for {
		if s, err := d.live(info.ID); err == nil {
			d.mu.Lock()
			ready := s.info.State == "ready" && s.state == "idle"
			d.mu.Unlock()
			if ready {
				break
			}
		}
		if time.Now().After(deadline) {
			t.Fatal("the fake core did not get ready")
		}
		time.Sleep(20 * time.Millisecond)
	}
	r, err := d.CloseSession(info.ID, false)
	if err != nil || !r.Closed {
		t.Fatalf("close = %+v, %v", r, err)
	}
	mu.Lock()
	seen = append(seen, "returned")
	mu.Unlock()
	var e api.SessionEvent
	select {
	case e = <-ended:
	case <-time.After(15 * time.Second):
		t.Fatal("the closed session did not end")
	}
	if e.Info.Why != "closed" || e.Info.State != "ended" {
		t.Fatalf("ended with why %q state %q, want closed", e.Info.Why, e.Info.State)
	}
	mu.Lock()
	order := strings.Join(seen, " | ")
	mu.Unlock()
	// The window's frontend must drop what comes after its close returns.
	after := order[strings.Index(order, "returned"):]
	if !strings.Contains(after, "frame bye") || !strings.Contains(after, "session ended closed") {
		t.Fatalf("the last frames and the end came before the close returned: %s", order)
	}
	if list, _ := d.Sessions(); len(list) != 0 {
		t.Fatalf("still running: %+v", list)
	}
	// Closing it again is no error: it is closed.
	if r, err := d.CloseSession(info.ID, true); err != nil || !r.Closed {
		t.Fatalf("closed again = %+v, %v", r, err)
	}
}

// "Open it again" on a session that ended before its first message names
// a conversation with no turn, which --resume cannot find (the core ended
// with exit status 1 and the window added one more ended row): it starts a
// new conversation in its folder; one with a turn is resumed as before.
func TestOpenAgainANewConversationWithNoTurn(t *testing.T) {
	d := testDesktop(t, nil)
	folder := t.TempDir()
	fakeLogs(t, d, folder, "2026-12-29T13-38-23-empty", "2026-12-29T12-45-06")
	dir := home.SessionsDir(d.Paths.Home, folder)
	open := func(conv string) (string, string) {
		args, c := d.openArgs(folder, api.OpenSessionRequest{Folder: folder, Conversation: conv})
		return strings.Join(args, " "), c
	}
	empty := filepath.Join(dir, "2026-12-29T13-38-23-empty.jsonl")
	if got, c := open(empty); got != "-C "+folder || c != "" {
		t.Fatalf("a conversation with no turn: %s (%q)", got, c)
	}
	full := filepath.Join(dir, "2026-12-29T12-45-06.jsonl")
	if got, c := open(full); got != "-C "+folder+" --resume=2026-12-29T12-45-06" || c != full {
		t.Fatalf("a conversation with a turn: %s (%q)", got, c)
	}
	if got, _ := open(filepath.Join(dir, "2026-12-29T09-00-00.jsonl")); got != "-C "+folder {
		t.Fatalf("a conversation that is gone: %s", got)
	}
	if got, _ := open("continue"); got != "-C "+folder+" -c" {
		t.Fatalf("continue: %s", got)
	}
	if got, _ := open("2026-12-29T12-45-06"); got != "-C "+folder+" --resume=2026-12-29T12-45-06" {
		t.Fatalf("an id: %s", got)
	}
}

// kd-014: the owner's desktop.log said "import: 5 copied, 1 problems" and
// nothing more, so it could not be told whether the import failed (it
// had not: the one line was to sign in to his Kyro server again). The log
// names each problem.
func TestImportLogNamesItsProblems(t *testing.T) {
	advice := "kyro: sign in to it again in Kyro Desktop (Settings › Servers). A Kyro sign-in belongs to one app: a shared copy would sign Kyro Code out."
	d := testDesktop(t, func(req map[string]any, out any) error {
		if req["op"] == "import" {
			*(out.(*api.ImportResult)) = api.ImportResult{Copied: []string{"a", "b", "c", "d", "e"}, Problems: []string{advice}}
		}
		return nil
	})
	if _, err := d.Import(api.ImportChoice{}); err != nil {
		t.Fatal(err)
	}
	d.log.close()
	b, _ := os.ReadFile(filepath.Join(d.Paths.Logs, "desktop.log"))
	if !strings.Contains(string(b), "INFO import: 5 copied, 1 problem: "+advice) {
		t.Fatalf("desktop.log: %s", b)
	}
	// a problem with line breaks stays on its log line (kd-014 review nit)
	if got := shortLines([]string{"skills: x could not be read:\n  open x: denied\r\n"}, 200); len(got) != 1 || got[0] != "skills: x could not be read: open x: denied" {
		t.Fatalf("one line: %q", got)
	}
}

// On start, Reopen asks for "continue": the conversation the user left
// there, not -c's newest-started one (kd-014 review: an older conversation
// opened again and left was not the one the next start went on with).
func TestContinueGoesOnWithTheConversationLeft(t *testing.T) {
	d := testDesktop(t, nil)
	folder := t.TempDir()
	if _, err := d.AddProject(folder); err != nil {
		t.Fatal(err)
	}
	fakeLogs(t, d, folder, "2026-12-29T09-00-00", "2026-12-29T12-45-06", "2026-12-29T13-38-23-empty")
	dir := home.SessionsDir(d.Paths.Home, folder)
	older := filepath.Join(dir, "2026-12-29T09-00-00.jsonl")
	open := func() string {
		args, _ := d.openArgs(folder, api.OpenSessionRequest{Folder: folder, Conversation: "continue"})
		return strings.Join(args, " ")
	}
	if got := open(); got != "-C "+folder+" -c" {
		t.Fatalf("nothing left yet: %s", got)
	}
	looked := func(conv, in string) {
		d.noteLeft(&session{info: api.SessionInfo{ID: "s9", Folder: in, Conversation: conv}, project: folder})
	}
	looked(older, folder)
	if got := open(); got != "-C "+folder+" --resume=2026-12-29T09-00-00" {
		t.Fatalf("the older conversation left: %s", got)
	}
	// kept in projects.json, for the next start
	if got := loadProjects(d.Paths.Own); len(got.list) != 1 || got.list[0].Left != older {
		t.Fatalf("projects.json: %+v", got.list)
	}
	// open in a session here: -c, as before (the same conversation is never opened twice)
	d.mu.Lock()
	d.sessions["s1"] = &session{info: api.SessionInfo{ID: "s1", Folder: folder, Conversation: older, State: "ready"}, project: folder}
	d.mu.Unlock()
	if got := open(); got != "-C "+folder+" -c" {
		t.Fatalf("left, but open in a session: %s", got)
	}
	d.mu.Lock()
	delete(d.sessions, "s1")
	d.mu.Unlock()
	// a worktree's session keeps the one left in its project
	looked(filepath.Join(t.TempDir(), "x.jsonl"), filepath.Join(folder, ".kyro", "worktrees", "a"))
	if got := open(); got != "-C "+folder+" --resume=2026-12-29T09-00-00" {
		t.Fatalf("after a worktree's session: %s", got)
	}
	// one with no turn yet, or one gone: -c
	looked(filepath.Join(dir, "2026-12-29T13-38-23-empty.jsonl"), folder)
	if got := open(); got != "-C "+folder+" -c" {
		t.Fatalf("left a conversation with no turn: %s", got)
	}
	looked(filepath.Join(dir, "2026-12-29T08-00-00.jsonl"), folder)
	if got := open(); got != "-C "+folder+" -c" {
		t.Fatalf("left a conversation that is gone: %s", got)
	}
	// one of another folder's is never resumed here
	other := t.TempDir()
	fakeLogs(t, d, other, "2026-12-29T07-00-00")
	looked(filepath.Join(home.SessionsDir(d.Paths.Home, other), "2026-12-29T07-00-00.jsonl"), folder)
	if got := open(); got != "-C "+folder+" -c" {
		t.Fatalf("left another folder's conversation: %s", got)
	}
}
