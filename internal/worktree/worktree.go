// Package worktree makes, lists, merges and removes the git worktrees Kyro
// sessions run in, so two sessions can work on one project without
// overwriting each other. What it asks first is its callers' business: a
// function here does what it says or refuses in words, and leaves nothing
// half done.
package worktree

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/bg"
	"github.com/sirxsniper/kyro-harness/internal/config"
)

// Tree is one worktree Kyro made.
type Tree = config.Worktree

// Errors callers tell apart.
var (
	// ErrNoGit: the folder is not in a git repository.
	ErrNoGit = errors.New("this folder is not in a git repository, and a worktree is a second checkout of one. git init and a first commit make it one")
	// ErrWork: removing would lose work, and nobody said yes to that.
	ErrWork = errors.New("it has work that is nowhere else")
)

// gitTimeout stops a git command that hangs; a checkout or a merge of a big
// repository, and its hooks, get slowTimeout.
const (
	gitTimeout  = 60 * time.Second
	slowTimeout = 30 * time.Minute
)

// gitCmd is git in dir. The variables of a git command Kyro was started
// from (a hook) would name another repository, so they are left out.
func gitCmd(ctx context.Context, dir string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, "git", append([]string{"-c", "core.longpaths=true", "-c", "core.quotepath=false", "-c", "core.fsmonitor=false"}, args...)...)
	cmd.Dir = dir
	for _, kv := range os.Environ() {
		name, _, _ := strings.Cut(kv, "=")
		switch strings.ToUpper(name) {
		case "GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE", "GIT_COMMON_DIR", "GIT_PREFIX", "GIT_OBJECT_DIRECTORY", "GIT_NAMESPACE":
			continue
		}
		cmd.Env = append(cmd.Env, kv)
	}
	cmd.Env = append(cmd.Env, "GIT_TERMINAL_PROMPT=0", "GIT_EDITOR=true")
	cmd.WaitDelay = 2 * time.Second
	hideWindow(cmd)
	return cmd
}

func gitFor(limit time.Duration, dir string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	defer cancel()
	cmd := gitCmd(ctx, dir, args...)
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	err := cmd.Run()
	switch {
	case err == nil:
		return out.String(), nil
	case errors.Is(err, exec.ErrNotFound):
		return "", errors.New("git is not installed, and worktrees need it")
	case ctx.Err() != nil:
		return out.String(), fmt.Errorf("git %s took longer than %s", args[0], limit)
	}
	msg := strings.TrimSpace(errb.String())
	if msg == "" {
		msg = strings.TrimSpace(out.String())
	}
	if msg == "" {
		msg = err.Error()
	}
	lines := strings.Split(msg, "\n")
	if len(lines) > 4 {
		lines = lines[len(lines)-4:]
	}
	for i := range lines {
		lines[i] = strings.TrimSpace(lines[i])
	}
	return out.String(), &gitError{text: "git " + args[0] + ": " + strings.Join(lines, " "), err: err}
}

type gitError struct {
	text string
	err  error
}

func (e *gitError) Error() string { return e.text }
func (e *gitError) Unwrap() error { return e.err }

func git(dir string, args ...string) (string, error) { return gitFor(gitTimeout, dir, args...) }

// line is git's answer of one line.
func line(dir string, args ...string) (string, error) {
	out, err := git(dir, args...)
	return strings.TrimSpace(out), err
}

// files are the entries of a git answer written with -z.
func files(out string) []string {
	var list []string
	for _, f := range strings.Split(out, "\x00") {
		if f != "" {
			list = append(list, f)
		}
	}
	return list
}

// Place is where a folder is in its repository.
type Place struct {
	Top    string // the checkout's top
	Sub    string // the folder in it, "." for the top
	Repo   string // the shared git folder
	Branch string // the branch checked out, "" for none
	Commit string // the commit checked out, "" when there is none yet
}

// Find says where dir is, or ErrNoGit.
func Find(dir string) (Place, error) {
	out, err := git(dir, "rev-parse", "--show-toplevel", "--git-common-dir")
	if err != nil {
		var ge *gitError
		if errors.As(err, &ge) {
			if strings.Contains(ge.text, "dubious ownership") {
				return Place{}, err // git's own words say what to do
			}
			return Place{}, ErrNoGit
		}
		return Place{}, err
	}
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if len(lines) != 2 {
		return Place{}, ErrNoGit
	}
	real := func(p string) string {
		p = filepath.FromSlash(strings.TrimSpace(p))
		if !filepath.IsAbs(p) {
			p = filepath.Join(dir, p)
		}
		if r, err := filepath.EvalSymlinks(p); err == nil {
			p = r
		}
		return filepath.Clean(p)
	}
	p := Place{Top: real(lines[0]), Repo: real(lines[1]), Sub: "."}
	if rel, err := filepath.Rel(p.Top, real(dir)); err == nil && filepath.IsLocal(rel) {
		p.Sub = rel
	}
	p.Branch, _ = line(dir, "symbolic-ref", "-q", "--short", "HEAD")
	p.Commit, _ = line(dir, "rev-parse", "-q", "--verify", "HEAD^{commit}")
	return p, nil
}

