package agent

import (
	"context"
	"strings"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/provider"
)

// A reply Kyro asks for again (its "Checked:" block last, or one at all)
// that comes back whole makes the first a draft (EvDraft), so a screen does
// not show the summary twice (Kryo's in the live suite); one that only adds
// the block, or a reply never asked for again, leaves every reply as it is.
func TestTheReplyAskedForAgainMakesTheFirstADraft(t *testing.T) {
	write := call("write_file", map[string]string{"file_path": "app.py", "content": "print(1)\nprint(2)\nprint(3)\n"})
	long := "Made app.py: it prints 1, 2 and 3, one a line, and nothing else; the project had no other files to change."
	for _, c := range []struct {
		name     string
		replies  []string
		drafts   int
		noChecks bool // no checks Kyro can run: it asks for proof
	}{
		{"block not last, written again whole", []string{write, "Checked:\n- verify: true passed\n\nRun it with python app.py.", "Run it with python app.py.\n\nChecked:\n- verify: true passed"}, 1, false},
		{"no block, written again whole", []string{write, long, long + "\n\nChecked: verify passed."}, 1, false},
		{"no block, only the block added", []string{write, long, "Checked: verify passed."}, 0, false},
		{"its block last at once", []string{write, "Made app.py.\n\nChecked:\n- verify: true passed"}, 0, false},
		{"asked for proof, written again whole", []string{write, long, long + "\n\nNot verified: no python here."}, 1, true},
		{"asked for proof, proven with a call", []string{write, long, call("verify", map[string]string{"checks": `["true"]`}), long + "\n\nChecked: true passed."}, 0, true},
	} {
		var seen [][]provider.Message
		srv := fakeQwen(t, append(c.replies, "Never sent."), &seen)
		ui := &recUI{}
		a, _ := newTestAgent(t, srv.URL, permission.Full, ui, true)
		if c.noChecks {
			a.cfg.Checks = nil
		}
		if err := a.Run(context.Background(), "make app.py"); err != nil {
			t.Fatal(err)
		}
		srv.Close()
		if len(seen) != len(c.replies) {
			t.Fatalf("%s: %d calls, want %d: %s", c.name, len(seen), len(c.replies), lastText(seen[len(seen)-1]))
		}
		drafts, after := 0, false
		ui.mu.Lock()
		for _, e := range ui.events {
			switch e.Kind {
			case EvDraft:
				drafts++
				after = false
			case EvReplyDone:
				after = true // a reply came after the draft mark
			}
		}
		ui.mu.Unlock()
		if drafts != c.drafts {
			t.Errorf("%s: %d drafts, want %d", c.name, drafts, c.drafts)
		}
		if drafts > 0 && after {
			t.Errorf("%s: the draft is marked once the reply that replaces it is done, as the last reply of the turn", c.name)
		}
		if got := a.Answer(); drafts > 0 && !strings.Contains(got, "Checked:") && !strings.Contains(got, "Not verified:") {
			t.Errorf("%s: the answer is the reply written again: %q", c.name, got)
		}
	}
	if redone("a long first reply with many words in it", "ok") || !redone("short", "a reply written again") || redone("x", "  ") {
		t.Fatal("redone: a reply of its own words, at least half as long")
	}
}
