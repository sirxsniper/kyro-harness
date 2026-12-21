package review

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/session"
	"github.com/sirxsniper/kyro-harness/internal/snapshot"
)

// proj is a folder with snapshots and the history of a session in it.
type proj struct {
	t    *testing.T
	root string
	st   *snapshot.Store
	h    History
	snap string // the snapshot before the turn that runs
}

func newProj(t *testing.T) *proj {
	t.Helper()
	p := &proj{t: t, root: t.TempDir()}
	p.st = snapshot.Open(p.root, filepath.Join(t.TempDir(), "snap"))
	if !p.st.Available() {
		t.Skip("git not installed")
	}
	return p
}

func (p *proj) write(name, text string) {
	p.t.Helper()
	at := filepath.Join(p.root, filepath.FromSlash(name))
	os.MkdirAll(filepath.Dir(at), 0o755)
	if err := os.WriteFile(at, []byte(text), 0o644); err != nil {
		p.t.Fatal(err)
	}
}

func (p *proj) start(text string) {
	p.t.Helper()
	id, err := p.st.Take(context.Background(), text)
	if err != nil {
		p.t.Fatal(err)
	}
	p.snap = id
	p.h.Add(time.Now(), Event{Op: Start, Snap: id, Text: text})
}

func (p *proj) end() {
	p.t.Helper()
	cs, tree, err := p.st.ChangesTo(context.Background(), p.snap)
	if err != nil {
		p.t.Fatal(err)
	}
	p.h.Add(time.Now(), Event{Op: End, Snap: p.snap, Tree: tree, Files: len(cs)})
}

func (p *proj) open(what string, n int, busy bool) (Result, *Source) {
	p.t.Helper()
	s, err := Open(context.Background(), what, n, Project{Root: p.root, Store: p.st, History: p.h, Busy: busy})
	if err != nil {
		p.t.Fatal(err)
	}
	p.t.Cleanup(s.Close)
	r, err := s.Files(context.Background())
	if err != nil {
		p.t.Fatal(err)
	}
	return r, s
}

// brief is a result's files on one line: "M a.txt +1 -1".
func brief(r Result) string {
	var out []string
	for _, f := range r.Files {
		s := string(f.Status) + " " + f.Path
		if f.Old != "" {
			s = string(f.Status) + " " + f.Old + " > " + f.Path
		}
		if f.Binary {
			s += " binary"
		} else {
			s += fmt.Sprintf(" +%d -%d", f.Added, f.Removed)
		}
		if f.Outside {
			s += " outside"
		}
		out = append(out, s)
	}
	return strings.Join(out, ", ")
}

func notes(s *Source) string { return strings.Join(s.Notes, "\n") }

func TestTurnShowsEveryKindOfChange(t *testing.T) {
	p := newProj(t)
	long := strings.Repeat("a line that stays the same\n", 12)
	p.write("a.txt", "one\ntwo\nthree\n")
	p.write("bin.dat", "\x00\x01")
	p.write("gone.txt", "bye\n")
	p.write("ends.txt", "x\r\ny\r\n")
	p.write("last.txt", "x\ny\n")
	p.write("old/café 📄.txt", long)
	p.start("do it")
	p.write("a.txt", "one\n2\nthree\n")
	p.write("bin.dat", "\x00\x02")
	os.Remove(filepath.Join(p.root, "gone.txt"))
	p.write("ends.txt", "x\ny\n")
	p.write("last.txt", "x\ny")
	os.Remove(filepath.Join(p.root, "old", "café 📄.txt"))
	p.write("new/café 📄.txt", long)
	p.write("made.txt", "hello\n")
	p.write(".kyro/plans/p.md", "a plan\n")
	p.end()
	p.write("a.txt", "the user wrote this\n") // after the turn

	r, s := p.open(OneTurn, 0, false)
	want := "M a.txt +1 -1, M bin.dat binary, M ends.txt +2 -2, D gone.txt +0 -1, M last.txt +1 -1, A made.txt +1 -0, R old/café 📄.txt > new/café 📄.txt +0 -0"
	if got := brief(r); got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
	if r.Added != 5 || r.Removed != 5 {
		t.Fatalf("+%d -%d", r.Added, r.Removed)
	}
	if got := strings.Join(r.Files[0].Lines, "|"); got != " … | 1 one|-2 two|+2 2| 3 three" {
		t.Fatalf("a.txt: %q", got)
	}
	if h := r.Files[0].Hunks; len(h) != 1 || h[0].At != 0 || h[0].Line != 1 {
		t.Fatalf("hunks %+v", h)
	}
	if n := r.Files[2].Notes; len(n) != 1 || n[0] != "only the line endings changed, from CR LF to LF" {
		t.Fatalf("ends.txt: %q", n)
	}
	if n := r.Files[4].Notes; len(n) != 1 || n[0] != "the last line has no line break any more" {
		t.Fatalf("last.txt: %q", n)
	}
	if notes(s) != "" || len(s.Known) != 1 || s.Known[0] != noteTogether {
		t.Fatalf("notes %q known %q", s.Notes, s.Known)
	}
}

