package permission

import (
	"path/filepath"
	"testing"
)

// A tool that reads many files by itself, as repo_map does, may read only
// what no rule stops or asks about, and never a file that may hold secrets,
// whatever the mode and the allow rules say.
func TestFileReads(t *testing.T) {
	home := t.TempDir()
	root := filepath.Join(home, "code", "app")
	rules := Rules{
		Allow: []string{"read_file", "read_file(.env)", "grep_search"},
		Deny:  []string{"read_file(private/**)", "grep_search(old/*)", "edit(src/*)"},
		Ask:   []string{"read_file(asked.go)"},
	}
	for _, mode := range []Mode{Ask, Auto, Full} {
		may := (&Checker{Mode: mode, Root: root, Home: home, Rules: rules}).FileReads()
		for name, want := range map[string]bool{
			"main.go": true, "src/a.go": true, "private/a.go": false, "private/deep/a.go": false,
			"old/a.go": false, "asked.go": false, ".env": false, "keys/id_rsa": false,
		} {
			if got := may(filepath.Join(root, filepath.FromSlash(name))); got != want {
				t.Errorf("%s, %s: %v, want %v", mode, name, got, want)
			}
		}
	}
	if (&Checker{Mode: Full, Root: root, Home: home, Rules: Rules{Deny: []string{"*"}}}).FileReads()(filepath.Join(root, "main.go")) {
		t.Error("a rule that denies every tool denies the reads too")
	}
}

// The map runs without asking, like the searches, and follows its own rules.
func TestRepoMapIsARead(t *testing.T) {
	for _, mode := range []Mode{Ask, Auto, Full} {
		if v := checker(mode, Rules{}).Tool("repo_map", map[string]any{"focus": "internal/tools"}); v.Decision != Allow {
			t.Errorf("%s: %+v", mode, v)
		}
		if v := checker(mode, Rules{Deny: []string{"repo_map"}, Allow: []string{"repo_map"}}).Tool("repo_map", nil); v.Decision != Deny {
			t.Errorf("%s, denied: %+v", mode, v)
		}
	}
}
