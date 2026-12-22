package main

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/session"
	"github.com/sirxsniper/kyro-harness/internal/worktree"
)

func TestWorktreeFlags(t *testing.T) {
	for _, c := range []struct {
		args               []string
		name, first, wrong string
	}{
		{args: []string{"-w"}},
		{args: []string{"-w", "fix"}, name: "fix"},
		{args: []string{"-w=fix"}, name: "fix"},
		{args: []string{"--worktree", "fix"}, name: "fix"},
		{args: []string{"--worktree=fix", "tidy up"}, name: "fix", first: "tidy up"},
		{args: []string{"-w", "tidy up"}, first: "tidy up"},
		{args: []string{"-w", "fix", "tidy up"}, name: "fix", first: "tidy up"},
		{args: []string{"-w", "fix", "-c"}, name: "fix"},
		{args: []string{"-c", "-w", "fix", "--mode", "plan"}, name: "fix"},
		{args: []string{"-w", "-c"}},
		{args: []string{"-w", "fix", "-p", "tidy up"}, name: "fix"},
		{args: []string{"--rc", "-w", "fix", "tidy up"}, name: "fix", first: "tidy up"},
		{args: []string{"-w", "tidy", "up", "now"}, wrong: `kyro -w tidy "up now"`},
		{args: []string{"-w", "a/b"}, wrong: "name"},
		{args: []string{"-w=.."}, wrong: "name"},
		{args: []string{"-w", "fix", "sessions"}, wrong: "no kyro command goes with it"},
		{args: []string{"-w", "fix", "--host", "pi"}, wrong: "--host works on another one"},
	} {
		f, err := parseFlags(c.args)
		if c.wrong != "" {
			if err == nil || !strings.Contains(err.Error(), c.wrong) {
				t.Errorf("%v: %v, want an error with %q", c.args, err, c.wrong)
			}
			continue
		}
		if err != nil {
			t.Errorf("%v: %v", c.args, err)
			continue
		}
		if !f.worktree || f.worktreeName != c.name || f.first != c.first {
			t.Errorf("%v: worktree %v, name %q, message %q", c.args, f.worktree, f.worktreeName, f.first)
		}
	}
	if _, err := parseFlags([]string{"-w", "--kill"}); err == nil || !strings.Contains(err.Error(), "--kill goes alone") {
		t.Errorf("-w with --kill: %v", err)
	}
	if f, err := parseFlags([]string{"fix"}); err != nil || f.worktree {
		t.Errorf("no -w, no worktree: %v", err)
	}
}

// gitProject is a git repository with one commit, and a throwaway home for
// Kyro and its worktrees. The working folder of the test is the project.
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
	dir := filepath.Join(base, "notes")
	makeGitProject(t, dir)
	t.Chdir(dir)
	return dir
}

func makeGitProject(t *testing.T, dir string) {
	t.Helper()
	for _, who := range []string{"AUTHOR", "COMMITTER"} {
		t.Setenv("GIT_"+who+"_NAME", "t")
		t.Setenv("GIT_"+who+"_EMAIL", "t@example.com")
	}
	writeTestFile(t, filepath.Join(dir, "a.txt"), "one\n")
	runGit(t, dir, "init", "-q", "-b", "main")
	runGit(t, dir, "add", "-A")
	runGit(t, dir, "commit", "-q", "-m", "first")
}

func runGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := exec.Command("git", append([]string{"-C", dir, "-c", "core.autocrlf=false"}, args...)...).CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// talk writes a conversation held in dir and returns its file.
func talk(t *testing.T, dir, text string) string {
	t.Helper()
	log, err := session.New(config.Path("sessions", config.ProjectSlug(dir)))
	if err != nil {
		t.Fatal(err)
	}
	defer log.Close()
	log.Message(provider.Message{Role: "user", Content: text})
	log.Message(provider.Message{Role: "assistant", Content: "Done."})
	return log.Path
}

