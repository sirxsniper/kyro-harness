package agent

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/provider"
)

func TestSystemChangesBySection(t *testing.T) {
	cur := "You are Kyro.\nEnvironment: Linux, date Monday 2 November 2026.\n\n# Memory from earlier sessions\n[1] tabs\n\n# Skills\n- git\n"
	if got := systemChanges(cur, strings.Replace(cur, "Monday 2 November", "Tuesday 3 November", 1)); got != "" {
		t.Fatalf("a new date alone is said apart, got %q", got)
	}
	next := strings.Replace(cur, "[1] tabs", "[1] spaces", 1)
	next = strings.Replace(next, "# Skills\n- git\n", "", 1)
	got := systemChanges(cur, next)
	if !strings.Contains(got, "# Memory from earlier sessions\n[1] spaces") || strings.Contains(got, "You are Kyro") {
		t.Fatalf("only the changed part, whole: %q", got)
	}
	if !strings.Contains(got, "no longer apply: Skills") {
		t.Fatalf("a removed part is named: %q", got)
	}
}

// A change to the system prompt mid-conversation never changes the start of
// the requests (the server would read the whole conversation again): the
// model gets it as a note at its next step, and the new prompt takes over
// at the next compaction.
func TestSystemChangeMidConversationIsANote(t *testing.T) {
	var seen [][]provider.Message
	srv := fakeQwen(t, []string{"First answer.", "Second answer.", "Third answer."}, &seen)
	defer srv.Close()
	a, _ := newTestAgent(t, srv.URL, permission.Full, &recUI{}, true)
	first := "test system\n\n# Memory from earlier sessions\n[1] The user likes tabs.\n"
	a.UpdateProject(first, permission.Rules{}, nil) // before the conversation: replaced outright
	if err := a.Run(context.Background(), "hello"); err != nil {
		t.Fatal(err)
	}
	a.UpdateProject("test system\n\n# Memory from earlier sessions\n[1] The user likes spaces.\n", permission.Rules{}, nil)
	if err := a.Run(context.Background(), "and now?"); err != nil {
		t.Fatal(err)
	}
	if len(seen) < 2 {
		t.Fatalf("want 2 calls, got %d", len(seen))
	}
	if fmt.Sprint(seen[0][0].Content) != first || fmt.Sprint(seen[1][0].Content) != first {
		t.Fatalf("the system prompt must not change mid-conversation:\n%q\n%q", seen[0][0].Content, seen[1][0].Content)
	}
	last := fmt.Sprint(seen[1][len(seen[1])-1].Content)
	if !strings.Contains(last, "and now?") || !strings.Contains(last, "The user likes spaces.") || !strings.Contains(last, "Your instructions changed") {
		t.Fatalf("the change must reach the model with the message: %q", last)
	}
	for i := range seen[0] {
		if fmt.Sprint(seen[0][i]) != fmt.Sprint(seen[1][i]) {
			t.Fatalf("message %d was rewritten", i)
		}
	}
	// Told once only.
	if err := a.Run(context.Background(), "third"); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(fmt.Sprint(seen[2][len(seen[2])-1].Content), "Your instructions changed") {
		t.Fatal("the change was told twice")
	}
	// A compaction starts afresh: the new prompt takes over there.
	if err := a.Compact(context.Background(), ""); err != nil {
		t.Fatal(err)
	}
	if got := a.cfg.System; !strings.Contains(got, "likes spaces") {
		t.Fatalf("after compacting, the system prompt is the new one: %q", got)
	}
}

// After midnight, a compaction or /new starts afresh: the system prompt
// written the day before starts again with today's date.
func TestAFreshStartHasTodaysDate(t *testing.T) {
	yesterday := time.Now().Add(-24 * time.Hour).Format(dateLayout)
	today := time.Now().Format(dateLayout)
	a := &Agent{}
	a.cfg.System = "Environment: Linux, date " + yesterday + ", git repository: no."
	a.msgs = []provider.Message{{Role: "user", Content: "hi"}}
	a.sysDate = yesterday // the model was last told yesterday's date
	a.mu.Lock()
	a.freshSystemLocked() // compaction, /new or /resume
	a.mu.Unlock()
	if want := "Environment: Linux, date " + today + ", git repository: no."; a.cfg.System != want {
		t.Fatalf("system prompt %q, want %q", a.cfg.System, want)
	}
	if note := a.takeSystemNote(); note != "" {
		t.Fatalf("the prompt says the date: no note needed, got %q", note)
	}
	// A prompt rebuilt yesterday and waiting for the fresh start, too.
	a.mu.Lock()
	a.setSystemLocked("Environment: Linux, date " + yesterday + ". # Memory")
	a.freshSystemLocked()
	a.mu.Unlock()
	if !strings.Contains(a.cfg.System, "date "+today+".") {
		t.Fatalf("system prompt %q", a.cfg.System)
	}
}
