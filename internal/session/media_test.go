package session

import (
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/provider"
)

// The files a conversation's calls made, from its log's media events, in
// log order: a resumed conversation's earlier runs too; an item with no
// path or another kind is left out.
func TestMediaReadsTheLogsMediaEvents(t *testing.T) {
	l, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	l.Event("media", map[string]any{"id": "call_1", "tool": "make_picture", "items": []any{
		map[string]any{"kind": "image", "mime": "image/gif", "path": `C:\m\wink.gif`, "sha256": "aa", "bytes": 10, "w": 64, "h": 48,
			"poster_sha256": "bb", "also": []string{`C:\m\wink.webp`}},
		map[string]any{"kind": "video", "path": `C:\m\x.mp4`},
		map[string]any{"kind": "image", "path": ""},
	}})
	l.Event("tool", map[string]any{"id": "call_1"})
	path := l.Path
	l.Close()
	a, err := Append(path)
	if err != nil {
		t.Fatal(err)
	}
	a.Event("media", map[string]any{"id": "call_9", "tool": "make_song", "items": []any{
		map[string]any{"kind": "audio", "mime": "audio/mpeg", "path": `C:\m\song.mp3`, "sha256": "cc", "bytes": 99, "seconds": 120.5,
			"title": "Through Your Eyes", "style": "pop", "lyrics": "[verse]"}}})
	a.Close()
	got := Media(path)
	if len(got) != 2 {
		t.Fatalf("media = %+v", got)
	}
	if g := got[0]; g.ID != "call_1" || g.Tool != "make_picture" || g.Kind != "image" || g.SHA != "aa" || g.PosterSHA != "bb" || g.W != 64 || g.H != 48 || len(g.Also) != 1 || g.Bytes != 10 {
		t.Fatalf("picture = %+v", g)
	}
	if s := got[1]; s.ID != "call_9" || s.Kind != "audio" || s.Seconds != 120.5 || s.Title != "Through Your Eyes" || s.Lyrics != "[verse]" || s.MIME != "audio/mpeg" {
		t.Fatalf("song = %+v", s)
	}
	if Media(path+".none") != nil {
		t.Fatal("a log that is not there has media")
	}
}

// A conversation going on in a log of its own (a fork, a copy) keeps the
// media events of the calls it kept, and of the calls a compaction took
// before it, with the time each was made; not those of the calls a fork
// cut off. Each media item says when it was made.
func TestCopyMediaKeepsWhatTheKeptCallsMade(t *testing.T) {
	dir := t.TempDir()
	from, err := New(dir)
	if err != nil {
		t.Fatal(err)
	}
	pic := func(id, path string) map[string]any {
		return map[string]any{"id": id, "tool": "make_picture", "items": []any{map[string]any{"kind": "image", "mime": "image/png", "path": path, "sha256": "aa"}}}
	}
	call := func(id string) provider.Message {
		return provider.Message{Role: "assistant", ToolCalls: []provider.ToolCall{{ID: id, Type: "function", Function: provider.FuncCall{Name: "make_picture", Arguments: "{}"}}}}
	}
	from.Message(provider.Message{Role: "user", Content: "an early picture"})
	from.Message(call("early"))
	from.Event("media", pic("early", `C:\m\early.png`))
	// a compaction: the early call is in the summary only
	from.Reset([]provider.Message{{Role: "user", Content: "[Summary] they made a picture"}})
	from.Message(provider.Message{Role: "user", Content: "a fox"})
	from.Message(call("c1"))
	from.Event("media", pic("c1", `C:\m\fox.png`))
	from.Message(provider.Message{Role: "user", Content: "a cat"})
	from.Message(call("c2"))
	from.Event("media", pic("c2", `C:\m\cat.png`))
	path := from.Path
	from.Close()
	made := Media(path)
	if len(made) != 3 || made[0].At.IsZero() {
		t.Fatalf("media = %+v", made)
	}

	// a fork at "a cat": c1 kept, c2 cut off
	to, err := New(dir)
	if err != nil {
		t.Fatal(err)
	}
	CopyMedia(to, path, map[string]bool{"c1": true})
	CopyMedia(to, to.Path, map[string]bool{"c1": true}) // its own log: nothing
	to.Close()
	got := Media(to.Path)
	if len(got) != 2 || got[0].ID != "early" || got[1].ID != "c1" || got[1].Path != `C:\m\fox.png` {
		t.Fatalf("the fork's media = %+v", got)
	}
	if !got[1].At.Equal(made[1].At) {
		t.Fatalf("copied at %v, made at %v", got[1].At, made[1].At)
	}
}
