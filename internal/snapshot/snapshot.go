// Package snapshot keeps a hidden git copy of the project so any turn can be
// undone. It never touches the project's own .git.
package snapshot

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Store is one project's hidden snapshot repository.
type Store struct {
	root, dir string
	ok        bool
	mu        sync.Mutex
	// Reason says why snapshots are off, when they are.
	Reason string
}

// maxFiles is the most files a folder may hold for snapshots to stay quick.
const maxFiles = 30000

// tooBig counts files (skipping the usual heavy folders) and stops early.
func tooBig(root string) bool {
	n := 0
	skip := map[string]bool{".git": true, "node_modules": true, ".venv": true, "venv": true, "__pycache__": true, ".next": true, ".nuxt": true, ".cache": true, "target": true}
	errStop := errors.New("stop")
	err := filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if p != root && skip[d.Name()] {
				return filepath.SkipDir
			}
			return nil
		}
		n++
		if n > maxFiles {
			return errStop
		}
		return nil
	})
	return errors.Is(err, errStop)
}

// Entry is one snapshot.
type Entry struct {
	ID    string
	Label string
	When  time.Time
}

const excludes = `.git/
node_modules/
.venv/
venv/
__pycache__/
.next/
.nuxt/
.cache/
target/
*.log
.DS_Store
`

