package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Without --set the bench runs the basic set, as before there were sets; a
// task named with --tasks is found in any.
func TestBenchPick(t *testing.T) {
	dir := t.TempDir()
	for name, meta := range map[string]string{"easy": `{"category":"x"}`, "tough": `{"category":"x","set":"hard"}`} {
		d := filepath.Join(dir, name)
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
		for file, text := range map[string]string{"task.md": "Do it.", "check.sh": "true\n", "meta.json": meta} {
			if err := os.WriteFile(filepath.Join(d, file), []byte(text), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	for _, c := range []struct{ set, names, want string }{
		{"", "", "easy"},
		{"basic", "", "easy"},
		{"hard", "", "tough"},
		{"all", "", "easy tough"},
		{"", "tough", "tough"},
		{"", "tough,easy", "tough easy"},
		{"hard", "easy", "error: easy"},
		{"harder", "", "error: harder"},
	} {
		tasks, err := benchPick(dir, c.set, c.names)
		var got []string
		for _, x := range tasks {
			got = append(got, x.Name)
		}
		if word, bad := strings.CutPrefix(c.want, "error: "); bad {
			if err == nil || !strings.Contains(err.Error(), word) {
				t.Errorf("--set %q --tasks %q: %v, want an error about %q", c.set, c.names, err, word)
			}
		} else if err != nil || strings.Join(got, " ") != c.want {
			t.Errorf("--set %q --tasks %q: %v (%v), want %s", c.set, c.names, got, err, c.want)
		}
	}
}
