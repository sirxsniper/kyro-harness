package ui

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sirxsniper/kyro-harness/desktop/internal/api"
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