func TestPatchIsPlainWhateverTheUsersGitSettings(t *testing.T) {
	cfg := filepath.Join(t.TempDir(), "gitconfig")
	os.WriteFile(cfg, []byte("[diff]\n\tnoprefix = true\n\tcontext = 9\n\texternal = false\n[color]\n\tui = always\n"), 0o600)
	t.Setenv("GIT_CONFIG_GLOBAL", cfg)
	p := newProj(t)
	p.write("a.txt", "one\n")
	p.start("x")
	p.write("a.txt", "two\n")
	p.end()
	_, s := p.open(OneTurn, 0, false)
	var b bytes.Buffer
	any, err := s.Patch(context.Background(), &b)
	if err != nil || !any {
		t.Fatal(any, err)
	}
	if got := b.String(); !strings.HasPrefix(got, "diff --git a/a.txt b/a.txt\n") || !strings.HasSuffix(got, "--- a/a.txt\n+++ b/a.txt\n@@ -1 +1 @@\n-one\n+two\n") {
		t.Fatal(got)
	}
}

func TestSessionLeavesOutWhatOthersChangedBetweenTurns(t *testing.T) {
	p := newProj(t)
	p.write("both.txt", "1\n")
	p.write("users.txt", "1\n")
	p.write("folder", "a file\n")
	p.start("first")
	p.write("both.txt", "2\n")
	p.write("kyros.txt", "k\n")
	p.end()
	p.write("both.txt", "3\n")
	p.write("users.txt", "2\n")
	os.Remove(filepath.Join(p.root, "folder"))
	p.write("folder/in.txt", "x\n")
	p.write("users-new.txt", "u\n")
	p.start("second")
	p.write("both.txt", "4\n")
	p.end()
	p.write("later.txt", "after the last turn\n")

	r, s := p.open(WholeSession, 0, false)
	if got := brief(r); got != "M both.txt +1 -1 outside, A kyros.txt +1 -0" {
		t.Fatal(got)
	}
	if got := notes(s); got != "Left out: 4 files changed outside Kyro, between its turns (folder, folder/in.txt, users-new.txt and 1 more)." {
		t.Fatal(got)
	}
	// The turns on their own have none of it.
	if r, _ := p.open(OneTurn, 1, false); brief(r) != "M both.txt +1 -1" {
		t.Fatal(brief(r))
	}
}

func TestSessionOfAnUndoneTurnShowsNothing(t *testing.T) {
	p := newProj(t)
	p.write("a.txt", "1\n")
	p.start("first")
	p.write("a.txt", "2\n")
	p.end()
	now := p.st.Tree()
	if _, _, err := p.st.Restore(p.snap); err != nil {
		t.Fatal(err)
	}
	p.h.Add(time.Now(), Event{Op: Undo, Snap: p.snap, Tree: now})
	if r, _ := p.open(WholeSession, 0, false); len(r.Files) != 0 {
		t.Fatal(brief(r))
	}
	r, s := p.open(OneTurn, 0, false)
	if brief(r) != "M a.txt +1 -1" || notes(s) != noteUndone {
		t.Fatal(brief(r), notes(s))
	}
}

func TestOpenTurnShowsTheFilesAsTheyAre(t *testing.T) {
	p := newProj(t)
	p.write("a.txt", "1\n")
	p.start("first")
	p.write("a.txt", "2\n")
	p.write("new.txt", "n\n")
	before := objects(t, p.st.Objects())
	r, s := p.open(OneTurn, 0, true)
	if brief(r) != "M a.txt +1 -1, A new.txt +1 -0" || notes(s) != noteWorking {
		t.Fatal(brief(r), notes(s))
	}
	if r, s := p.open(WholeSession, 0, false); len(r.Files) != 2 || !strings.HasPrefix(notes(s), "Kyro did not see the last turn end") {
		t.Fatal(brief(r), notes(s))
	}
	if after := objects(t, p.st.Objects()); after != before {
		t.Fatalf("looking wrote in the store: %d objects, then %d", before, after)
	}
	// Kyro was closed and the next message came: the turn ends there.
	p.write("a.txt", "3\n")
	p.start("second")
	r, s = p.open(OneTurn, 0, false)
	if brief(r) != "M a.txt +1 -1, A new.txt +1 -0" || notes(s) != noteNextTurn {
		t.Fatal(brief(r), notes(s))
	}
}

// objects counts the files in a folder, however deep.
func objects(t *testing.T, dir string) (n int) {
	t.Helper()
	filepath.WalkDir(dir, func(_ string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			n++
		}
		return nil
	})
	return n
}

