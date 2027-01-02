// Package snapshot keeps a hidden git copy of the project so any turn can be
// undone. It never touches the project's own .git.
package snapshot

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/fnv"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Store is one project's hidden snapshot repository.
type Store struct {
	root, dir string
	ok        bool
	mu        sync.Mutex
	// Reason says why snapshots are off, when they are.
	Reason string

	// fp is what the files looked like when git last read them, with the
	// tree it gave: while they look the same, that tree stands and git is
	// not run. trees is the tree of each snapshot taken in this process, so
	// the changes to one are known to be none without a diff.
	fp     *fingerprint
	trees  map[string]string
	spawns atomic.Int64

	// opts are the user's own leave-outs (OpenWith): skip the folders a
	// walk leaves out whole besides skipDirs, maxFile the size above which
	// a file is left out (0: none).
	skip    folderSkip
	maxFile int64
}

// Options are what the user's settings leave out of the snapshots
// (snapshot_exclude, snapshot_max_file_mb), for a folder whose files are
// not all worth keeping, such as the kyro-agent service's shared workspace
// with its uploads (review S3: every turn's snapshot kept each zip once
// more, forever).
type Options struct {
	// Exclude are more patterns in gitignore's form, added to the store's
	// own excludes. A folder named whole ("uploads/", or "/uploads/" for
	// the one at the top) is not walked either, nor counted.
	Exclude []string
	// MaxFile leaves out every file larger than this many bytes (0: none).
	// One already in an earlier snapshot keeps its content from then.
	MaxFile int64
}

// folderSkip are folders a walk leaves out whole: by name at any depth,
// or only at the top.
type folderSkip struct{ any, top map[string]bool }

func (f folderSkip) skips(root, p, name string) bool {
	if p == root {
		return false
	}
	if skipDirs[name] || f.any[name] {
		return true
	}
	return f.top[name] && filepath.Dir(p) == root
}

// skipOf are the folders of patterns that name a folder whole, with no
// wildcard: "name/" anywhere, "/name/" at the top.
func skipOf(patterns []string) folderSkip {
	f := folderSkip{any: map[string]bool{}, top: map[string]bool{}}
	for _, p := range patterns {
		if !strings.HasSuffix(p, "/") || strings.ContainsAny(p, "*?[]\\!") {
			continue
		}
		name := strings.Trim(p, "/")
		if name == "" || strings.Contains(name, "/") || name == "." || name == ".." {
			continue
		}
		if strings.HasPrefix(p, "/") {
			f.top[name] = true
		} else {
			f.any[name] = true
		}
	}
	return f
}

// maxFiles is the most files a folder may hold for snapshots to stay quick.
const maxFiles = 30000

// skipDirs are the folders a walk of the project leaves out whole: the
// heavy ones the store's excludes name.
var skipDirs = map[string]bool{".git": true, "node_modules": true, ".venv": true, "venv": true, "__pycache__": true, ".next": true, ".nuxt": true, ".cache": true, "target": true}

