package tui

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/worktree"
)

// gitProject is a trusted git repository with one commit, and a throwaway
// home for Kyro and its worktrees.
func gitProject(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	base := t.TempDir()
	if r, err := filepath.EvalSymlinks(base); err == nil {
		base = r
	}
	t.Setenv("KYRO_HOME", filepath.Join(base, "home"))
	for _, who := range []string{"AUTHOR", "COMMITTER"} {
		t.Setenv("GIT_"+who+"_NAME", "t")
		t.Setenv("GIT_"+who+"_EMAIL", "t@example.com")
	}
	dir := filepath.Join(base, "notes")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeIn(t, dir, "a.txt", "one\n")
	gitIn(t, dir, "init", "-q", "-b", "main")
	gitIn(t, dir, "add", "-A")
	gitIn(t, dir, "commit", "-q", "-m", "first")
	if err := config.Trust(dir); err != nil {
		t.Fatal(err)
	}
	return dir
}

func writeIn(t *testing.T, dir, name, text string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func gitIn(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := exec.Command("git", append([]string{"-C", dir, "-c", "core.autocrlf=false"}, args...)...).CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func madeTree(t *testing.T, dir, name string) worktree.Opened {
	t.Helper()
	o, err := worktree.Open(dir, name)
	if err != nil {
		t.Fatal(err)
	}
	return o
}

// inFolder is a screen whose session works in root.
func inFolder(t *testing.T, root string) *model {
	t.Helper()
	m := memoryModel(t)
	m.o.Root = root
	m.width = 200
	return m
}

// settleCmd runs cmd, and what it leads to, until nothing is left.
func settleCmd(t *testing.T, m *model, cmd tea.Cmd) {
	t.Helper()
	for _, l := range cmdTree(t, cmd, nil) {
		if f, ok := l.msg.(funcMsg); ok {
			settleCmd(t, m, f(m))
		}
	}
}

// lastSaid is what a command said last, on one line.
func lastSaid(m *model) string {
	text := printedText(m)
	if len(text) == 0 {
		return ""
	}
	return strings.Join(strings.Fields(text[len(text)-1]), " ")
}

// take picks the open list's item called label.
func take(t *testing.T, m *model, label string) {
	t.Helper()
	if m.pick == nil {
		t.Fatalf("no list to pick %q from; said %q", label, lastSaid(m))
	}
	for i, it := range m.pick.items {
		if it.Label == label {
			on := m.pick.onPick
			m.pick = nil
			settleCmd(t, m, on(it))
			return
		}
		if i == len(m.pick.items)-1 {
			t.Fatalf("no %q in %q", label, labels(m.pick))
		}
	}
}

// /worktree new says what the new worktree will not have, and leaves the
// screen for it only on a yes; the worktree itself is made by the session
// that starts next.
func TestWorktreeNewLeavesForIt(t *testing.T) {
	dir := gitProject(t)
	writeIn(t, dir, "b.txt", "not committed")
	m := inFolder(t, dir)
	m.a.LoadMessages([]provider.Message{{Role: "user", Content: "hi"}, {Role: "assistant", Content: "hello"}})

	settleCmd(t, m, m.slash("/worktree new fix"))
	if m.pick == nil || m.pick.title != "Go on in a new worktree, fix?" || m.pick.note != "1 file not committed here will not be in it." {
		t.Fatalf("the question: %+v, said %q", m.pick, lastSaid(m))
	}
	if !strings.Contains(m.pick.items[0].Detail, "a copy of the conversation") {
		t.Errorf("detail %q", m.pick.items[0].Detail)
	}
	take(t, m, "Stay here")
	if m.left != nil {
		t.Fatal("staying left the screen")
	}
	settleCmd(t, m, m.slash("/worktree new fix"))
	take(t, m, "Start it")
	if m.left == nil || !m.left.Worktree || m.left.Name != "fix" {
		t.Fatalf("left with %+v", m.left)
	}
	if list := config.Worktrees(""); len(list) != 0 {
		t.Errorf("made already: %+v", list)
	}
}

func TestWorktreeNewSaysWhyNot(t *testing.T) {
	dir := gitProject(t)
	madeTree(t, dir, "fix")
	for line, want := range map[string]string{
		"/worktree new fix":     "There is a worktree called fix already: kyro -w fix goes into it.",
		"/worktree new Not-One": "cannot name a worktree",
		"/worktree new a b":     worktreeUsage,
		"/worktree list fix":    worktreeUsage,
		"/worktree sideways":    worktreeUsage,
		"/worktree remove":      "Name the worktree to remove",
		"/worktree remove nope": "This project has no worktree called nope",
		"/worktree merge":       "Name the worktree",
	} {
		m := inFolder(t, dir)
		settleCmd(t, m, m.slash(line))
		if got := lastSaid(m); !strings.Contains(got, want) || m.pick != nil {
			t.Errorf("%s: said %q, want %q", line, got, want)
		}
	}
	m := inFolder(t, t.TempDir())
	settleCmd(t, m, m.slash("/worktree new"))
	if got := lastSaid(m); m.pick != nil || !strings.Contains(got, "git") {
		t.Errorf("without git: said %q", got)
	}
}

// The list shows how each stands, and merges and removes: what is not
// committed goes in with a message, and work goes away only on a second yes.
func TestWorktreeListMergesAndRemoves(t *testing.T) {
	dir := gitProject(t)
	m := inFolder(t, dir)
	settleCmd(t, m, m.slash("/worktree"))
	if got := lastSaid(m); !strings.Contains(got, "no worktrees yet") {
		t.Errorf("an empty list says %q", got)
	}
	o := madeTree(t, dir, "fix")
	writeIn(t, o.Root, "work.txt", "work\n")

	open := func() {
		t.Helper()
		settleCmd(t, m, m.slash("/worktree list"))
		if m.pick == nil || len(m.pick.items) != 1 || m.pick.title != "Worktrees of notes" {
			t.Fatalf("the list: %+v", m.pick)
		}
	}
	open()
	if d := m.pick.items[0].Detail; d != "1 file not committed" {
		t.Errorf("fix has %q", d)
	}
	// Removing it asks, and keeps it on a no.
	take(t, m, "fix")
	take(t, m, "Remove it")
	if m.pick == nil || m.pick.items[0].Label != "No, keep it" || m.pick.note != "work.txt" {
		t.Fatalf("the second question: %+v, said %q", m.pick, lastSaid(m))
	}
	take(t, m, "No, keep it")
	if _, err := os.Stat(filepath.Join(o.Root, "work.txt")); err != nil {
		t.Fatal("a no removed it")
	}

	open()
	take(t, m, "fix")
	take(t, m, "Merge it")
	if m.pick == nil || m.pick.title != "Commit 1 file on kyro/fix first?" {
		t.Fatalf("the merge asks: %+v, said %q", m.pick, lastSaid(m))
	}
	take(t, m, "Commit and merge")
	if m.input == nil || m.input.label != "Commit message" {
		t.Fatalf("no message asked for: %+v", m.input)
	}
	settleCmd(t, m, m.input.onSubmit("Add the work"))
	if got := lastSaid(m); !strings.Contains(got, "Merged kyro/fix into main") {
		t.Fatalf("said %q", got)
	}
	if got := gitIn(t, dir, "show", "main:work.txt"); got != "work" {
		t.Errorf("main has %q", got)
	}

	settleCmd(t, m, m.slash("/worktree remove fix"))
	if got := lastSaid(m); m.pick != nil || !strings.Contains(got, "Removed the worktree fix") {
		t.Fatalf("one with nothing left to lose: said %q", got)
	}
	if _, err := os.Stat(o.Tree.Path); err == nil {
		t.Error("its folder is still there")
	}
}

func TestWorktreeRemoveThrowsWorkAwayWhenToldTo(t *testing.T) {
	dir := gitProject(t)
	o := madeTree(t, dir, "fix")
	writeIn(t, o.Root, "work.txt", "work\n")
	m := inFolder(t, dir)
	settleCmd(t, m, m.slash("/worktree remove fix"))
	take(t, m, "Yes, throw it away")
	if _, err := os.Stat(o.Tree.Path); err == nil {
		t.Errorf("still there; said %q", lastSaid(m))
	}
}

// A session never removes the worktree it works in, and nothing is made,
// merged or removed while Kyro works.
func TestWorktreeOfTheSessionItself(t *testing.T) {
	dir := gitProject(t)
	o := madeTree(t, dir, "fix")
	m := inFolder(t, o.Root)
	settleCmd(t, m, m.slash("/worktree remove fix"))
	if got := lastSaid(m); !strings.Contains(got, "This session works in fix. Leave with /exit") {
		t.Errorf("said %q", got)
	}
	settleCmd(t, m, m.slash("/worktree list"))
	if m.pick == nil || m.pick.curMark == "" {
		t.Errorf("the list does not mark this session's: %+v", m.pick)
	}
	m.pick = nil

	m.a.LoadMessages([]provider.Message{{Role: "user", Content: "Fix the login"}, {Role: "assistant", Content: "Done."}})
	if got := ansi.Strip(goodbye(m)); !strings.HasSuffix(got, "kyro -w fix -c continues") {
		t.Errorf("the goodbye: %q", got)
	}
	m.running = true
	for _, line := range []string{"/worktree new", "/worktree merge", "/worktree remove fix"} {
		settleCmd(t, m, m.slash(line))
		if got := lastSaid(m); m.pick != nil || !strings.Contains(got, "Wait for Kyro to finish") {
			t.Errorf("%s while it works: said %q", line, got)
		}
	}
}

// The end of a session asks a question in the terminal, so a page neither
// leaves the screen nor runs /worktree.
func TestWorktreeIsNotForThePage(t *testing.T) {
	for _, name := range []string{"worktree", "worktrees", "exit", "quit"} {
		if !commandsOffPage[name] {
			t.Errorf("a page runs /%s", name)
		}
	}
}

// Quitting says that the user left; anything else that ends the screen does
// not, and then nobody is asked.
func TestQuittingSaysTheUserLeft(t *testing.T) {
	m := inFolder(t, t.TempDir())
	if m.left != nil {
		t.Fatal("left before it was")
	}
	if m.slash("/exit"); m.left == nil || m.left.Worktree {
		t.Errorf("after /exit: %+v", m.left)
	}
}

// The tall header names the project a worktree is of, and drops that first:
// the folder, the mode and the session's name keep their room.
func TestHeaderNamesTheWorktreesProject(t *testing.T) {
	dir := gitProject(t)
	o := madeTree(t, dir, "fix")
	head := func(w int, name string) string {
		m := fullModel(t, w, 40)
		m.o.Root = o.Root
		m.sessName = name
		m.treeRead = false
		m.fv.headAt = time.Time{}
		return strings.Join(strings.Split(ansi.Strip(m.View()), "\n")[:6], "\n")
	}
	if got := head(300, "tags"); !strings.Contains(got, "fix · ") || !strings.Contains(got, " · tags · worktree of notes") {
		t.Errorf("a wide window:\n%s", got)
	}
	for w := 60; w <= 220; w += 4 {
		got := head(w, "a session with a name of its own")
		if !strings.Contains(got, "fix") {
			t.Errorf("%d columns lose the folder:\n%s", w, got)
		}
		if strings.Contains(got, "worktree of notes") && !strings.Contains(got, "a session with a name of its own") {
			t.Errorf("%d columns: the name gave way before the project:\n%s", w, got)
		}
		for _, l := range strings.Split(got, "\n") {
			if ansi.StringWidth(l) > w {
				t.Errorf("%d columns: %d wide: %q", w, ansi.StringWidth(l), l)
			}
		}
	}
}
