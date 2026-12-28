package session

import "testing"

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