// Open prepares the store in dir for the project at root. If git is missing
// the store is unavailable and every call is a no-op.
func Open(root, dir string) *Store {
	s := &Store{root: root, dir: dir}
	if _, err := exec.LookPath("git"); err != nil {
		s.Reason = "git is not installed"
		return s
	}
	clean := filepath.Clean(root)
	if home, err := os.UserHomeDir(); (err == nil && filepath.Clean(home) == clean) || clean == "/" || clean == filepath.VolumeName(clean)+`\` {
		s.Reason = "this is the home folder or the top of the disk"
		return s
	}
	if tooBig(root) {
		s.Reason = fmt.Sprintf("the folder has more than %d files", maxFiles)
		return s
	}
	if _, err := os.Stat(filepath.Join(dir, "HEAD")); err != nil {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return s
		}
		if _, err := s.git("init", "-q"); err != nil {
			return s
		}
		s.git("config", "user.name", "kyro")
		s.git("config", "user.email", "kyro@localhost")
		s.git("config", "core.autocrlf", "false")
		s.git("config", "gc.auto", "0")
		os.MkdirAll(filepath.Join(dir, "info"), 0o700)
		os.WriteFile(filepath.Join(dir, "info", "exclude"), []byte(excludes), 0o600)
	}
	s.ok = true
	return s
}

// View is the store in dir as it is, for what only looks at it (kyro
// diff): nothing is made, and a folder that never had snapshots has none.
func View(root, dir string) *Store {
	s := &Store{root: root, dir: dir}
	if _, err := exec.LookPath("git"); err != nil {
		s.Reason = "git is not installed"
		return s
	}
	if _, err := os.Stat(filepath.Join(dir, "HEAD")); err != nil {
		s.Reason = "no snapshots were taken of this folder"
		return s
	}
	s.ok = true
	return s
}

// Available reports whether snapshots work here.
func (s *Store) Available() bool { return s != nil && s.ok }

// gitTimeout keeps a slow snapshot from ever holding up the work.
const gitTimeout = 15 * time.Second

func (s *Store) git(args ...string) (string, error) {
	return s.gitCtx(context.Background(), args...)
}

// gitCtx runs git, stopping when ctx ends (Esc) or after gitTimeout.
func (s *Store) gitCtx(parent context.Context, args ...string) (string, error) {
	out, err := s.gitRaw(parent, args...)
	return strings.TrimSpace(out), err
}

// gitRaw is gitCtx with the output exactly as git wrote it.
func (s *Store) gitRaw(parent context.Context, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(parent, gitTimeout)
	defer cancel()
	cmd := s.Git(ctx, args...)
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		if parent.Err() != nil {
			return "", parent.Err()
		}
		if ctx.Err() != nil {
			// Too slow for this folder: turn snapshots off for the session.
			s.ok = false
			s.Reason = "snapshots took too long in this folder"
			return "", errors.New(s.Reason)
		}
		return "", errors.New(strings.TrimSpace(errb.String()))
	}
	return out.String(), nil
}

// Git is a git command on the store, not started. Run on its own it has no
// time limit but ctx's, and being slow never turns snapshots off: it is for
// what only looks (/diff).
func (s *Store) Git(ctx context.Context, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, "git", append([]string{"--git-dir=" + s.dir, "--work-tree=" + s.root}, args...)...)
	cmd.Dir = s.root
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GIT_CONFIG_NOSYSTEM=1")
	return cmd
}

// CopyIndex copies the store's index, which knows the files as of the last
// snapshot, to the file to: a command that reads the files as they are now
// works on the copy (GIT_INDEX_FILE) and never holds up a snapshot.
func (s *Store) CopyIndex(to string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	from := filepath.Join(s.dir, "index")
	st, err := os.Stat(from)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	b, err := os.ReadFile(from)
	if err != nil {
		return err
	}
	if err := os.WriteFile(to, b, 0o600); err != nil {
		return err
	}
	// Git reads a file again when it is no older than the index. A copy with
	// a time of its own would hide an edit of the same size made in the
	// second of the snapshot.
	return os.Chtimes(to, st.ModTime(), st.ModTime())
}

// Objects is the folder the store keeps its contents in.
func (s *Store) Objects() string { return filepath.Join(s.dir, "objects") }

// Tree returns an id for the current content of the project ("" if unknown).
func (s *Store) Tree() string { return s.TreeCtx(context.Background()) }

// TreeCtx is Tree that stops when ctx ends.
func (s *Store) TreeCtx(ctx context.Context) string {
	if !s.Available() {
		return ""
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.ok {
		return ""
	}
	if _, err := s.gitCtx(ctx, "add", "-A", "--ignore-errors", "."); err != nil {
		return ""
	}
	t, err := s.gitCtx(ctx, "write-tree")
	if err != nil {
		return ""
	}
	return t
}

// Take records the current files with a label and returns the snapshot id.
func (s *Store) Take(ctx context.Context, label string) (string, error) {
	if !s.Available() {
		return "", errors.New("snapshots need git")
	}
	tree := s.TreeCtx(ctx)
	if tree == "" {
		return "", errors.New("could not read the project files")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	args := []string{"commit-tree", tree, "-m", label}
	if head, err := s.git("rev-parse", "-q", "--verify", "HEAD"); err == nil && head != "" {
		args = append(args, "-p", head)
	}
	id, err := s.git(args...)
	if err != nil {
		return "", err
	}
	if _, err := s.git("update-ref", "HEAD", id); err != nil {
		return "", err
	}
	return id, nil
}

// List returns snapshots, newest first.
func (s *Store) List(n int) []Entry {
	if !s.Available() {
		return nil
	}
	out, err := s.git("log", "-n", itoa(n), "--format=%H%x09%ct%x09%s", "HEAD")
	if err != nil || out == "" {
		return nil
	}
	var es []Entry
	for _, l := range strings.Split(out, "\n") {
		p := strings.SplitN(l, "\t", 3)
		if len(p) != 3 {
			continue
		}
		var sec int64
		for _, c := range p[1] {
			sec = sec*10 + int64(c-'0')
		}
		es = append(es, Entry{ID: p[0], When: time.Unix(sec, 0), Label: p[2]})
	}
	return es
}

// Restore puts the project's files back as they were in snapshot id:
// changed files get their old content, files created since are removed.
func (s *Store) Restore(id string) (restored int, removed int, err error) {
	if !s.Available() {
		return 0, 0, errors.New("snapshots need git")
	}
	now := s.Tree()
	s.mu.Lock()
	defer s.mu.Unlock()
	// -z gives the names exactly; otherwise git quotes names with accents,
	// other scripts or quote marks, and those files are never found.
	thenFiles, err := s.git("ls-tree", "-r", "-z", "--name-only", id)
	if err != nil {
		return 0, 0, err
	}
	nowFiles, _ := s.git("ls-tree", "-r", "-z", "--name-only", now)
	keep := map[string]bool{}
	for _, f := range strings.Split(thenFiles, "\x00") {
		if f != "" {
			keep[f] = true
		}
	}
	for _, f := range strings.Split(nowFiles, "\x00") {
		if f != "" && !keep[f] {
			if os.Remove(filepath.Join(s.root, filepath.FromSlash(f))) == nil {
				removed++
			}
		}
	}
	diff, _ := s.git("diff", "-z", "--name-only", now, id)
	for _, f := range strings.Split(diff, "\x00") {
		if f != "" {
			restored++
		}
	}
	restored -= removed
	if _, err := s.git("checkout", id, "--", "."); err != nil {
		return restored, removed, err
	}
	return max(restored, 0), removed, nil
}

func itoa(n int) string {
	if n <= 0 {
		return "20"
	}
	var b []byte
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	return string(b)
}

// Change is one file that differs from a snapshot.
type Change struct {
	Path           string // relative to the project
	Added, Removed int    // lines; both 0 for a binary file
	Binary         bool
}

// Changes lists the files that differ now from snapshot id, with their
// line counts, in path order. Changes made by any means count: edits,
// commands, generated files.
func (s *Store) Changes(ctx context.Context, id string) ([]Change, error) {
	cs, _, err := s.ChangesTo(ctx, id)
	return cs, err
}

// ChangesTo is Changes with the tree of the files as they are now, which it
// compared with.
func (s *Store) ChangesTo(ctx context.Context, id string) (cs []Change, tree string, err error) {
	if !s.Available() || id == "" {
		return nil, "", errors.New("no snapshot")
	}
	tree = s.TreeCtx(ctx)
	if tree == "" {
		return nil, "", errors.New("could not read the project files")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	out, err := s.gitCtx(ctx, "diff", "--numstat", "--no-renames", id, tree)
	if err != nil {
		return nil, "", err
	}
	for _, l := range strings.Split(out, "\n") {
		p := strings.SplitN(l, "\t", 3)
		if len(p) != 3 {
			continue
		}
		c := Change{Path: p[2]}
		if p[0] == "-" && p[1] == "-" {
			c.Binary = true
		} else {
			c.Added, c.Removed = atoi(p[0]), atoi(p[1])
		}
		cs = append(cs, c)
	}
	return cs, tree, nil
}

// Paths is what Diff looks at.
var Paths = []string{".", ":(exclude).kyro/plans", ":(exclude).kyro/checks", ":(exclude).kyro/settings.local.json"}

// Diff is the patch from from (a snapshot or a tree id) to the files as
// they are now: every change made since, by any means, and nothing that was
// already there. Kyro's plans and check scripts (.kyro/plans/ and
// .kyro/checks/) are left out: they describe the change and are not part of
// it. So is .kyro/settings.local.json, the user's own rules for this
// machine, which Kyro writes when the user always allows something. The
// rest of .kyro/, such as the project's commands, skills and shared
// settings, is the project's own and stays in. Every file is named a/X and
// b/X whatever prefixes the user's own git settings ask for.
func (s *Store) Diff(ctx context.Context, from string) (string, error) {
	if !s.Available() || from == "" {
		return "", errors.New("no snapshot")
	}
	tree := s.TreeCtx(ctx)
	if tree == "" {
		return "", errors.New("could not read the project files")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.gitRaw(ctx, append([]string{"diff", "--no-renames", "--no-color", "--no-ext-diff", "--no-textconv", "--src-prefix=a/", "--dst-prefix=b/", from, tree, "--"}, Paths...)...)
}

func atoi(s string) int {
	n := 0
	for _, c := range s {
		if c < '0' || c > '9' {
			return n
		}
		n = n*10 + int(c-'0')
	}
	return n
}