func TestWhatCannotBeShownSaysWhy(t *testing.T) {
	p := newProj(t)
	ask := func(what string, st *snapshot.Store, h History) string {
		t.Helper()
		s, err := Open(context.Background(), what, 0, Project{Root: p.root, Store: st, History: h})
		if err == nil {
			s.Close()
			t.Fatal("no error")
		}
		return err.Error()
	}
	if got := ask(OneTurn, p.st, History{}); !strings.HasPrefix(got, "No turn of this session has a snapshot yet") {
		t.Error(got)
	}
	gone := strings.Repeat("1", 40)
	h := History{Turns: []Turn{{From: gone, To: gone}}, Last: gone}
	if got := ask(OneTurn, p.st, h); got != "The snapshots of this turn are not there any more." {
		t.Error(got)
	}
	h.Turns[0].From = "--output=x"
	if got := ask(WholeSession, p.st, h); got != "The snapshots of this session are not there any more." {
		t.Error(got)
	}
	none := snapshot.View(p.root, filepath.Join(t.TempDir(), "none"))
	if got := ask(WholeSession, none, h); !strings.Contains(got, "no snapshots were taken of this folder") {
		t.Error(got)
	}
	if got := ask(Uncommitted, p.st, h); !strings.Contains(got, "not in a git repository") {
		t.Error(got)
	}
}

func TestBigChangesAreCutAndCounted(t *testing.T) {
	p := newProj(t)
	p.start("x")
	var big strings.Builder
	for i := 0; i < maxLines+500; i++ {
		fmt.Fprintf(&big, "line %d\n", i)
	}
	p.write("big.txt", big.String())
	p.write("min.js", strings.Repeat("é", 100_000)+"\r\nx\n")
	p.end()
	r, _ := p.open(OneTurn, 0, false)
	if got := brief(r); got != "A big.txt +3500 -0, A min.js +2 -0" {
		t.Fatal(got)
	}
	if f := r.Files[0]; len(f.Lines) != maxLines || f.Cut != 501 { // one line is the hunk's mark
		t.Fatalf("%d lines, %d cut", len(f.Lines), f.Cut)
	}
	if l := r.Files[1].Lines; len(l) != 3 || len(l[1]) > maxLine+20 || !strings.HasSuffix(l[1], "é …") || l[2] != "+2 x" {
		t.Fatalf("%d lines, the first %d bytes", len(l), len(l[1]))
	}
}

func TestManyFilesAreCountedPastTheCap(t *testing.T) {
	var b strings.Builder
	n := maxFiles + 3
	for i := 0; i < n; i++ {
		fmt.Fprintf(&b, ":000000 100644 0000000 1111111 A\x00f%d\x00", i)
	}
	for i := 0; i < n; i++ {
		fmt.Fprintf(&b, "1\t0\tf%d\x00", i)
	}
	b.WriteString("\x00")
	for i := 0; i < n; i++ {
		fmt.Fprintf(&b, "diff --git a/f%d b/f%d\nnew file mode 100644\nindex 0000000..1111111\n--- /dev/null\n+++ b/f%d\n@@ -0,0 +1 @@\n+diff --git a/x b/x\n", i, i, i)
	}
	r, err := parse(strings.NewReader(b.String()))
	if err != nil || len(r.Files) != maxFiles || r.More != 3 || r.Added != n {
		t.Fatal(err, len(r.Files), r.More, r.Added)
	}
	if f := r.Files[maxFiles-1]; f.Cut != 0 || f.Lines[1] != "+1 diff --git a/x b/x" {
		t.Fatalf("%+v", f)
	}
}

func TestOutputThatStopsIsAnError(t *testing.T) {
	r, err := parse(strings.NewReader(":100644 100644 1111111 2222222 M\x00a.txt\x003\t1\ta.txt\x00"))
	if err != nil || r.Files[0].Cut != 4 {
		t.Fatal(err, r)
	}
	if _, err := parse(strings.NewReader(":100644 100644 1111111 2222222 M\x00a.t")); err == nil {
		t.Fatal("no error")
	}
}

func TestAnotherKindOfFile(t *testing.T) {
	r, err := parse(strings.NewReader(":100644 120000 1111111 2222222 T\x00a\x00:100644 100755 1111111 2222222 M\x00b\x00" +
		"1\t1\ta\x000\t0\tb\x00\x00" +
		"diff --git a/a b/a\ndeleted file mode 100644\nindex 1111111..0000000\n--- a/a\n+++ /dev/null\n@@ -1 +0,0 @@\n-x\n" +
		"diff --git a/a b/a\nnew file mode 120000\nindex 0000000..2222222\n--- /dev/null\n+++ b/a\n@@ -0,0 +1 @@\n+to\n\\ No newline at end of file\n" +
		"diff --git a/b b/b\nold mode 100644\nnew mode 100755\n"))
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(r.Files[0].Lines, "|"); got != " … |-1 x| … |+1 to" {
		t.Fatal(got)
	}
	if r.Files[0].Notes[0] != "it was a plain file and is a link now" || r.Files[1].Notes[0] != "it can be run as a program now" {
		t.Fatal(r.Files[0].Notes, r.Files[1].Notes)
	}
}