var (
	firstWords  = strings.Fields("amber bold brave brisk calm clear clever cool crisp dawn eager early fair fast fresh gentle glad golden grand green happy keen kind light lively lucky merry mellow neat noble plain proud quick quiet rapid ready silver sharp smart snowy solid steady still sunny swift tidy warm wise")
	secondWords = strings.Fields("badger beach birch bridge brook cedar cliff cloud coast comet crane creek falcon fern field finch forest fox garden grove harbour hawk hazel heron hill island lake lark maple marten meadow moon oak orchard otter owl pine planet pond raven reef river robin sparrow spruce star stone stream swan tern trail valley willow wren")
)

// CheckName refuses a name no worktree can have.
func CheckName(name string) error {
	if config.ValidWorktreeName(name) {
		return nil
	}
	return fmt.Errorf("%q cannot name a worktree: use up to 40 small letters, digits, - _ and . (starting with a letter or a digit)", name)
}

// FreeName is a short name no worktree of the repository has yet.
func FreeName(repo string) string {
	name := ""
	for range 50 {
		name = firstWords[rand.IntN(len(firstWords))] + "-" + secondWords[rand.IntN(len(secondWords))]
		if free(repo, name) == nil {
			return name
		}
	}
	return name + "-" + strconv.Itoa(1000+rand.IntN(9000))
}

func hasBranch(repo, branch string) bool {
	_, err := git(repo, "show-ref", "--verify", "--quiet", "refs/heads/"+branch)
	return err == nil
}

// free says why a new worktree cannot be called name, or nil.
func free(repo, name string) error {
	if _, err := config.ReadWorktree(repo, name); err == nil {
		return fmt.Errorf("there is a worktree called %s already", name)
	}
	if hasBranch(repo, "kyro/"+name) {
		return fmt.Errorf("there is a branch kyro/%s already, which no worktree of Kyro's is on: pick another name", name)
	}
	if p := config.WorktreePath(repo, name); exists(p) {
		return fmt.Errorf("there is a folder %s already, which Kyro did not make: pick another name", p)
	}
	return nil
}

func exists(p string) bool {
	_, err := os.Lstat(p)
	return err == nil
}

// Opened is the worktree a session goes to work in.
type Opened struct {
	Tree Tree
	Root string // the folder in it that stands for the one it was opened from
	New  bool   // just made
	// LeftBehind are the files changed and not committed in the checkout a
	// new one was made from: they are not in it.
	LeftBehind []string
	Note       string // what else there is to say ("" for nothing)
}

// Open goes back into the worktree called name of the repository root is
// in, or makes it; with no name it makes one with a name of its own. Hooks
// and filters of the repository run, so root is trusted before.
func Open(root, name string) (Opened, error) {
	p, err := Find(root)
	if err != nil {
		return Opened{}, err
	}
	if name == "" {
		return Add(root, FreeName(p.Repo))
	}
	if err := CheckName(name); err != nil {
		return Opened{}, err
	}
	t, err := config.ReadWorktree(p.Repo, name)
	if err != nil {
		return Add(root, name)
	}
	o := Opened{Tree: t}
	switch {
	case !exists(t.Path) && !hasBranch(p.Repo, t.Branch):
		// Nothing is left of it but the record.
		git(p.Repo, "worktree", "remove", "--force", t.Path)
		t.Forget()
		o, err := Add(root, name)
		o.Note = "The worktree of that name was gone, its branch too, so this is a new one."
		return o, err
	case !exists(t.Path):
		// git still counts the folder that is gone as a worktree.
		git(p.Repo, "worktree", "remove", "--force", t.Path)
		if err := checkout(t, false); err != nil {
			return Opened{}, err
		}
		o.Note = "Its folder was gone: it is checked out again from " + t.Branch + ", with what was committed there."
	default:
		in, err := Find(t.Path)
		if err != nil || !t.Linked() || in.Repo != p.Repo {
			return Opened{}, fmt.Errorf("%s is no longer a worktree of this project: kyro worktree remove %s clears it away, or pick another name", t.Path, name)
		}
	}
	o.Root = t.Path
	if fi, err := os.Stat(filepath.Join(t.Path, p.Sub)); err == nil && fi.IsDir() {
		o.Root = filepath.Join(t.Path, p.Sub)
	}
	o.Tree = used(t, o.Root)
	return o, nil
}

