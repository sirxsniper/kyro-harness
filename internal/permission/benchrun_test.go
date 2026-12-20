package permission

import (
	"os"
	"path/filepath"
	"testing"
)

// A folder /bench runs a test in, under Kyro's own folder, is that run's
// project: the run writes and deletes there freely in Auto, while Kyro's
// own files beside it, and the runs folder itself, stay Kyro's.
func TestBenchRunFolderIsTheRunsProject(t *testing.T) {
	home := scratchFreeHome(t)
	kh := filepath.Join(home, ".kyro")
	run := filepath.Join(kh, "bench", "runs", "2026-11-29-140512-landing-page")
	os.MkdirAll(filepath.Join(run, "css"), 0o755)
	os.WriteFile(filepath.Join(run, "css", "old.css"), []byte("x"), 0o644)
	os.WriteFile(filepath.Join(kh, "settings.json"), []byte("{}"), 0o644)
	scratch := filepath.Join(kh, "tmp", "bench", "scratch")
	c := &Checker{Root: run, Home: home, Mode: Auto, KyroHome: kh, Scratch: scratch}
	for _, p := range []string{"index.html", filepath.Join(run, "css", "site.css")} {
		if v := c.Tool("write_file", map[string]any{"file_path": p}); v.Decision != Allow {
			t.Errorf("write %s in the run: %v %s (%s)", p, v.Decision, v.Category, v.Reason)
		}
	}
	if v := c.Shell("mkdir -p js && echo ok > js/app.js"); v.Decision != Allow {
		t.Errorf("a command writing in the run: %v %s (%s)", v.Decision, v.Category, v.Reason)
	}
	if v := c.Tool("write_file", map[string]any{"file_path": filepath.Join(scratch, "notes.txt")}); v.Decision != Allow {
		t.Errorf("the run's scratch: %v %s (%s)", v.Decision, v.Category, v.Reason)
	}
	if v := c.Tool("edit", map[string]any{"file_path": filepath.Join(kh, "settings.json")}); v.Category != CatKyro {
		t.Errorf("Kyro's settings stay its own: %+v", v)
	}
	if v := c.Tool("write_file", map[string]any{"file_path": filepath.Join(kh, "bench", "history.jsonl")}); v.Category != CatKyro {
		t.Errorf("the bench history stays Kyro's own: %+v", v)
	}
	// Written with /, as the shell takes a path: Git Bash drops the \ of
	// an unquoted Windows one.
	if v := c.Shell("rm -rf " + filepath.ToSlash(filepath.Join(kh, "bench", "runs"))); v.Decision != Deny || v.Category != CatKyroDelete {
		t.Errorf("deleting every run is deleting Kyro's own: %v %s", v.Decision, v.Category)
	}
	if v := c.Tool("write_file", map[string]any{"file_path": "KYRO.md"}); v.Category != CatKyro {
		t.Errorf("the run's own KYRO.md is asked about, as in any project: %+v", v)
	}
	// Another session's project is not inside the runs: writing there from
	// it is a write outside that project, never a free one.
	other := &Checker{Root: t.TempDir(), Home: home, Mode: Auto, KyroHome: kh}
	if v := other.Tool("write_file", map[string]any{"file_path": filepath.Join(run, "x.txt")}); v.Decision == Allow {
		t.Errorf("a run's folder from another project: %+v", v)
	}
}
