package tool

import (
	"strings"
	"testing"
)

// A saved conversation's exchanges, for the sessions view: what the user
// wrote and what Kyro answered, its thinking left out; a path outside the
// app's sessions is refused.
func TestTurns(t *testing.T) {
	desktopHomes(t)
	folder := t.TempDir()
	p := writeLog(t, folder, "2026-12-23T10-00-00", "fix the login page", "<think>look at the form</think>The form posts now.", "and the logout", "Done.")
	got, err := Do(Request{Op: "turns", Path: p})
	if err != nil {
		t.Fatal(err)
	}
	turns := got.([]Turn)
	if len(turns) != 2 || turns[0].User != "fix the login page" || turns[1].Index != 1 {
		t.Fatalf("turns %+v", turns)
	}
	if r := strings.Join(turns[0].Replies, "|"); r != "The form posts now." {
		t.Fatalf("replies %q", r)
	}
	if _, err := Do(Request{Op: "turns", Path: folder + "/x.jsonl"}); err == nil {
		t.Fatal("a log outside the sessions folder was read")
	}
}
