package worktree

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/config"
)

// repo is a git repository with one commit in a trusted folder, and a
// throwaway home for Kyro.
func repo(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	base := t.TempDir()
	if r, err := filepath.EvalSymlinks(base); err == nil {
		base = r
	}
	t.Setenv("KYRO_HOME", filepath.Join(base, "home"))
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(base, "gitconfig"))
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	write(t, filepath.Join(base, "gitconfig"), "[user]\n\tname = t\n\temail = t@example.com\n[init]\n\tdefaultBranch = main\n[core]\n\tautocrlf = false\n")
	dir := filepath.Join(base, "My Project")
	write(t, filepath.Join(dir, "a.txt"), "one\ntwo\nthree\n")
	write(t, filepath.Join(dir, "sub", "b.txt"), "b\n")
	write(t, filepath.Join(dir, ".gitignore"), ".env\nnode_modules/\n")
	run(t, dir, "init", "-q")
	run(t, dir, "add", "-A")
	run(t, dir, "commit", "-q", "-m", "first")
	if err := config.Trust(dir); err != nil {
		t.Fatal(err)
	}
	return dir
}

func write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func run(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := git(dir, args...)
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(out)
}

func open(t *testing.T, root, name string) Opened {
	t.Helper()
	o, err := Open(root, name)
	if err != nil {
		t.Fatal(err)
	}
	return o
}

func TestOpenMakesAWorktreeAndGoesBackIntoIt(t *testing.T) {
	dir := repo(t)
	write(t, filepath.Join(dir, "a.txt"), "changed\n")
	write(t, filepath.Join(dir, "new", "c.txt"), "c\n")
	write(t, filepath.Join(dir, ".env"), "SECRET=1\n")

	o := open(t, dir, "fix-login")
	if !o.New || o.Tree.Branch != "kyro/fix-login" || o.Tree.Base != "main" || o.Tree.From != dir {
		t.Fatalf("opened %+v", o)
	}
	if want := filepath.Join(config.WorktreesDir(), "my-project-"); !strings.HasPrefix(o.Root, want) || filepath.Base(o.Root) != "fix-login" {
		t.Errorf("made in %s, want %s…", o.Root, want)
	}
	if len(o.LeftBehind) != 2 {
		t.Errorf("left behind %q, want the two files not committed", o.LeftBehind)
	}
	if got := read(t, filepath.Join(o.Root, "a.txt")); got != "one\ntwo\nthree\n" {
		t.Errorf("a.txt in the worktree is %q, want the committed one", got)
	}
	if exists(filepath.Join(o.Root, ".env")) {
		t.Error("an ignored file was copied")
	}
	if !config.IsTrusted(o.Root) {
		t.Error("the worktree of a trusted project is not trusted")
	}

	write(t, filepath.Join(o.Root, "work.txt"), "w\n")
	again := open(t, dir, "fix-login")
	if again.New || again.Root != o.Root || again.LeftBehind != nil || read(t, filepath.Join(again.Root, "work.txt")) != "w\n" {
		t.Errorf("opened again %+v", again)
	}
	// Itself, from inside it.
	if in := open(t, o.Root, "fix-login"); in.New || in.Root != o.Root {
		t.Errorf("opened from inside %+v", in)
	}
	if list := config.Worktrees(o.Tree.Repo); len(list) != 1 || list[0].Name != "fix-login" {
		t.Errorf("listed %+v", list)
	}
}

