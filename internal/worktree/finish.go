package worktree

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/config"
)

// ErrNothing: the worktree has nothing to merge.
var ErrNothing = errors.New("there is nothing to merge")

// Merge is a merge of a worktree that can be made.
type Merge struct {
	Tree     Tree
	Checkout string // the folder that has the branch it goes into checked out
	State    State
}

// Conflict is a merge that was not made because both sides changed the same
// lines of Files.
type Conflict struct {
	Tree  Tree
	Files []string
}

func (c *Conflict) Error() string {
	return fmt.Sprintf("%s and %s changed the same lines in %s. Nothing was merged and nothing in the project folder changed; the work is still on %s. Merge %s into the worktree, settle it there, and merge again",
		c.Tree.Branch, c.Tree.Base, Names(c.Files), c.Tree.Branch, c.Tree.Base)
}

// Names are the first few of files, and how many more there are.
func Names(files []string) string {
	const most = 4
	if len(files) <= most {
		return strings.Join(files, ", ")
	}
	return strings.Join(files[:most-1], ", ") + " and " + fmt.Sprint(len(files)-most+1) + " more"
}

// CanMerge says what merging t into the branch it was cut from would do, or
// why it cannot be done now. Nothing is changed.
func CanMerge(t Tree) (Merge, error) {
	m := Merge{Tree: t, State: Look(t)}
	if m.State.Err != nil {
		return m, m.State.Err
	}
	if t.Base == "" {
		return m, fmt.Errorf("it was cut from a commit with no branch, so there is none to merge into: git merge %s does it where you want it", t.Branch)
	}
	if !hasBranch(t.Repo, t.Base) {
		return m, fmt.Errorf("the branch it was cut from, %s, is gone: git merge %s does it where you want it", t.Base, t.Branch)
	}
	if !hasBranch(t.Repo, t.Branch) {
		return m, fmt.Errorf("its branch %s is gone", t.Branch)
	}
	if !m.State.Gone {
		if on, _ := line(t.Path, "symbolic-ref", "-q", "--short", "HEAD"); on != t.Branch {
			if on == "" {
				on = "no branch"
			}
			return m, fmt.Errorf("the worktree is on %s, not on its own branch %s: git switch %s in it first", on, t.Branch, t.Branch)
		}
	}
	if !m.State.Work() {
		return m, ErrNothing
	}
	list, err := checkouts(t.Repo)
	if err != nil {
		return m, err
	}
	for _, c := range list {
		if c.branch == t.Base && c.path != "" && exists(c.path) {
			m.Checkout = filepath.Clean(c.path)
		}
	}
	if m.Checkout == "" {
		return m, fmt.Errorf("no folder has %s checked out, and a merge needs one: git switch %s in %s first", t.Base, t.Base, t.From)
	}
	return m, m.clean()
}

// clean refuses a checkout with anything not committed.
func (m Merge) clean() error {
	left, err := changed(m.Checkout)
	if err != nil {
		return err
	}
	if len(left) > 0 {
		return fmt.Errorf("%s, where %s is checked out, has %s not committed (%s): commit or put them away first", m.Checkout, m.Tree.Base, count(len(left), "file"), Names(left))
	}
	return nil
}

// Commit commits everything not committed in the worktree on its branch.
func Commit(t Tree, message string) error {
	if strings.TrimSpace(message) == "" {
		return errors.New("a commit needs a message")
	}
	if _, err := gitFor(slowTimeout, t.Path, "add", "-A"); err != nil {
		return err
	}
	_, err := gitFor(slowTimeout, t.Path, "commit", "-m", message)
	return err
}

// tryMerge asks git first whether a merge has conflicts, without touching a
// checkout; a git before 2.38 cannot say, and the merge itself finds out.
var tryMerge = true

// Do merges what is committed on the worktree's branch. A merge that cannot
// be made whole is taken back: the checkout is then as it was.
func (m Merge) Do() error {
	t := m.Tree
	if err := m.clean(); err != nil {
		return err
	}
	if on, _ := line(m.Checkout, "symbolic-ref", "-q", "--short", "HEAD"); on != t.Base {
		return fmt.Errorf("%s has another branch checked out now, not %s", m.Checkout, t.Base)
	}
	branch := "refs/heads/" + t.Branch
	if tryMerge {
		out, err := gitFor(slowTimeout, t.Repo, "merge-tree", "--write-tree", "--name-only", "--no-messages", "refs/heads/"+t.Base, branch)
		var exit *exec.ExitError
		if errors.As(err, &exit) && exit.ExitCode() == 1 {
			lines := strings.Split(strings.TrimSpace(out), "\n")
			return &Conflict{Tree: t, Files: lines[min(1, len(lines)):]}
		}
	}
	before, err := line(m.Checkout, "rev-parse", "HEAD")
	if err != nil {
		return err
	}
	_, err = gitFor(slowTimeout, m.Checkout, "merge", "--no-edit", "--commit", "--no-squash", branch)
	if err == nil {
		if _, err = git(m.Checkout, "merge-base", "--is-ancestor", branch, "HEAD"); err == nil {
			return nil
		}
		err = errors.New("git did not finish the merge")
	}
	out, _ := git(m.Checkout, "diff", "--name-only", "--diff-filter=U", "-z")
	conflicts := files(out)
	if _, merr := git(m.Checkout, "rev-parse", "-q", "--verify", "MERGE_HEAD"); merr == nil {
		if _, aerr := gitFor(slowTimeout, m.Checkout, "merge", "--abort"); aerr != nil {
			return fmt.Errorf("the merge failed (%v) and git could not take it back (%v): git status in %s says where it stands", err, aerr, m.Checkout)
		}
	}
	if now, _ := line(m.Checkout, "rev-parse", "HEAD"); now != before {
		return fmt.Errorf("the merge failed (%v), and %s is no longer at the commit it was: git log there says what happened", err, m.Checkout)
	}
	if len(conflicts) > 0 {
		return &Conflict{Tree: t, Files: conflicts}
	}
	return fmt.Errorf("nothing was merged: %w", err)
}

