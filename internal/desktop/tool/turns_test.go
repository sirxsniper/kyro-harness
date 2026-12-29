package tool

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/session"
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
	// Each says when it was sent, as the log wrote it.
	for _, tr := range turns {
		if at := time.UnixMilli(tr.At); tr.At == 0 || time.Since(at) > time.Minute || time.Since(at) < 0 {
			t.Fatalf("sent at %d (%v)", tr.At, at)
		}
	}
	if r := strings.Join(turns[0].Replies, "|"); r != "The form posts now." {
		t.Fatalf("replies %q", r)
	}
	if _, err := Do(Request{Op: "turns", Path: folder + "/x.jsonl"}); err == nil {
		t.Fatal("a log outside the sessions folder was read")
	}
}

// A saved conversation's turns list what their calls made (the log's media
// events, by call id); those of calls no longer in the messages are the
// first turn's.
func TestTurnsListWhatTheCallsMade(t *testing.T) {
	desktopHomes(t)
	folder := t.TempDir()
	m := filepath.Join(t.TempDir(), "m") // C:\m on Windows: a path of this system's
	dir := config.Path("sessions", config.ProjectSlug(folder))
	l, err := session.New(dir)
	if err != nil {
		t.Fatal(err)
	}
	l.Event("media", map[string]any{"id": "gone", "tool": "make_picture", "items": []any{map[string]any{"kind": "image", "mime": "image/png", "path": filepath.Join(m, "early.png"), "sha256": "aa"}}})
	l.Message(provider.Message{Role: "user", Content: "draw a fox"})
	l.Message(provider.Message{Role: "assistant", ToolCalls: []provider.ToolCall{{ID: "c1", Type: "function", Function: provider.FuncCall{Name: "make_picture", Arguments: "{}"}}}})
	l.Event("media", map[string]any{"id": "c1", "tool": "make_picture", "items": []any{map[string]any{"kind": "image", "mime": "image/png", "path": filepath.Join(m, "fox.png"), "sha256": "bb"}}})
	l.Message(provider.Message{Role: "tool", ToolCallID: "c1", Content: "made"})
	l.Message(provider.Message{Role: "user", Content: "a song"})
	l.Message(provider.Message{Role: "assistant", ToolCalls: []provider.ToolCall{{ID: "c2", Type: "function", Function: provider.FuncCall{Name: "make_song", Arguments: "{}"}}}})
	l.Event("media", map[string]any{"id": "c2", "tool": "make_song", "items": []any{map[string]any{"kind": "audio", "mime": "audio/mpeg", "path": filepath.Join(m, "song.mp3"), "sha256": "cc", "seconds": 120, "title": "Fox Steps"}}})
	l.Message(provider.Message{Role: "tool", ToolCallID: "c2", Content: "made"})
	l.Close()
	got, err := Do(Request{Op: "turns", Path: l.Path})
	if err != nil {
		t.Fatal(err)
	}
	turns := got.([]Turn)
	if len(turns) != 2 || len(turns[0].Media) != 2 || turns[0].Media[0].Name != "early.png" || turns[0].Media[1].Path != filepath.Join(m, "fox.png") || turns[0].Media[1].Kind != "picture" {
		t.Fatalf("turns %+v", turns)
	}
	if s := turns[1].Media; len(s) != 1 || s[0].Kind != "song" || s[0].Title != "Fox Steps" || s[0].Seconds != 120 || s[0].Name != "song.mp3" {
		t.Fatalf("the song turn %+v", s)
	}
}