func flagsOf(t *testing.T, args ...string) *startFlags {
	t.Helper()
	f, err := parseFlags(args)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func workingFolder(t *testing.T) string {
	t.Helper()
	d, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestEnterWorktree(t *testing.T) {
	proj := gitProject(t)
	enter := func(args ...string) (*startFlags, string, func()) {
		t.Helper()
		t.Chdir(proj)
		f := flagsOf(t, args...)
		words, undo, err := enterWorktree(f)
		if err != nil {
			t.Fatalf("kyro %v: %v", args, err)
		}
		return f, words, undo
	}

	// Without trust nothing is made, and no start without a terminal gives it.
	if _, _, err := enterWorktree(flagsOf(t, "-w", "fix", "-p", "hi")); err == nil || err.Error() != rcUntrusted {
		t.Fatalf("an untrusted project: %v", err)
	}
	if len(config.Worktrees("")) != 0 || workingFolder(t) != proj {
		t.Fatal("a refused start makes nothing and stays where it was")
	}

	writeTestFile(t, filepath.Join(proj, "new.txt"), "not committed\n")
	_, words, undo := enter("-w", "fix", "--trust", "-p", "hi")
	tree, sub, ok := config.WorktreeAt(workingFolder(t))
	if !ok || tree.Name != "fix" || sub != "." || workingFolder(t) != tree.Path {
		t.Fatalf("the session is not in its worktree: %s", workingFolder(t))
	}
	for _, want := range []string{"New worktree fix", "kyro/fix", "cut from main", tree.Path, "1 changed file in the project folder is not committed"} {
		if !strings.Contains(words, want) {
			t.Errorf("no %q in: %s", want, words)
		}
	}
	if !config.IsTrusted(tree.Path) {
		t.Error("the worktree of a trusted project is trusted")
	}
	undo()
	if _, err := os.Stat(tree.Path); err == nil || workingFolder(t) != proj || len(config.Worktrees("")) != 0 {
		t.Error("a start that failed leaves no worktree")
	}

	enter("-w", "fix")
	_, words, undo = enter("-w", "fix")
	if strings.Contains(words, "New") || strings.Contains(words, "not committed") {
		t.Errorf("going back into one says so: %s", words)
	}
	undo()
	if _, err := os.Stat(tree.Path); err != nil {
		t.Error("a start that failed leaves the worktree that was there")
	}
}

func TestEnterWorktreeGoesOnWithTheConversation(t *testing.T) {
	proj := gitProject(t)
	if err := config.Trust(proj); err != nil {
		t.Fatal(err)
	}
	enter := func(args ...string) (*startFlags, string, error) {
		t.Helper()
		t.Chdir(proj)
		f := flagsOf(t, args...)
		words, _, err := enterWorktree(f)
		return f, words, err
	}

	// Nothing to go on with: a new worktree with a new conversation.
	if f, _, err := enter("-w", "first", "-c"); err != nil || f.copyOf != "" {
		t.Fatalf("%v, copy of %q", err, f.copyOf)
	}
	held := talk(t, proj, "Tidy the notes")

	// One that is not there is found out before a worktree is made for it.
	if _, _, err := enter("-w", "fix", "--resume", "nosuch"); err == nil {
		t.Fatal("no such conversation")
	}
	if _, _, err := enter("-w", "fix", "--resume"); err == nil || !strings.Contains(err.Error(), "Name one of the project's") {
		t.Fatalf("a new worktree has nothing to pick from: %v", err)
	}
	if _, err := config.ReadWorktree(proj, "fix"); err == nil {
		t.Fatal("a refused start made a worktree")
	}

	for _, args := range [][]string{{"-w", "fix", "-c"}, {"-w", "other", "--resume", session.FileID(held)}, {"-w", "first", "-c"}} {
		f, words, err := enter(args...)
		if err != nil {
			t.Fatalf("kyro %v: %v", args, err)
		}
		if f.copyOf != held || !strings.Contains(words, "a copy of “Tidy the notes”") {
			t.Fatalf("kyro %v: copy of %q: %s", args, f.copyOf, words)
		}
		dir := config.Path("sessions", config.ProjectSlug(workingFolder(t)))
		in, err := session.Find(dir, f.resumeName)
		if err != nil || !f.resume || f.cont {
			t.Fatalf("kyro %v opens the copy: %v, %+v", args, err, f)
		}
		msgs, err := session.Load(in.Path)
		if err != nil || len(msgs) != 3 {
			t.Fatalf("kyro %v: %d messages, %v", args, len(msgs), err)
		}
		if note, _ := msgs[2].Content.(string); !strings.HasPrefix(note, "[Kyro] ") || !strings.Contains(note, workingFolder(t)) || !strings.Contains(note, proj) {
			t.Errorf("the model is told where it is now: %s", note)
		}
	}
	if msgs, _ := session.Load(held); len(msgs) != 2 {
		t.Errorf("the conversation in the project stays as it was: %d messages", len(msgs))
	}

	// The second time the worktree has one of its own.
	f, words, err := enter("-w", "fix", "-c")
	if err != nil || f.copyOf != "" || !f.cont || strings.Contains(words, "copy") {
		t.Errorf("%v, copy of %q: %s", err, f.copyOf, words)
	}
	if f, _, err := enter("-w", "fix", "--resume"); err != nil || !f.resume || f.resumeName != "" {
		t.Errorf("the picker shows the worktree's own: %v", err)
	}
}

// answers is an asker that gives the answers in turn, by how an option
// starts, and keeps the questions.
type answers struct {
	t      *testing.T
	give   []string
	asked  []string
	commit string
}

func (a *answers) asker() asker {
	return asker{
		choose: func(title, detail string, options, details []string) (int, error) {
			a.t.Helper()
			a.asked = append(a.asked, title+"\n"+detail+"\n"+strings.Join(options, " | ")+"\n"+strings.Join(details, " | "))
			if len(a.give) == 0 {
				a.t.Fatalf("a question too many: %s", a.asked[len(a.asked)-1])
			}
			want := a.give[0]
			a.give = a.give[1:]
			if want == "esc" {
				return 0, errors.New("cancelled")
			}
			i := slices.IndexFunc(options, func(o string) bool { return strings.HasPrefix(o, want) })
			if i < 0 {
				a.t.Fatalf("no answer %q in %v", want, options)
			}
			return i, nil
		},
		input: func(label, def string) (string, error) {
			if a.commit != "" {
				return a.commit, nil
			}
			return def, nil
		},
	}
}

// madeTree makes a worktree of proj.
func madeTree(t *testing.T, proj, name string) worktree.Tree {
	t.Helper()
	o, err := worktree.Open(proj, name)
	if err != nil {
		t.Fatal(err)
	}
	return o.Tree
}

func isThere(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func TestTheEndOfAWorktreeSession(t *testing.T) {
	proj := gitProject(t)
	end := func(tree worktree.Tree, give ...string) (string, *answers) {
		t.Helper()
		a := &answers{t: t, give: give}
		var out bytes.Buffer
		a.asker().end(&out, tree)
		if len(a.give) > 0 {
			t.Fatalf("never asked for %v:\n%s", a.give, out.String())
		}
		return stripANSI(out.String()), a
	}

	// Nothing in it: there is nothing to merge, and it goes without a second yes.
	tree := madeTree(t, proj, "empty")
	out, a := end(tree, "Keep it")
	if !strings.Contains(out, "It stays: kyro -w empty goes back into it") || strings.Contains(a.asked[0], "Merge") || !isThere(tree.Path) {
		t.Fatalf("%s\n%s", out, a.asked)
	}
	if out, _ = end(tree, "esc"); !strings.Contains(out, "It stays") || !isThere(tree.Path) {
		t.Fatalf("esc keeps it: %s", out)
	}
	if out, _ = end(tree, "Remove it"); !strings.Contains(out, "Removed the worktree empty and its branch kyro/empty") || isThere(tree.Path) {
		t.Fatal(out)
	}

	// Work that is nowhere else goes only after a second yes.
	tree = madeTree(t, proj, "work")
	writeTestFile(t, filepath.Join(tree.Path, "b.txt"), "two\n")
	out, a = end(tree, "Remove it", "No, keep it")
	if !strings.Contains(out, "Nothing was removed.") || !strings.Contains(a.asked[1], "b.txt") || !isThere(tree.Path) {
		t.Fatalf("%s\n%s", out, a.asked)
	}

	// Merge: with nothing but a stop, nothing happens.
	if out, _ = end(tree, "Merge it into main", "Stop"); !strings.Contains(out, "Nothing was merged.") || !strings.Contains(out, "The worktree stays") {
		t.Fatal(out)
	}
	if n := runGit(t, proj, "rev-list", "--count", "--all"); n != "1" {
		t.Fatalf("a stop commits nothing: %s commits", n)
	}
	out, _ = end(tree, "Merge it into main", "Commit and merge", "Yes, remove it")
	for _, want := range []string{"Committed 1 file on kyro/work", "Merged kyro/work into main", "Removed the worktree work"} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in: %s", want, out)
		}
	}
	if !isThere(filepath.Join(proj, "b.txt")) || isThere(tree.Path) {
		t.Fatal("the work is in the project and the worktree is gone")
	}
	if log := runGit(t, proj, "log", "--format=%s"); !strings.Contains(log, "Work from the worktree work") {
		t.Fatalf("the message offered: %s", log)
	}

	// A conflict stops cleanly, and the worktree stays.
	tree = madeTree(t, proj, "clash")
	writeTestFile(t, filepath.Join(tree.Path, "a.txt"), "from the worktree\n")
	writeTestFile(t, filepath.Join(proj, "a.txt"), "from the project\n")
	runGit(t, proj, "commit", "-q", "-am", "theirs")
	out, _ = end(tree, "Merge it into main", "Commit and merge")
	if !strings.Contains(out, "a.txt") || !strings.Contains(out, "The worktree stays") || !isThere(tree.Path) {
		t.Fatal(out)
	}
	if st := runGit(t, proj, "status", "--porcelain"); st != "" {
		t.Fatalf("half a merge is left: %s", st)
	}
	// What is committed and not merged counts as work too.
	if out, _ = end(tree, "Remove it", "Yes, throw the work away"); !strings.Contains(out, "Removed") || isThere(tree.Path) {
		t.Fatal(out)
	}
}

func TestMergeOnlyWhatIsCommitted(t *testing.T) {
	proj := gitProject(t)
	tree := madeTree(t, proj, "part")
	writeTestFile(t, filepath.Join(tree.Path, "done.txt"), "x\n")
	runGit(t, tree.Path, "add", "-A")
	runGit(t, tree.Path, "commit", "-q", "-m", "done")
	writeTestFile(t, filepath.Join(tree.Path, "half.txt"), "x\n")
	a := &answers{t: t, give: []string{"Merge only", "No, keep it"}}
	var out bytes.Buffer
	if err := a.asker().merge(&out, tree, ""); err != nil {
		t.Fatal(err)
	}
	if !isThere(filepath.Join(proj, "done.txt")) || isThere(filepath.Join(proj, "half.txt")) || !isThere(filepath.Join(tree.Path, "half.txt")) {
		t.Fatal(out.String())
	}
}

// kyro worktree where nobody can be asked: it does what the options say, and
// refuses the rest.
func TestWorktreeCommand(t *testing.T) {
	proj := gitProject(t)
	run := func(dir, wrong string, args ...string) string {
		t.Helper()
		var out bytes.Buffer
		err := asker{}.command(&out, dir, args)
		switch {
		case wrong == "" && err != nil:
			t.Fatalf("kyro worktree %v: %v", args, err)
		case wrong != "" && (err == nil || !strings.Contains(err.Error(), wrong)):
			t.Fatalf("kyro worktree %v: %v, want %q", args, err, wrong)
		}
		return stripANSI(out.String())
	}
	if out := run(proj, ""); !strings.Contains(out, "No worktrees") {
		t.Fatal(out)
	}
	one, two := madeTree(t, proj, "one"), madeTree(t, proj, "two")
	writeTestFile(t, filepath.Join(one.Path, "b.txt"), "two\n")
	writeTestFile(t, filepath.Join(two.Path, "c.txt"), "three\n")

	for _, dir := range []string{proj, one.Path} {
		if out := run(dir, "", "list"); !strings.Contains(out, "kyro/one") || !strings.Contains(out, "kyro/two") || !strings.Contains(out, "1 file not committed") {
			t.Fatal(out)
		}
	}
	outside := t.TempDir()
	run(outside, "--all", "list")
	if out := run(outside, "", "list", "--all"); !strings.Contains(out, "of "+proj) || !strings.Contains(out, one.Path) {
		t.Fatal(out)
	}

	run(proj, "no \"join\"", "join")
	run(proj, "kyro -w", "new")
	run(proj, `"--force"`, "remove", "one", "--force")
	run(proj, `"--lose-work"`, "merge", "one", "--lose-work")
	run(proj, `"two"`, "remove", "one", "two")
	run(proj, "-m needs", "merge", "one", "-m")
	run(proj, "Name the worktree", "remove")
	run(proj, "Name the worktree", "merge")
	run(proj, "no worktree called three", "merge", "three")
	run(outside, "no worktree called three", "remove", "three")
	if out := run(proj, "", "help"); !strings.Contains(out, "--lose-work") {
		t.Fatal(out)
	}

	run(proj, "with -m", "merge", "one")
	run(proj, "--lose-work throws it away", "remove", "one")
	if !isThere(filepath.Join(one.Path, "b.txt")) {
		t.Fatal("a refusal leaves everything")
	}
	// The project has a file that is not committed: nothing goes into it.
	writeTestFile(t, filepath.Join(proj, "mine.txt"), "x\n")
	run(proj, "not committed", "merge", "one", "-m", "Add b")
	if runGit(t, one.Path, "rev-list", "--count", "HEAD") != "1" {
		t.Fatal("a merge that is refused commits nothing")
	}
	os.Remove(filepath.Join(proj, "mine.txt"))
	out := run(one.Path, "", "merge", "-m", "Add b") // in its folder it needs no name
	if !strings.Contains(out, "Merged kyro/one into main") || !strings.Contains(out, "kyro worktree remove one") || !isThere(one.Path) {
		t.Fatal(out)
	}
	if got := runGit(t, proj, "log", "--format=%s"); !strings.Contains(got, "Add b") || !isThere(filepath.Join(proj, "b.txt")) {
		t.Fatal(got)
	}
	run(proj, "", "rm", "one")
	run(outside, "", "remove", "two", "--lose-work")
	if isThere(one.Path) || isThere(two.Path) || len(config.Worktrees("")) != 0 {
		t.Fatal("both are gone")
	}
	if got := runGit(t, proj, "branch", "--list", "kyro/*"); got != "" {
		t.Fatalf("their branches too: %s", got)
	}
}

func TestKeptWords(t *testing.T) {
	proj := gitProject(t)
	if w := keptWords(proj); w != "" {
		t.Fatalf("the project is no worktree: %s", w)
	}
	tree := madeTree(t, proj, "fix")
	if w := keptWords(tree.Path); !strings.Contains(w, tree.Path) || strings.Contains(w, "merge") {
		t.Error(w)
	}
	writeTestFile(t, filepath.Join(tree.Path, "b.txt"), "x\n")
	if w := keptWords(tree.Path); !strings.Contains(w, "kyro worktree merge fix") {
		t.Error(w)
	}
}

// afterScreen asks nothing without a terminal, and nothing after an error.
func TestAfterScreenAsksOnlyAtATerminal(t *testing.T) {
	if onTerminal() {
		t.Skip("the test has a terminal")
	}
	proj := gitProject(t)
	tree := madeTree(t, proj, "fix")
	was := terminal
	terminal = (&answers{t: t}).asker() // fails the test when it is asked
	t.Cleanup(func() { terminal, left = was, nil })
	left = &leaving{root: tree.Path}
	if err := afterScreen(nil); err != nil {
		t.Fatal(err)
	}
	if err := afterScreen(errNoMatch); err != errNoMatch {
		t.Fatal(err)
	}
}

var errNoMatch = errors.New("no match")

// The real thing: kyro -w with -p works in the worktree, asks nothing at the
// end and says where it stays; --rc -w shows the console that folder and
// ends on kyro stop without a question.
func TestWorktreeSessionsWithoutAScreen(t *testing.T) {
	if testing.Short() {
		t.Skip("starts kyro processes")
	}
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	e := newKyroEnv(t)
	if r, err := filepath.EvalSymlinks(e.proj); err == nil {
		e.proj = r
	}
	makeGitProject(t, e.proj)
	t.Cleanup(func() { os.RemoveAll(e.home + "-worktrees") })

	if out, code := e.runKyro(e.proj, "-w", "fix", "-p", "hi"); code == 0 || !strings.Contains(out, "trust") || len(config.Worktrees("")) != 0 {
		t.Fatalf("an untrusted project, exit %d:\n%s", code, out)
	}
	if err := config.Trust(e.proj); err != nil {
		t.Fatal(err)
	}
	out, code := e.runKyro(e.proj, "-w", "fix", "-p", "hi")
	tree, err := config.ReadWorktree(e.proj, "fix")
	if err != nil {
		list := config.Worktrees("")
		if len(list) != 1 {
			t.Fatalf("exit %d, %d worktrees:\n%s", code, len(list), out)
		}
		tree = list[0]
	}
	for _, want := range []string{"New worktree fix on branch kyro/fix", "Worktree fix stays", tree.Path} {
		if code != 0 || !strings.Contains(out, want) {
			t.Fatalf("exit %d, no %q in:\n%s", code, want, out)
		}
	}
	if n := len(session.List(config.Path("sessions", config.ProjectSlug(tree.Path)))); n != 1 {
		t.Fatalf("the conversation belongs to the worktree: %d there", n)
	}

	// A start that fails leaves none behind.
	if out, code = e.runKyro(e.proj, "-w", "bad", "--model", "fake/nosuch/x", "--mode", "nosuch", "-p", "hi"); code == 0 || len(config.Worktrees("")) != 1 {
		t.Fatalf("exit %d, %d worktrees:\n%s", code, len(config.Worktrees("")), out)
	}

	out, code = e.runKyro(e.proj, "--rc", "-w", "fix")
	if code != 0 {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	started(t, out)
	list := e.psJSON(false)
	if len(list) != 1 || !samePathName(list[0].Folder, tree.Path) {
		t.Fatalf("the session works in the worktree: %+v", list)
	}
	if out, code = e.runKyro(e.proj, "worktree", "remove", "fix"); code == 0 || !strings.Contains(out, "close it there first") {
		t.Fatalf("one in use stays, exit %d:\n%s", code, out)
	}
	if out, code = e.runKyro(e.proj, "stop", "all", "--timeout", "20"); code != 0 {
		t.Fatalf("kyro stop, exit %d:\n%s", code, out)
	}
	if len(e.psJSON(false)) != 0 || !isThere(tree.Path) {
		t.Fatal("the session ended without a question, and its worktree stays")
	}
	if out, code = e.runKyro(e.proj, "worktree", "remove", "fix"); code != 0 || isThere(tree.Path) {
		t.Fatalf("exit %d:\n%s", code, out)
	}
}
