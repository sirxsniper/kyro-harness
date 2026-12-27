package home

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/config"
)

// TestSlugIsTheEngines keeps Slug exactly config.ProjectSlug.
func TestSlugIsTheEngines(t *testing.T) {
	for _, root := range []string{`C:\Code\App`, `c:\code\app`, `D:\Projects\kh-wt\desktop`, `/home/u/x y`, `C:\`, `D:\a very long folder name that goes on and on and on for ever\x`, `C:\Ünïcode\プロジェクト`} {
		if got, want := Slug(root), config.ProjectSlug(root); got != want {
			t.Errorf("Slug(%q) = %q, the engine's %q", root, got, want)
		}
	}
}

// TestTrustedIsTheEngines keeps Trusted the engine's answer for folders
// that are not worktrees.
func TestTrustedIsTheEngines(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("KYRO_HOME", dir)
	proj := filepath.Join(dir, "proj")
	sub := filepath.Join(proj, "sub")
	other := filepath.Join(dir, "other")
	os.MkdirAll(sub, 0o700)
	os.MkdirAll(other, 0o700)
	if err := config.Trust(proj); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{proj, sub, other} {
		if got, want := Trusted(dir, f), config.IsTrusted(f); got != want {
			t.Errorf("Trusted(%s) = %v, the engine's %v", f, got, want)
		}
	}
	if !Trusted(dir, sub) || Trusted(dir, other) {
		t.Fatal("trust is not as set")
	}
}