// tooBig counts files (skipping the usual heavy folders and skip's) and
// stops early.
func tooBig(root string, skip folderSkip) bool {
	n := 0
	errStop := errors.New("stop")
	err := filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if skip.skips(root, p, d.Name()) {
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

// storeConfig is the store's own settings, added to the config git init
// wrote: who takes the snapshots, files kept byte for byte, and no
// housekeeping of its own.
const storeConfig = `[user]
	name = kyro
	email = kyro@localhost
[core]
	autocrlf = false
[gc]
	auto = 0
`

// Open prepares the store in dir for the project at root. If git is missing
// the store is unavailable and every call is a no-op.
func Open(root, dir string) *Store { return OpenWith(root, dir, Options{}) }

// OpenWith is Open with the user's leave-outs (Options).
func OpenWith(root, dir string, o Options) *Store {
	s := &Store{root: root, dir: dir, skip: skipOf(o.Exclude), maxFile: max(o.MaxFile, 0)}
	if _, err := exec.LookPath("git"); err != nil {
		s.Reason = "git is not installed"
		return s
	}
	clean := filepath.Clean(root)
	if home, err := os.UserHomeDir(); (err == nil && filepath.Clean(home) == clean) || clean == "/" || clean == filepath.VolumeName(clean)+`\` {
		s.Reason = "this is the home folder or the top of the disk"
		return s
	}
	if tooBig(root, s.skip) {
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
		// The settings go into the config file as git would write them:
		// four git config runs took 100 ms on a folder's first use.
		if f, err := os.OpenFile(filepath.Join(dir, "config"), os.O_APPEND|os.O_WRONLY, 0o600); err == nil {
			_, err = f.WriteString(storeConfig)
			if f.Close() != nil || err != nil {
				s.configByGit()
			}
		} else {
			s.configByGit()
		}
		os.MkdirAll(filepath.Join(dir, "info"), 0o700)
	}
	// The excludes with the user's own, written again when they changed (an
	// earlier store has the ones of its day).
	want := excludes
	if len(o.Exclude) > 0 {
		want += "# the user's own (snapshot_exclude)\n" + strings.Join(o.Exclude, "\n") + "\n"
	}
	if b, err := os.ReadFile(filepath.Join(dir, "info", "exclude")); err != nil || string(b) != want {
		os.MkdirAll(filepath.Join(dir, "info"), 0o700)
		os.WriteFile(filepath.Join(dir, "info", "exclude"), []byte(want), 0o600)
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

// configByGit sets the store's settings one by one, when the config file
// could not be written.
func (s *Store) configByGit() {
	s.git("config", "user.name", "kyro")
	s.git("config", "user.email", "kyro@localhost")
	s.git("config", "core.autocrlf", "false")
	s.git("config", "gc.auto", "0")
}

// Available reports whether snapshots work here.
func (s *Store) Available() bool { return s != nil && s.ok }

// Spawns is how many times the store ran git, for measurements and tests.
func (s *Store) Spawns() int64 { return s.spawns.Load() }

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
	s.spawns.Add(1)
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

// TreeCtx is Tree that stops when ctx ends. The files are walked first:
// while every file has the size, time and mode it had when git last read
// them, the tree git gave then stands, and git (add -A and write-tree, two
// processes) is not run.
func (s *Store) TreeCtx(ctx context.Context) string {
	if !s.Available() {
		return ""
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.ok {
		return ""
	}
	fp, same := s.walk(s.fp)
	if same {
		return s.fp.tree
	}
	s.fp = nil
	if err := s.add(ctx, fp.big); err != nil {
		return ""
	}
	t, err := s.gitCtx(ctx, "write-tree")
	if err != nil {
		return ""
	}
	fp.tree = t
	s.fp = &fp
	return t
}

// raceWindow is how close to a walk a file's write may be for its size
// and time alone to prove it unchanged: on a filesystem that keeps times
// to the second, a write that soon after the one before can share both
// with it, so such a file is known by its content (as git knows a racy
// file).
const raceWindow = 2 * time.Second

// fingerprint is what the project's files looked like at one walk: the
// hash of every file's path, size, time and mode in walk order, the
// content hashes of the files written within raceWindow of the walk, and
// the tree git gave for them.
type fingerprint struct {
	hash uint64
	at   time.Time
	racy map[string][sha256.Size]byte
	tree string
	big  []string // the files larger than the store's maxFile, left out
}

// add stages the project's files for a snapshot: all of them but the store's
// excludes and big, the files over the size limit (their paths, slashed,
// relative to the root), which go to git as pathspecs it leaves out.
func (s *Store) add(ctx context.Context, big []string) error {
	if len(big) == 0 {
		_, err := s.gitCtx(ctx, "add", "-A", "--ignore-errors", ".")
		return err
	}
	f, err := os.CreateTemp(s.dir, "bigfiles-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	var b strings.Builder
	b.WriteString(".\x00")
	for _, p := range big {
		b.WriteString(":(exclude,literal)" + p + "\x00")
	}
	_, err = f.WriteString(b.String())
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	_, err = s.gitCtx(ctx, "add", "-A", "--ignore-errors", "--pathspec-from-file="+f.Name(), "--pathspec-file-nul")
	return err
}

// racyAt reports whether a file written at mt was written within
// raceWindow of a walk at at.
func racyAt(mt, at time.Time) bool { return !mt.Before(at.Add(-raceWindow)) }

// walk reads every file's size, time and mode (skipping the heavy folders,
// as the store's excludes do) and says whether they are all as prev saw
// them. The mode is in because git keeps it: a file made executable is a
// change to the tree with no change to its size or time. A file written
// within raceWindow of either walk is read whole and known by its content.
// Anything that cannot be read counts as changed.
func (s *Store) walk(prev *fingerprint) (fp fingerprint, same bool) {
	fp = fingerprint{at: time.Now()}
	same = prev != nil
	h := fnv.New64a()
	var num [20]byte
	filepath.WalkDir(s.root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			same = false
			return nil
		}
		if d.IsDir() {
			if s.skip.skips(s.root, p, d.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		fi, err := d.Info()
		if err != nil {
			same = false
			return nil
		}
		rel := strings.TrimLeft(strings.TrimPrefix(p, s.root), `\/`)
		if s.maxFile > 0 && fi.Mode().IsRegular() && fi.Size() > s.maxFile {
			fp.big = append(fp.big, filepath.ToSlash(rel))
		}
		mt := fi.ModTime()
		io.WriteString(h, rel)
		binary.LittleEndian.PutUint64(num[:8], uint64(fi.Size()))
		binary.LittleEndian.PutUint64(num[8:16], uint64(mt.UnixNano()))
		binary.LittleEndian.PutUint32(num[16:], uint32(fi.Mode()))
		h.Write(num[:])
		wasRacy := prev != nil && racyAt(mt, prev.at)
		if wasRacy || racyAt(mt, fp.at) {
			sum, ok := fileSum(p)
			if !ok {
				same = false
				return nil
			}
			if wasRacy {
				if was, had := prev.racy[rel]; !had || was != sum {
					same = false
				}
			}
			if racyAt(mt, fp.at) {
				if fp.racy == nil {
					fp.racy = map[string][sha256.Size]byte{}
				}
				fp.racy[rel] = sum
			}
		}
		return nil
	})
	fp.hash = h.Sum64()
	if prev == nil || fp.hash != prev.hash {
		same = false
	}
	return fp, same
}

// fileSum is the SHA-256 of a file's content.
func fileSum(p string) (sum [sha256.Size]byte, ok bool) {
	f, err := os.Open(p)
	if err != nil {
		return sum, false
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return sum, false
	}
	copy(sum[:], h.Sum(nil))
	return sum, true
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
	if head := s.head(); head != "" {
		args = append(args, "-p", head)
	}
	id, err := s.git(args...)
	if err != nil {
		return "", err
	}
	if _, err := s.git("update-ref", "HEAD", id); err != nil {
		return "", err
	}
	if s.trees == nil {
		s.trees = map[string]string{}
	}
	s.trees[id] = tree
	return id, nil
}

// head is the snapshot HEAD names ("" before the first), read from the
// store's own files: HEAD, the branch's file, or packed-refs. When they
// cannot be read as git writes them, git says.
func (s *Store) head() string {
	b, err := os.ReadFile(filepath.Join(s.dir, "HEAD"))
	if err != nil {
		return s.headByGit()
	}
	ref := strings.TrimSpace(string(b))
	if isObjectID(ref) {
		return ref
	}
	ref, ok := strings.CutPrefix(ref, "ref: ")
	if !ok || strings.Contains(ref, "..") {
		return s.headByGit()
	}
	b, err = os.ReadFile(filepath.Join(s.dir, filepath.FromSlash(ref)))
	if err == nil {
		if id := strings.TrimSpace(string(b)); isObjectID(id) {
			return id
		}
		return s.headByGit()
	}
	if !errors.Is(err, os.ErrNotExist) {
		return s.headByGit()
	}
	packed, err := os.ReadFile(filepath.Join(s.dir, "packed-refs"))
	if errors.Is(err, os.ErrNotExist) {
		return "" // no snapshot yet
	}
	if err != nil {
		return s.headByGit()
	}
	for _, l := range strings.Split(string(packed), "\n") {
		id, name, ok := strings.Cut(strings.TrimSpace(l), " ")
		if ok && name == ref && isObjectID(id) {
			return id
		}
	}
	return ""
}

// headByGit asks git for the snapshot HEAD names.
func (s *Store) headByGit() string {
	head, err := s.git("rev-parse", "-q", "--verify", "HEAD")
	if err != nil {
		return ""
	}
	return head
}

// isObjectID reports whether s is a git object id in hex.
func isObjectID(s string) bool {
	if len(s) != 40 && len(s) != 64 {
		return false
	}
	for _, c := range s {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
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
	if s.trees[id] == tree {
		return nil, tree, nil // the files are as the snapshot has them: nothing to compare
	}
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

// The most lines a file's change, and the most bytes the file, may have
// for ChangePatch to give its lines; a larger one (a data file, a bundle)
// is given as one of unknown size.
const (
	changeLines = 5000
	changeBytes = 1 << 20
)

// ChangePatch is Diff for a record of what changed, file by file: a file
// too big to read line by line, or binary, is in it as a binary file is
// ("Binary files ... differ"), so only the small ones' lines are read and
// held. A file it made or deleted says so as in Diff.
func (s *Store) ChangePatch(ctx context.Context, from string) (string, error) {
	if !s.Available() || from == "" {
		return "", errors.New("no snapshot")
	}
	tree := s.TreeCtx(ctx)
	if tree == "" {
		return "", errors.New("could not read the project files")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if from == tree || s.trees[from] == tree {
		return "", nil
	}
	stat, err := s.gitRaw(ctx, append([]string{"diff", "--numstat", "--summary", "--no-renames", from, tree, "--"}, Paths...)...)
	if err != nil {
		return "", err
	}
	var big []string
	mode := map[string]string{} // "new" or "deleted", by path
	for _, l := range strings.Split(stat, "\n") {
		for _, m := range []struct{ word, mode string }{{" create mode ", "new"}, {" delete mode ", "deleted"}} {
			if rest, ok := strings.CutPrefix(l, m.word); ok {
				if _, p, ok := strings.Cut(rest, " "); ok {
					mode[unquotePath(p)] = m.mode
				}
			}
		}
		f := strings.SplitN(l, "\t", 3)
		if len(f) != 3 {
			continue
		}
		p := unquotePath(f[2])
		fi, err := os.Stat(filepath.Join(s.root, filepath.FromSlash(p)))
		if f[0] == "-" || atoi(f[0])+atoi(f[1]) > changeLines || err == nil && fi.Size() > changeBytes {
			big = append(big, p)
		}
	}
	args := append([]string{"diff", "--no-renames", "--no-color", "--no-ext-diff", "--no-textconv", "--src-prefix=a/", "--dst-prefix=b/", from, tree, "--"}, Paths...)
	for _, p := range big {
		args = append(args, ":(exclude,literal)"+p)
	}
	patch, err := s.gitRaw(ctx, args...)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	b.WriteString(patch)
	for _, p := range big {
		q := strconv.Quote(p)
		fmt.Fprintf(&b, "diff --git %s %s\n", strconv.Quote("a/"+p), strconv.Quote("b/"+p))
		if m := mode[p]; m != "" {
			fmt.Fprintf(&b, "%s file mode 100644\n", m)
		}
		fmt.Fprintf(&b, "Binary files %s and %s differ\n", q, q)
	}
	return b.String(), nil
}

// unquotePath is a path as git diff writes it, in quotes with escapes when
// it holds unusual characters, as it is.
func unquotePath(p string) string {
	if strings.HasPrefix(p, `"`) {
		if u, err := strconv.Unquote(p); err == nil {
			return u
		}
	}
	return p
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
