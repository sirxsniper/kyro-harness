package session

import (
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/provider"
)

func TestTypedText(t *testing.T) {
	cases := []struct {
		in   any
		want string
		ok   bool
	}{
		{"fix the bug", "fix the bug", true},
		{"[Kyro] The user stopped you here.", "", false},
		{"[/review] Review the changes", "", false},
		{"[Attached file: a.go]\n```go\npackage a\n```\n\nexplain @a.go", "explain @a.go", true},
		{"[Attached file: a.md, the first 200 KB of 1.0 MB; read_file reads the rest]\n````markdown\n```\ncode\n```\n````\n\n[Attached file: b.txt]\n```\n\n```\n\nboth @a.md @b.txt", "both @a.md @b.txt", true},
		{"[Attached image: s.png, as seen by v]\n```\na red button\n```\n\nwhy red?", "why red?", true},
		{[]provider.Part{{Type: "text", Text: "[Attached image: s.png]\n"}, {Type: "image_url", ImageURL: &provider.ImageURL{URL: "data:"}}, {Type: "text", Text: "look"}}, "look", true},
		{[]any{map[string]any{"type": "text", "text": "[Attached image: s.png]\n"}, map[string]any{"type": "image_url"}, map[string]any{"type": "text", "text": "look"}}, "look", true},
		{"[Attached file: a.go]\n```go\nno end", "", false},
	}
	for i, c := range cases {
		got, ok := TypedText(c.in)
		if got != c.want || ok != c.ok {
			t.Errorf("case %d: got %q %v, want %q %v", i, got, ok, c.want, c.ok)
		}
	}
}

func TestCompactedSessionStaysInTheList(t *testing.T) {
	dir := t.TempDir()
	l, err := New(dir)
	if err != nil {
		t.Fatal(err)
	}
	l.Message(provider.Message{Role: "user", Content: "Fix the failing test"})
	l.Message(provider.Message{Role: "assistant", Content: "Fixed."})
	l.Message(provider.Message{Role: "user", Content: "Thanks"})
	// a compaction leaves only the summary and a note, nothing typed
	l.Reset([]provider.Message{
		{Role: "user", Content: "[Summary of the earlier conversation]\nGoal: fix the test"},
		{Role: "user", Content: "[Kyro] The user undid the file changes of the last turn."},
		{Role: "user", Content: "Thanks"}, // kept word for word
	})
	l.Close()
	list := List(dir)
	if len(list) != 1 || list[0].Title != "Fix the failing test" || list[0].Turns != 2 {
		t.Fatalf("List = %+v, want the session titled by its first message with 2 turns", list)
	}
	msgs, _ := Load(list[0].Path)
	if len(msgs) != 3 {
		t.Fatalf("Load gives %d messages, want the 3 the compaction kept", len(msgs))
	}
}
