package snapshot

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The patch names every file as a/X and b/X whatever prefixes the user's
// own git settings ask for, so the parts of it can always be told apart.
func TestDiffPrefixesIgnoreUserSettings(t *testing.T) {
	for name, cfg := range map[string]string{
		"no prefix":       "[diff]\n\tnoprefix = true\n",
		"other prefixes":  "[diff]\n\tsrcPrefix = x/\n\tdstPrefix = y/\n",
		"mnemonic prefix": "[diff]\n\tmnemonicPrefix = true\n",
		"all of them":     "[diff]\n\tnoprefix = true\n\tmnemonicPrefix = true\n\tsrcPrefix = x/\n\tdstPrefix = y/\n",
	} {
		t.Run(name, func(t *testing.T) {
			gc := filepath.Join(t.TempDir(), "gitconfig")
			if err := os.WriteFile(gc, []byte(cfg), 0o644); err != nil {
				t.Fatal(err)
			}
			t.Setenv("GIT_CONFIG_GLOBAL", gc)
			root := t.TempDir()
			s := Open(root, filepath.Join(t.TempDir(), "snap"))
			if !s.Available() {
				t.Skip("git not installed")
			}
			os.WriteFile(filepath.Join(root, "a.txt"), []byte("one\n"), 0o644)
			base := s.Tree()
			os.WriteFile(filepath.Join(root, "a.txt"), []byte("one\ntwo\n"), 0o644)
			os.WriteFile(filepath.Join(root, "new.txt"), []byte("new\n"), 0o644)
			p, err := s.Diff(context.Background(), base)
			if err != nil {
				t.Fatal(err)
			}
			for _, want := range []string{
				"diff --git a/a.txt b/a.txt\n", "--- a/a.txt\n+++ b/a.txt\n",
				"diff --git a/new.txt b/new.txt\n", "--- /dev/null\n+++ b/new.txt\n",
			} {
				if !strings.Contains(p, want) {
					t.Fatalf("%q is not in:\n%s", want, p)
				}
			}
		})
	}
}