// gitIn runs git in a folder with none of the user's settings.
func gitIn(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@t", "-c", "core.autocrlf=false"}, args...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return string(out)
}

func TestUncommittedShowsNewFilesAndLeavesGitAlone(t *testing.T) {
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(t.TempDir(), "none"))
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	p := newProj(t)
	gitIn(t, p.root, "init", "-q")
	r, s := p.open(Uncommitted, 0, false)
	if len(r.Files) != 0 || notes(s) != "Nothing is committed yet: every file is new." {
		t.Fatal(brief(r), notes(s))
	}
	p.write("sub/a.txt", "1\n")
	p.write("top.txt", "1\n")
	p.write(".gitignore", "ignored.txt\n")
	if r, _ := p.open(Uncommitted, 0, false); brief(r) != "A .gitignore +1 -0, A sub/a.txt +1 -0, A top.txt +1 -0" {
		t.Fatal(brief(r))
	}
	gitIn(t, p.root, "add", "-A")
	gitIn(t, p.root, "commit", "-q", "-m", "x")
	p.write("sub/a.txt", "2\n")
	p.write("sub/new.txt", "n\n")
	p.write("ignored.txt", "n\n")
	p.write("top.txt", "2\n")
	gitIn(t, p.root, "add", "top.txt")
	index, _ := os.ReadFile(filepath.Join(p.root, ".git", "index"))
	before := objects(t, filepath.Join(p.root, ".git"))

	if r, _ := p.open(Uncommitted, 0, false); brief(r) != "M sub/a.txt +1 -1, A sub/new.txt +1 -0, M top.txt +1 -1" {
		t.Fatal(brief(r))
	}
	// From a folder inside it, only that folder, with its own paths.
	root := p.root
	p.root = filepath.Join(root, "sub")
	if r, _ := p.open(Uncommitted, 0, false); brief(r) != "M a.txt +1 -1, A new.txt +1 -0" {
		t.Fatal(brief(r))
	}
	now, _ := os.ReadFile(filepath.Join(root, ".git", "index"))
	if !bytes.Equal(index, now) || objects(t, filepath.Join(root, ".git")) != before {
		t.Fatal("looking changed the project's git")
	}
	if st := gitIn(t, root, "status", "--porcelain"); st != " M sub/a.txt\nM  top.txt\n?? sub/new.txt\n" {
		t.Fatal(st)
	}
}

func TestReadReplaysTheLog(t *testing.T) {
	l, err := session.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	for _, e := range []Event{
		{Op: Start, Snap: "s1", Text: "one"}, {Op: End, Snap: "s1", Tree: "t1", Files: 2},
		{Op: Start, Snap: "s2", Text: "two"}, // the user changed something: s2 is not t1
		{Op: Start, Snap: "s3", Text: "three"}, {Op: End, Snap: "s3", Tree: "t3", Files: 1},
		{Op: Undo, Snap: "s3", Tree: "t3"},
	} {
		l.Event(Kind, e)
	}
	h := Read(l.Path)
	if len(h.Turns) != 3 || len(h.Gaps) != 1 || h.Gaps[0] != (Gap{"t1", "s2"}) || h.Last != "s3" {
		t.Fatalf("%+v", h)
	}
	if a := h.Turns[0]; a.Text != "one" || a.Files != 2 || a.To != "t1" || a.Open || a.When.IsZero() {
		t.Errorf("%+v", a)
	}
	if b := h.Turns[1]; b.To != "s3" || !b.Open || b.Files != -1 {
		t.Errorf("%+v", b)
	}
	if !h.Turns[2].Undone {
		t.Error("not undone")
	}
	// Taking the undo back, then going back to the second message.
	h.Add(time.Now(), Event{Op: Redo, Snap: "s3", Tree: "t3"})
	if h.Turns[2].Undone || h.Last != "t3" {
		t.Errorf("%+v", h)
	}
	h.Add(time.Now(), Event{Op: Rewind, Snap: "s2", Cut: true})
	if len(h.Turns) != 1 || h.Last != "s2" || len(h.Gaps) != 1 {
		t.Errorf("%+v", h)
	}
	h.Add(time.Now(), Event{Op: Rewind, Snap: "s1", Cut: true})
	if len(h.Turns) != 0 || h.Last != "" {
		t.Errorf("%+v", h)
	}
}
