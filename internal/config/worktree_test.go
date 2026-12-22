package config

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// madeWorktree writes what a worktree of the project folder from looks like,
// with its record.
func madeWorktree(t *testing.T, from, name string) Worktree {
	t.Helper()
	repo := filepath.Join(from, ".git")
	os.MkdirAll(filepath.Join(repo, "worktrees", name), 0o755)
	os.MkdirAll(WorktreesDir(), 0o755)
	w := Worktree{Name: name, Path: WorktreePath(repo, name), From: from, Repo: repo, Branch: "kyro/" + name, Base: "main", Commit: "1"}
	os.MkdirAll(filepath.Join(w.Path, "sub"), 0o755)
	os.WriteFile(filepath.Join(w.Path, ".git"), []byte("gitdir: "+filepath.ToSlash(filepath.Join(repo, "worktrees", name))+"\n"), 0o644)
	if err := w.Save(); err != nil {
		t.Fatal(err)
	}
	return w
}

func TestAWorktreeSharesItsProjectsTrust(t *testing.T) {
	base := t.TempDir()
	t.Setenv("KYRO_HOME", filepath.Join(base, "home"))
	from := filepath.Join(base, "app")
	w := madeWorktree(t, from, "one")

	if IsTrusted(w.Path) {
		t.Error("trusted, and its project is not")
	}
	Trust(filepath.Join(from, "sub"))
	if !IsTrusted(filepath.Join(w.Path, "sub")) || IsTrusted(w.Path) {
		t.Error("a trusted subfolder is trusted in the worktree, and only that")
	}
	Trust(from)
	if !IsTrusted(w.Path) || !IsTrusted(filepath.Join(w.Path, "sub")) {
		t.Error("not trusted as its project is")
	}
	if got := TrustedFolders(); slices.Contains(got, w.Path) {
		t.Errorf("the worktree was written into the list: %q", got)
	}

	// Beside it, in its name, or no longer a worktree of that project: not
	// one Kyro made.
	other := filepath.Join(filepath.Dir(w.Path), "two")
	os.MkdirAll(other, 0o755)
	os.WriteFile(filepath.Join(other, ".git"), []byte("gitdir: "+filepath.Join(w.Repo, "worktrees", "two")), 0o644)
	if IsTrusted(other) || IsTrusted(filepath.Dir(w.Path)) || IsTrusted(WorktreesDir()) {
		t.Error("a folder Kyro did not make is trusted")
	}
	for _, git := range []string{"gitdir: " + filepath.Join(base, "evil", ".git", "worktrees", "one"), "nonsense", ""} {
		os.WriteFile(filepath.Join(w.Path, ".git"), []byte(git), 0o644)
		if IsTrusted(w.Path) {
			t.Errorf("trusted with a .git file that says %q", git)
		}
	}
	os.Remove(filepath.Join(w.Path, ".git"))
	os.MkdirAll(filepath.Join(w.Path, ".git"), 0o755)
	if IsTrusted(w.Path) {
		t.Error("trusted as a repository of its own")
	}
	w = madeWorktree(t, from, "one")
	Untrust(from)
	Untrust(filepath.Join(from, "sub"))
	if IsTrusted(w.Path) || IsTrusted(filepath.Join(w.Path, "sub")) {
		t.Error("still trusted after its project is not")
	}
}

func TestWorktreeAt(t *testing.T) {
	base := t.TempDir()
	t.Setenv("KYRO_HOME", filepath.Join(base, "home"))
	from := filepath.Join(base, "app")
	w := madeWorktree(t, from, "one")
	if got, sub, ok := WorktreeAt(filepath.Join(w.Path, "sub", "deep")); !ok || got.Name != "one" || sub != filepath.Join("sub", "deep") {
		t.Errorf("%+v %q %v", got, sub, ok)
	}
	if got := ProjectFolder(filepath.Join(w.Path, "sub")); got != filepath.Join(from, "sub") {
		t.Errorf("stands for %s", got)
	}
	for _, dir := range []string{from, base, WorktreesDir(), filepath.Join(w.Path, ".."), w.Path + "x"} {
		if _, _, ok := WorktreeAt(dir); ok || ProjectFolder(dir) != dir {
			t.Errorf("%s is not in a worktree", dir)
		}
	}
	if list := Worktrees(""); len(list) != 1 || list[0].Path != w.Path {
		t.Errorf("listed %+v", list)
	}
	if err := w.Forget(); err != nil || len(Worktrees("")) != 0 {
		t.Errorf("not forgotten: %v", err)
	}
}

// The project's own deny and ask rules are in a file git ignores, so they
// are read from the project; its allow rules are not.
func TestWorktreeRules(t *testing.T) {
	base := t.TempDir()
	t.Setenv("KYRO_HOME", filepath.Join(base, "home"))
	from := filepath.Join(base, "app")
	w := madeWorktree(t, from, "one")
	os.MkdirAll(filepath.Join(from, ".kyro"), 0o755)
	os.WriteFile(filepath.Join(from, ".kyro", "settings.local.json"),
		[]byte(`{"permissions":{"allow":["Bash(rm *)"],"ask":["Bash(git push*)"],"deny":["Read(secret/**)"]}}`), 0o644)
	if r := WorktreeRules(w.Path, Rules{}); len(r.Ask)+len(r.Deny) != 0 {
		t.Errorf("an untrusted project's rules were read: %+v", r)
	}
	Trust(from)
	r := WorktreeRules(w.Path, Rules{Deny: []string{"Read(secret/**)", "X"}})
	if len(r.Allow) != 0 || !slices.Equal(r.Ask, []string{"Bash(git push*)"}) || !slices.Equal(r.Deny, []string{"Read(secret/**)", "X"}) {
		t.Errorf("%+v", r)
	}
	if r := WorktreeRules(from, Rules{}); len(r.Ask) != 0 {
		t.Errorf("the project's own folder: %+v", r)
	}
}
