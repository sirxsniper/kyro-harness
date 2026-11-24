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