// moveTries is how often a folder something has open is tried again: a
// virus scanner lets go of a file within a second or so.
var moveTries = 10

// Remove removes the worktree: its folder, its branch, git's entry for it
// and Kyro's record. One with work that is nowhere else is refused with
// ErrWork unless lose says it may go. When its folder cannot go (on Windows
// a program has a file of it open), nothing is removed. The note says what
// was left behind, if anything was.
func Remove(t Tree, lose bool) (note string, err error) {
	st := Look(t)
	if st.Work() && !lose {
		return "", fmt.Errorf("%w: %s", ErrWork, st.Words())
	}
	repo := exists(t.Repo)
	if repo {
		list, err := checkouts(t.Repo)
		if err != nil {
			return "", err
		}
		for _, c := range list {
			if c.locked && (samePath(c.path, t.Path) || filepath.Clean(c.path) == t.Path) {
				return "", fmt.Errorf("it is locked: git worktree unlock %s first", t.Path)
			}
		}
	}
	// The folder goes aside in one step, so either all of it can go or
	// nothing is touched.
	aside := filepath.Join(filepath.Dir(t.Path), "."+t.Name+".removing")
	if !st.Gone {
		if wd, err := os.Getwd(); err == nil && within(t.Path, wd) {
			os.Chdir(filepath.Dir(t.Path)) // Windows keeps a folder a process is in
		}
		if runtime.GOOS == "windows" {
			git(t.Path, "fsmonitor--daemon", "stop") // git's own watcher keeps the folder open
		}
		os.RemoveAll(aside)
		err := os.Rename(t.Path, aside)
		for i := 1; err != nil && i < moveTries; i++ {
			time.Sleep(150 * time.Millisecond)
			err = os.Rename(t.Path, aside)
		}
		if err != nil {
			return "", fmt.Errorf("nothing was removed: a program has a file or a terminal open in %s (%v). Close it and try again", t.Path, plainErr(err))
		}
	}
	if repo {
		if _, err := git(t.Repo, "worktree", "remove", "--force", t.Path); err != nil && listed(t) {
			if !st.Gone {
				os.Rename(aside, t.Path)
			}
			return "", fmt.Errorf("nothing was removed: %w", err)
		}
	}
	var left []string
	if !st.Gone {
		err := os.RemoveAll(aside)
		for i := 1; err != nil && i < moveTries; i++ {
			time.Sleep(150 * time.Millisecond)
			err = os.RemoveAll(aside)
		}
		if err != nil {
			left = append(left, "some files could not be deleted and are still in "+aside)
		}
	}
	if repo && hasBranch(t.Repo, t.Branch) {
		if _, err := git(t.Repo, "branch", "-D", t.Branch); err != nil {
			left = append(left, "its branch "+t.Branch+" stayed ("+err.Error()+")")
		}
	}
	for _, r := range append([]string{t.Path}, t.Roots...) {
		if within(t.Path, r) {
			config.DropWorktreeData(r)
		}
	}
	os.Remove(filepath.Dir(t.Path)) // gone with its last worktree
	if err := t.Forget(); err != nil {
		left = append(left, "its record could not be deleted ("+plainErr(err).Error()+")")
	}
	return strings.Join(left, "; "), nil
}

// plainErr is a file error without the paths, which the text around it names.
func plainErr(err error) error {
	var le *os.LinkError
	var pe *os.PathError
	switch {
	case errors.As(err, &le):
		return le.Err
	case errors.As(err, &pe):
		return pe.Err
	}
	return err
}

// listed says whether git still counts t as a worktree.
func listed(t Tree) bool {
	list, err := checkouts(t.Repo)
	if err != nil {
		return true
	}
	for _, c := range list {
		if filepath.Clean(c.path) == t.Path || samePath(c.path, t.Path) {
			return true
		}
	}
	return false
}

// within says whether p is dir or in it.
func within(dir, p string) bool {
	rel, err := filepath.Rel(dir, p)
	return err == nil && filepath.IsLocal(rel)
}
