// Package snapshot keeps a hidden git copy of the project so any turn can be
// undone. It never touches the project's own .git.
package snapshot

import (
	"bytes"
	"errors"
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

// Available reports whether snapshots work here.
func (s *Store) Available() bool { return s != nil && s.ok }

func (s *Store) git(args ...string) (string, error) {
	cmd := exec.Command("git", append([]string{"--git-dir=" + s.dir, "--work-tree=" + s.root}, args...)...)
	cmd.Dir = s.root
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GIT_CONFIG_NOSYSTEM=1")
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		return "", errors.New(strings.TrimSpace(errb.String()))
	}
	return strings.TrimSpace(out.String()), nil
}

// Tree returns an id for the current content of the project ("" if unknown).
func (s *Store) Tree() string {
	if !s.Available() {
		return ""
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := s.git("add", "-A", "--ignore-errors", "."); err != nil {
		return ""
	}
	t, err := s.git("write-tree")
	if err != nil {
		return ""
	}
	return t
}

// Take records the current files with a label and returns the snapshot id.
func (s *Store) Take(label string) (string, error) {
	if !s.Available() {
		return "", errors.New("snapshots need git")
	}
	tree := s.Tree()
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
	thenFiles, err := s.git("ls-tree", "-r", "--name-only", id)
	if err != nil {
		return 0, 0, err
	}
	nowFiles, _ := s.git("ls-tree", "-r", "--name-only", now)
	keep := map[string]bool{}
	for _, f := range strings.Split(thenFiles, "\n") {
		if f != "" {
			keep[f] = true
		}
	}
	for _, f := range strings.Split(nowFiles, "\n") {
		if f != "" && !keep[f] {
			if os.Remove(filepath.Join(s.root, filepath.FromSlash(f))) == nil {
				removed++
			}
		}
	}
	diff, _ := s.git("diff", "--name-only", now, id)
	if diff != "" {
		restored = len(strings.Split(diff, "\n")) - removed
	}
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