// Check says why a new worktree called name cannot be made where root is, and
// changes nothing.
func Check(root, name string) (Place, error) {
	p, err := Find(root)
	if err != nil {
		return p, err
	}
	if err := CheckName(name); err != nil {
		return p, err
	}
	if p.Commit == "" {
		return p, errors.New("this project has no commit yet, and a worktree is cut from one: make a first commit")
	}
	if p.Sub != "." {
		if kind, _ := line(p.Top, "cat-file", "-t", p.Commit+":"+filepath.ToSlash(p.Sub)); kind != "tree" {
			return p, fmt.Errorf("the folder %s is not in the last commit, so it would not be in a worktree: commit it, or start in %s", filepath.ToSlash(p.Sub), p.Top)
		}
	}
	return p, free(p.Repo, name)
}

// Add makes the worktree called name on the new branch kyro/<name>, from
// the commit checked out where root is.
func Add(root, name string) (Opened, error) {
	// First, so its path is the one git and the system name it by.
	if err := os.MkdirAll(config.WorktreesDir(), 0o700); err != nil {
		return Opened{}, err
	}
	p, err := Check(root, name)
	if err != nil {
		return Opened{}, err
	}
	t := Tree{Name: name, Path: config.WorktreePath(p.Repo, name), From: p.Top, Repo: p.Repo,
		Branch: "kyro/" + name, Base: p.Branch, Commit: p.Commit, Created: time.Now().UTC().Truncate(time.Second)}
	// From inside a worktree of Kyro's: cut from its commit, and of the same
	// project.
	if in, _, ok := config.WorktreeAt(p.Top); ok {
		t.From = in.From
	}
	if err := checkout(t, true); err != nil {
		return Opened{}, err
	}
	o := Opened{New: true, Root: filepath.Join(t.Path, p.Sub)}
	if !exists(o.Root) { // left out by a sparse checkout
		o.Root = t.Path
	}
	o.Tree = used(t, o.Root)
	o.LeftBehind, _ = changed(p.Top)
	return o, nil
}

// used notes in t's record that a session works in its folder root.
func used(t Tree, root string) Tree {
	if !slices.Contains(t.Roots, root) {
		t.Roots = append(t.Roots, root)
		t.Save()
	}
	return t
}

// checkout makes t's folder, on a new branch or on its own, and writes its
// record; when that fails nothing is left of it.
func checkout(t Tree, newBranch bool) error {
	if err := os.MkdirAll(filepath.Dir(t.Path), 0o700); err != nil {
		return err
	}
	args := []string{"worktree", "add", t.Path, t.Branch}
	if newBranch {
		args = []string{"worktree", "add", "-b", t.Branch, t.Path, t.Commit}
	}
	_, err := gitFor(slowTimeout, t.Repo, args...)
	if err == nil {
		err = t.Save()
	}
	if err == nil {
		return nil
	}
	git(t.Repo, "worktree", "remove", "--force", t.Path)
	os.RemoveAll(t.Path)
	os.Remove(filepath.Dir(t.Path))
	if newBranch { // git keeps a branch that is checked out somewhere
		git(t.Repo, "branch", "-D", t.Branch)
	}
	return fmt.Errorf("the worktree was not made: %w", err)
}

// changed are the files of a checkout that are changed or new and not
// committed.
func changed(dir string) ([]string, error) {
	list, _, err := status(dir, false)
	return list, err
}

// NotCommitted is how many files of the checkout dir is in a new worktree
// would not have.
func NotCommitted(dir string) int {
	top, err := line(dir, "rev-parse", "--show-toplevel")
	if err != nil {
		return 0
	}
	list, _ := changed(filepath.FromSlash(top))
	return len(list)
}

// status are the files not committed, and with ignored the files and folders
// git ignores.
func status(dir string, ignored bool) (work, left []string, err error) {
	args := []string{"--no-optional-locks", "status", "--porcelain", "-z", "--no-renames", "--untracked-files=all"}
	if ignored {
		args = append(args, "--ignored=matching")
	}
	out, err := git(dir, args...)
	if err != nil {
		return nil, nil, err
	}
	for _, f := range files(out) {
		if len(f) < 4 {
			continue
		}
		if strings.HasPrefix(f, "!!") {
			left = append(left, f[3:])
		} else {
			work = append(work, f[3:])
		}
	}
	return work, left, nil
}

