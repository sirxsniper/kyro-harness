package tools

import (
	"context"
	"os"
	"path/filepath"
	"sort"
	"testing"
)

// A file the user has not added to git is theirs, not the workflow's, even
// when their git settings hide untracked files from git status.
func TestDirtyFilesListUntrackedFilesWhateverTheSettings(t *testing.T) {
	gc := filepath.Join(t.TempDir(), "gitconfig")
	if err := os.WriteFile(gc, []byte("[status]\n\tshowUntrackedFiles = no\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_CONFIG_GLOBAL", gc)
	root := gitProject(t, map[string]string{"search.py": "x = 1\n"})
	write(t, root, "search.py", "x = 2\n")
	write(t, root, "notes.txt", "mine\n")
	got := dirtyFiles(context.Background(), root)
	sort.Strings(got)
	if len(got) != 2 || got[0] != "notes.txt" || got[1] != "search.py" {
		t.Fatalf("dirty %q", got)
	}
}