func TestOpenWithoutANameMakesAReadableOne(t *testing.T) {
	dir := repo(t)
	a, b := open(t, dir, ""), open(t, dir, "")
	if a.Tree.Name == b.Tree.Name || !a.New || !b.New {
		t.Fatalf("made %q and %q", a.Tree.Name, b.Tree.Name)
	}
	for _, w := range firstWords {
		for _, v := range secondWords {
			if err := CheckName(w + "-" + v); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestOpenInASubfolder(t *testing.T) {
	dir := repo(t)
	o := open(t, filepath.Join(dir, "sub"), "part")
	if o.Root != filepath.Join(o.Tree.Path, "sub") || read(t, filepath.Join(o.Root, "b.txt")) != "b\n" {
		t.Errorf("root %s", o.Root)
	}
	write(t, filepath.Join(dir, "later", "x.txt"), "x\n")
	if _, err := Open(filepath.Join(dir, "later"), "other"); err == nil || !strings.Contains(err.Error(), "not in the last commit") {
		t.Errorf("a folder that is not committed: %v", err)
	}
	if list := config.Worktrees(""); len(list) != 1 {
		t.Errorf("a refusal left something: %+v", list)
	}
}

func TestOpenRefuses(t *testing.T) {
	dir := repo(t)
	run(t, dir, "branch", "kyro/taken")
	for name, want := range map[string]string{
		"taken": "a branch kyro/taken", "Fix": "cannot name", "../x": "cannot name", "a b": "cannot name", "-x": "cannot name",
		"nul": "cannot name", "com1.txt": "cannot name", "x.lock": "cannot name", "a..b": "cannot name", "x.": "cannot name",
	} {
		if _, err := Open(dir, name); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v, want %q", name, err, want)
		}
	}
	plain := t.TempDir()
	if _, err := Open(plain, "x"); !errors.Is(err, ErrNoGit) {
		t.Errorf("a folder without git: %v", err)
	}
	run(t, plain, "init", "-q")
	if _, err := Open(plain, "x"); err == nil || !strings.Contains(err.Error(), "no commit yet") {
		t.Errorf("a repository without a commit: %v", err)
	}
	if list := config.Worktrees(""); len(list) != 0 {
		t.Errorf("a refusal left something: %+v", list)
	}
}

// What a screen asks before it starts a worktree session, and says of one in
// a list: neither changes anything.
func TestCheckAndDescribe(t *testing.T) {
	dir := repo(t)
	if _, err := Check(dir, "fix"); err != nil || len(config.Worktrees("")) != 0 {
		t.Fatalf("a free name: %v, %+v", err, config.Worktrees(""))
	}
	if _, err := Check(dir, "Not One"); err == nil {
		t.Error("a name that cannot be one is fine")
	}
	write(t, filepath.Join(dir, "a.txt"), "changed")
	write(t, filepath.Join(dir, "deep", "new.txt"), "new")
	write(t, filepath.Join(dir, ".env"), "ignored")
	if n := NotCommitted(filepath.Join(dir, "sub")); n != 2 {
		t.Errorf("%d files not committed, want 2: the whole project's, from a subfolder too", n)
	}
	if n := NotCommitted(t.TempDir()); n != 0 {
		t.Errorf("%d files not committed outside of a repository", n)
	}

	o := open(t, dir, "fix")
	if _, err := Check(dir, "fix"); err == nil {
		t.Error("a name that is taken is free")
	}
	if got := Describe(o.Tree); got != "nothing that is not in main" {
		t.Errorf("a new one: %q", got)
	}
	write(t, filepath.Join(o.Root, "b.txt"), "b")
	run(t, o.Root, "add", "-A")
	run(t, o.Root, "commit", "-q", "-m", "work")
	write(t, filepath.Join(o.Root, "c.txt"), "c")
	if got := Describe(o.Tree); got != "1 file not committed and 1 commit not in main" {
		t.Errorf("one with work: %q", got)
	}
	if err := os.RemoveAll(o.Tree.Path); err != nil {
		t.Fatal(err)
	}
	if got := Describe(o.Tree); got != "1 commit not in main, its folder is gone" {
		t.Errorf("one without its folder: %q", got)
	}
}

func TestAFailedCheckoutLeavesNothing(t *testing.T) {
	dir := repo(t)
	// A filter that fails, as a missing git-lfs does.
	write(t, filepath.Join(dir, ".gitattributes"), "*.bin filter=broken\n")
	write(t, filepath.Join(dir, "x.bin"), "x")
	run(t, dir, "add", "-A")
	run(t, dir, "commit", "-q", "-m", "bin")
	run(t, dir, "config", "filter.broken.smudge", "false")
	run(t, dir, "config", "filter.broken.required", "true")
	if _, err := Open(dir, "broken"); err == nil || !strings.Contains(err.Error(), "was not made") {
		t.Fatalf("a checkout that fails: %v", err)
	}
	p, _ := Find(dir)
	if hasBranch(dir, "kyro/broken") || exists(config.WorktreePath(p.Repo, "broken")) || len(config.Worktrees("")) != 0 || strings.Contains(run(t, dir, "worktree", "list"), "broken") {
		t.Error("something of it was left")
	}
}

func TestOpenAgainWhenTheFolderIsGone(t *testing.T) {
	dir := repo(t)
	o := open(t, dir, "gone")
	write(t, filepath.Join(o.Root, "kept.txt"), "k\n")
	if err := Commit(o.Tree, "kept"); err != nil {
		t.Fatal(err)
	}
	os.RemoveAll(o.Root)
	back := open(t, dir, "gone")
	if back.New || !strings.Contains(back.Note, "checked out again") || read(t, filepath.Join(back.Root, "kept.txt")) != "k\n" {
		t.Errorf("opened %+v", back)
	}
	os.RemoveAll(o.Root)
	run(t, dir, "worktree", "prune")
	run(t, dir, "branch", "-D", "kyro/gone")
	if fresh := open(t, dir, "gone"); !fresh.New || !strings.Contains(fresh.Note, "new one") {
		t.Errorf("opened %+v", fresh)
	}
}

func TestAWorktreeFromAWorktree(t *testing.T) {
	dir := repo(t)
	first := open(t, dir, "first")
	write(t, filepath.Join(first.Root, "f.txt"), "f\n")
	if err := Commit(first.Tree, "f"); err != nil {
		t.Fatal(err)
	}
	second := open(t, first.Root, "second")
	if second.Tree.From != dir || second.Tree.Base != "kyro/first" || !exists(filepath.Join(second.Root, "f.txt")) {
		t.Errorf("opened %+v", second.Tree)
	}
	if !config.IsTrusted(second.Root) {
		t.Error("not trusted as the project is")
	}
}

func TestMerge(t *testing.T) {
	dir := repo(t)
	o := open(t, dir, "work")
	if _, err := CanMerge(o.Tree); !errors.Is(err, ErrNothing) {
		t.Fatalf("nothing done yet: %v", err)
	}
	write(t, filepath.Join(o.Root, "a.txt"), "one\ntwo\nTHREE\n")
	write(t, filepath.Join(o.Root, "new.txt"), "n\n")
	m, err := CanMerge(o.Tree)
	if err != nil || len(m.State.Files) != 2 || m.Checkout != dir {
		t.Fatalf("%+v %v", m, err)
	}
	if got := m.State.Words(); got != "2 files not committed" {
		t.Errorf("words %q", got)
	}
	if err := Commit(o.Tree, "the work"); err != nil {
		t.Fatal(err)
	}
	// The project went on meanwhile.
	write(t, filepath.Join(dir, "sub", "b.txt"), "B\n")
	run(t, dir, "commit", "-q", "-a", "-m", "other")

	write(t, filepath.Join(dir, "loose.txt"), "l\n")
	if _, err := CanMerge(o.Tree); err == nil || !strings.Contains(err.Error(), "1 file not committed (loose.txt)") {
		t.Errorf("a checkout that is not clean: %v", err)
	}
	if err := m.Do(); err == nil {
		t.Error("merged into a checkout that is not clean")
	}
	os.Remove(filepath.Join(dir, "loose.txt"))

	if m, err = CanMerge(o.Tree); err != nil || m.State.Commits != 1 {
		t.Fatalf("%+v %v", m, err)
	}
	if err := m.Do(); err != nil {
		t.Fatal(err)
	}
	if read(t, filepath.Join(dir, "a.txt")) != "one\ntwo\nTHREE\n" || !exists(filepath.Join(dir, "new.txt")) || read(t, filepath.Join(dir, "sub", "b.txt")) != "B\n" {
		t.Error("the merge is not whole")
	}
	if st := Look(o.Tree); st.Work() {
		t.Errorf("still has work: %s", st.Words())
	}
}

func TestAConflictLeavesTheProjectAsItWas(t *testing.T) {
	for _, first := range []bool{true, false} { // git says so first, or the merge finds out
		t.Run(map[bool]string{true: "asked", false: "tried"}[first], func(t *testing.T) {
			tryMerge = first
			defer func() { tryMerge = true }()
			dir := repo(t)
			o := open(t, dir, "clash")
			write(t, filepath.Join(o.Root, "a.txt"), "one\nTREE\nthree\n")
			write(t, filepath.Join(o.Root, "other.txt"), "o\n")
			if err := Commit(o.Tree, "tree"); err != nil {
				t.Fatal(err)
			}
			write(t, filepath.Join(dir, "a.txt"), "one\nMAIN\nthree\n")
			run(t, dir, "commit", "-q", "-a", "-m", "main")
			before := run(t, dir, "rev-parse", "HEAD")
			m, err := CanMerge(o.Tree)
			if err != nil {
				t.Fatal(err)
			}
			var c *Conflict
			if err := m.Do(); !errors.As(err, &c) || len(c.Files) != 1 || c.Files[0] != "a.txt" {
				t.Fatalf("%v", err)
			}
			if run(t, dir, "rev-parse", "HEAD") != before || run(t, dir, "status", "--porcelain") != "" || exists(filepath.Join(dir, "other.txt")) ||
				read(t, filepath.Join(dir, "a.txt")) != "one\nMAIN\nthree\n" {
				t.Error("something of the merge was left in the project")
			}
			if exists(filepath.Join(o.Tree.Repo, "MERGE_HEAD")) {
				t.Error("a merge is still under way")
			}
			if st := Look(o.Tree); st.Commits != 1 {
				t.Errorf("the work is gone: %+v", st)
			}
		})
	}
}

func TestMergeRefuses(t *testing.T) {
	dir := repo(t)
	o := open(t, dir, "work")
	write(t, filepath.Join(o.Root, "n.txt"), "n\n")
	want := func(text string) {
		t.Helper()
		if _, err := CanMerge(o.Tree); err == nil || !strings.Contains(err.Error(), text) {
			t.Errorf("%v, want %q", err, text)
		}
	}
	run(t, o.Root, "switch", "-q", "-c", "mine")
	want("is on mine, not on its own branch")
	run(t, o.Root, "switch", "-q", "kyro/work")
	run(t, dir, "switch", "-q", "-c", "elsewhere")
	want("no folder has main checked out")
	run(t, dir, "branch", "-D", "main")
	want("main, is gone")

	run(t, dir, "switch", "-q", "--detach")
	free := open(t, dir, "loose")
	write(t, filepath.Join(free.Root, "n.txt"), "n\n")
	if _, err := CanMerge(free.Tree); free.Tree.Base != "" || err == nil || !strings.Contains(err.Error(), "a commit with no branch") {
		t.Errorf("cut from no branch: %v", err)
	}
}

func TestRemove(t *testing.T) {
	dir := repo(t)
	o := open(t, dir, "done")
	slug := config.ProjectSlug(o.Root)
	write(t, config.Path("snapshots", slug, "HEAD"), "x")
	write(t, config.Path("approvals", slug+".json"), "{}")
	write(t, config.Path("sessions", slug, "s.jsonl"), "{}")

	write(t, filepath.Join(o.Root, "n.txt"), "n\n")
	if _, err := Remove(o.Tree, false); !errors.Is(err, ErrWork) || !strings.Contains(err.Error(), "1 file not committed") {
		t.Errorf("a file not committed: %v", err)
	}
	if err := Commit(o.Tree, "n"); err != nil {
		t.Fatal(err)
	}
	if _, err := Remove(o.Tree, false); !errors.Is(err, ErrWork) || !strings.Contains(err.Error(), "1 commit not in main") {
		t.Errorf("a commit not merged: %v", err)
	}
	// Commits no branch has count too.
	run(t, o.Root, "reset", "-q", "--hard", "main")
	run(t, o.Root, "switch", "-q", "--detach")
	run(t, o.Root, "commit", "-q", "--allow-empty", "-m", "loose")
	if st := Look(o.Tree); st.Commits != 1 {
		t.Errorf("a commit on no branch: %+v", st)
	}
	run(t, o.Root, "switch", "-q", "kyro/done")
	write(t, filepath.Join(o.Root, ".env"), "S=1\n")
	write(t, filepath.Join(o.Root, "node_modules", "p", "i.js"), "1\n")
	if st := Look(o.Tree); st.Work() || len(st.Ignored) != 2 {
		t.Errorf("ignored files: %+v", st)
	}

	run(t, dir, "worktree", "lock", o.Tree.Path)
	if _, err := Remove(o.Tree, true); err == nil || !strings.Contains(err.Error(), "locked") || !exists(o.Root) {
		t.Errorf("a locked one: %v", err)
	}
	run(t, dir, "worktree", "unlock", o.Tree.Path)

	t.Chdir(filepath.Join(o.Root, "sub")) // from inside it
	note, err := Remove(o.Tree, false)
	if err != nil || note != "" {
		t.Fatalf("%q %v", note, err)
	}
	gone(t, dir, o.Tree)
	if exists(config.Path("snapshots", slug)) || exists(config.Path("approvals", slug+".json")) || !exists(config.Path("sessions", slug, "s.jsonl")) {
		t.Error("the snapshots and approvals go, the conversations stay")
	}
	if !config.IsTrusted(dir) || config.IsTrusted(o.Root) {
		t.Error("the project's trust changed, or the worktree's stayed")
	}
}

func gone(t *testing.T, dir string, w Tree) {
	t.Helper()
	if exists(w.Path) || hasBranch(dir, w.Branch) || strings.Contains(run(t, dir, "worktree", "list"), w.Name) || len(config.Worktrees(w.Repo)) != 0 {
		t.Error("something of the worktree was left")
	}
	if left, _ := filepath.Glob(filepath.Join(filepath.Dir(w.Path), "*")); len(left) > 0 {
		t.Errorf("left behind: %q", left)
	}
}

func TestRemoveTheWorkWhenToldTo(t *testing.T) {
	dir := repo(t)
	o := open(t, dir, "drop")
	write(t, filepath.Join(o.Root, "n.txt"), "n\n")
	if note, err := Remove(o.Tree, true); err != nil || note != "" {
		t.Fatalf("%q %v", note, err)
	}
	gone(t, dir, o.Tree)
}

func TestRemoveWhenHalfOfItIsGone(t *testing.T) {
	dir := repo(t)
	o := open(t, dir, "half")
	os.RemoveAll(o.Root)
	if note, err := Remove(o.Tree, false); err != nil || note != "" {
		t.Fatalf("the folder was gone: %q %v", note, err)
	}
	gone(t, dir, o.Tree)

	o = open(t, dir, "orphan")
	os.RemoveAll(dir)
	if _, err := Remove(o.Tree, false); !errors.Is(err, ErrWork) {
		t.Errorf("git cannot say what is in it, and it went unasked: %v", err)
	}
	if note, err := Remove(o.Tree, true); err != nil || note != "" || exists(o.Root) || len(config.Worktrees("")) != 0 {
		t.Errorf("the project was gone: %q %v", note, err)
	}
}

// On Windows a file something has open keeps the folder: nothing is removed.
func TestRemoveWithAnOpenFile(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("only Windows keeps a folder with an open file")
	}
	moveTries = 2
	defer func() { moveTries = 10 }()
	dir := repo(t)
	o := open(t, dir, "held")
	f, err := os.Open(filepath.Join(o.Root, "sub", "b.txt"))
	if err != nil {
		t.Fatal(err)
	}
	_, err = Remove(o.Tree, false)
	if err == nil || !strings.Contains(err.Error(), "nothing was removed") {
		t.Errorf("%v", err)
	}
	f.Close()
	if read(t, filepath.Join(o.Root, "sub", "b.txt")) != "b\n" || !hasBranch(dir, o.Tree.Branch) || Look(o.Tree).Work() {
		t.Error("half of it was removed")
	}
	if note, err := Remove(o.Tree, false); err != nil || note != "" {
		t.Fatalf("%q %v", note, err)
	}
	gone(t, dir, o.Tree)
}

// A link to the project's node_modules is a common way to have it in a
// worktree: removing the worktree removes the link, not what is behind it.
func TestRemoveDoesNotFollowLinks(t *testing.T) {
	dir := repo(t)
	write(t, filepath.Join(dir, "node_modules", "p", "i.js"), "1\n")
	o := open(t, dir, "linked")
	from, to := filepath.Join(dir, "node_modules"), filepath.Join(o.Root, "node_modules")
	if runtime.GOOS == "windows" {
		if out, err := exec.Command("cmd", "/c", "mklink", "/J", to, from).CombinedOutput(); err != nil {
			t.Skipf("no junction: %s", out)
		}
	} else if err := os.Symlink(from, to); err != nil {
		t.Skip(err)
	}
	if _, err := Remove(o.Tree, true); err != nil {
		t.Fatal(err)
	}
	if !exists(filepath.Join(dir, "node_modules", "p", "i.js")) || exists(o.Root) {
		t.Error("the project's own files went with the link")
	}
}

func TestLongPaths(t *testing.T) {
	dir := repo(t)
	deep := filepath.Join(dir, strings.Repeat("d", 60), strings.Repeat("e", 60), strings.Repeat("f", 60), strings.Repeat("g", 60))
	write(t, filepath.Join(deep, "deep.txt"), "deep\n")
	run(t, dir, "add", "-A")
	run(t, dir, "commit", "-q", "-m", "deep")
	o := open(t, dir, "long")
	rel, _ := filepath.Rel(dir, deep)
	if p := filepath.Join(o.Root, rel, "deep.txt"); len(p) < 260 || read(t, p) != "deep\n" {
		t.Fatalf("%d characters", len(p))
	}
	if st := Look(o.Tree); st.Work() {
		t.Errorf("%s", st.Words())
	}
	if note, err := Remove(o.Tree, false); err != nil || note != "" {
		t.Fatalf("%q %v", note, err)
	}
	gone(t, dir, o.Tree)
}