// State is the work a worktree holds.
type State struct {
	Gone    bool     // its folder is not there any more
	Files   []string // changed or new, not committed
	Ignored []string // files and folders git ignores in it, such as builds
	Commits int      // on its branch, not in the branch it was cut from
	Into    string   // that branch, or the commit when there is none
	Err     error    // git could not say
}

// Work says whether removing the worktree would lose anything; when git
// cannot say, it might.
func (s State) Work() bool { return len(s.Files) > 0 || s.Commits > 0 || s.Err != nil }

// Words say what the worktree holds: "3 files not committed and 2 commits
// not in main".
func (s State) Words() string {
	var parts []string
	if n := len(s.Files); n > 0 {
		parts = append(parts, count(n, "file")+" not committed")
	}
	if s.Commits > 0 {
		parts = append(parts, count(s.Commits, "commit")+" not in "+s.Into)
	}
	switch {
	case s.Err != nil:
		return "git cannot say what is in it (" + s.Err.Error() + ")"
	case len(parts) == 0:
		return "nothing that is not in " + s.Into
	}
	return strings.Join(parts, " and ")
}

// Describe says in one line how t stands, for a list.
func Describe(t Tree) string {
	s := Look(t)
	w := s.Words()
	if s.Gone {
		w += ", its folder is gone"
	}
	if len(Sessions(t)) > 0 {
		w += ", in use"
	}
	return w
}

func count(n int, word string) string {
	if n == 1 {
		return "1 " + word
	}
	return strconv.Itoa(n) + " " + word + "s"
}

// Look says what work t holds.
func Look(t Tree) State {
	s := State{Gone: !exists(t.Path), Into: t.Base}
	base := "refs/heads/" + t.Base
	if t.Base == "" || !hasBranch(t.Repo, t.Base) {
		base, s.Into = t.Commit, "the commit it was cut from"
	}
	// Its branch, and what is checked out in it when that is something else.
	var tips []string
	dir := t.Repo
	if hasBranch(t.Repo, t.Branch) {
		tips = append(tips, "refs/heads/"+t.Branch)
	}
	if !s.Gone {
		if !t.Linked() {
			s.Err = errors.New("it is no longer a worktree of its project")
			return s
		}
		if s.Files, s.Ignored, s.Err = status(t.Path, true); s.Err != nil {
			return s
		}
		tips, dir = append(tips, "HEAD"), t.Path
	}
	if len(tips) == 0 { // folder and branch are gone, or the whole project is
		return s
	}
	out, err := line(dir, append(append([]string{"rev-list", "--count"}, tips...), "--not", base)...)
	if err != nil {
		s.Err = err
		return s
	}
	s.Commits, s.Err = strconv.Atoi(out)
	return s
}

// checkoutOf is a checkout of the repository, as git lists it.
type checkoutOf struct {
	path, branch string
	locked       bool
}

func checkouts(repo string) ([]checkoutOf, error) {
	out, err := git(repo, "worktree", "list", "--porcelain")
	if err != nil {
		return nil, err
	}
	var list []checkoutOf
	for _, l := range strings.Split(out, "\n") {
		word, rest, _ := strings.Cut(strings.TrimRight(l, "\r"), " ")
		switch {
		case word == "worktree":
			list = append(list, checkoutOf{path: filepath.FromSlash(rest)})
		case len(list) == 0:
		case word == "branch":
			list[len(list)-1].branch = strings.TrimPrefix(rest, "refs/heads/")
		case word == "locked":
			list[len(list)-1].locked = true
		case word == "bare":
			list[len(list)-1].path = "" // nothing is checked out there
		}
	}
	return list, nil
}

// samePath compares two folders as the system does.
func samePath(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	if filepath.Clean(a) == filepath.Clean(b) {
		return true
	}
	fa, err1 := os.Stat(a)
	fb, err2 := os.Stat(b)
	return err1 == nil && err2 == nil && os.SameFile(fa, fb)
}

// Sessions are the other Kyro Code processes at work in t.
func Sessions(t Tree) []bg.Entry {
	var in []bg.Entry
	sessions, procs := bg.Clean()
	for _, e := range append(sessions, procs...) {
		if e.PID == os.Getpid() || e.Host != "" || e.Folder == "" {
			continue
		}
		if w, _, ok := config.WorktreeAt(e.Folder); ok && w.Name == t.Name && w.Repo == t.Repo {
			in = append(in, e)
		}
	}
	return in
}
