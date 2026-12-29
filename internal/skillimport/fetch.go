package skillimport

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// A stage is one fetch: a new, empty quarantine folder <plugins>/.add-x
// with what was fetched in src/. Nothing in it runs.
type stage struct {
	e    *Engine
	ctx  context.Context
	dir  string // the quarantine folder
	src  string // dir/src: the git work tree, the unpacked archive, the copy
	link Link

	kind, source string // for the record
	ref, path    string // as asked, and the folder inside the source
	top          string // the part of path that is the stage's own (a copied folder's name, npm's package/)
	commit       string
	digest       string // a folder copied here: its files' sha256 (Plan.Identity)
	date         time.Time
	version      string // npm: the version taken

	git        bool
	local      bool                 // git: the repository is a folder here
	tree       map[string]treeEntry // git: every file of the commit, by path from the repository's root
	checked    map[string]bool      // git: the files checked out so far
	links      int                  // links and submodules left out
	checkedOut bool

	mu     sync.Mutex
	reason string // why the watchdog stopped git ("E7", "E8")
}

// treeEntry is a file of the commit: its mode only. Its size is not
// asked for (ls-tree -l would fetch every blob); what is checked out is
// measured instead (checkSize).
type treeEntry struct {
	mode string
}

// newStage makes the quarantine folder in dir (made when missing).
func (e *Engine) newStage(ctx context.Context, dir string, l Link) (*stage, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	q, err := os.MkdirTemp(dir, ".add-")
	if err != nil {
		return nil, err
	}
	return &stage{e: e, ctx: ctx, dir: q, src: filepath.Join(q, "src"), link: l}, nil
}

func (st *stage) cleanup() {
	if st != nil && st.dir != "" {
		os.RemoveAll(st.dir)
	}
}

// root is the folder the link names inside what was fetched.
func (st *stage) root() string {
	if st.path == "" {
		return st.src
	}
	return filepath.Join(st.src, filepath.FromSlash(st.path))
}

// at is what was fetched, as a preview says it after the source: the ref
// asked for (not a commit), the commit, its date.
func (st *stage) at(string) []string {
	var at []string
	if st.ref != "" && !isFullSHA(st.ref) {
		at = append(at, st.ref)
	}
	if h := shortHash(st.commit); h != "" {
		at = append(at, h)
	}
	if !st.date.IsZero() {
		at = append(at, st.date.Format("2 Jan 2006"))
	}
	return at
}

// names are the files under root, relative to it, with forward slashes,
// sorted: what Detect is given.
func (st *stage) names() []string {
	var out []string
	if st.git {
		prefix := ""
		if st.path != "" {
			prefix = st.path + "/"
		}
		for p, te := range st.tree {
			if !regularMode(te.mode) {
				continue
			}
			if strings.HasPrefix(p, prefix) {
				out = append(out, strings.TrimPrefix(p, prefix))
			}
		}
		sort.Strings(out)
		return out
	}
	root := st.root()
	filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if d.Name() == ".git" || d.Name() == "node_modules" {
				return filepath.SkipDir
			}
			return nil
		}
		if d.Type().IsRegular() {
			rel, _ := filepath.Rel(root, p)
			out = append(out, filepath.ToSlash(rel))
		}
		return nil
	})
	sort.Strings(out)
	return out
}

func regularMode(mode string) bool { return mode == "100644" || mode == "100755" || mode == "100664" }

// fetch fetches what l names into a new stage (phase 1 for git: the
// manifests and every SKILL.md).
func (e *Engine) fetch(ctx context.Context, l Link, dir string) (*stage, error) {
	st, err := e.newStage(ctx, dir, l)
	if err != nil {
		return nil, err
	}
	switch l.Kind {
	case "git":
		err = st.fetchGit()
	case "local":
		err = st.fetchLocal(l.Repo)
		if err == nil && l.Path != "" {
			// A plugin a marketplace folder here lists (its record's folder):
			// the stage's root is that plugin's folder, as at install.
			st.path = path.Join(st.path, l.Path)
		}
	case "archive":
		err = st.fetchArchive(l.URL)
	case "npm":
		err = st.fetchNpm(l.Repo, l.Ref)
	case "file":
		err = st.fetchFile(l.URL)
	case "index":
		err = st.fetchFile(l.URL)
	default:
		err = errUnknown(l.Typed)
	}
	if err != nil {
		st.cleanup()
		return nil, err
	}
	return st, nil
}

// ---- local folders ----------------------------------------------------------

func (st *stage) fetchLocal(dir string) error {
	lim := st.e.o.Limits
	// The copy keeps the folder's name (a skill's, a skills folder's).
	base := filepath.Base(dir)
	if base == "." || base == string(filepath.Separator) || strings.HasSuffix(base, ":") || strings.HasSuffix(base, ":\\") {
		base = "folder"
	}
	st.path, st.top = base, base
	// A folder that is a link (a skill the skills CLI linked into another
	// app's folder, a junction): its target is copied; links inside it
	// are still left out.
	real := dir
	if fi, err := os.Lstat(dir); err == nil && fi.Mode().Type() != fs.ModeDir {
		if r, err := filepath.EvalSymlinks(dir); err == nil && r != dir {
			real = r
		} else {
			real = dir + string(filepath.Separator) // a junction: read through it
		}
	}
	skipped, err := CopyTree(real, st.root(), lim.MaxFiles, lim.MaxBytes)
	var big *tooBig
	if errors.As(err, &big) {
		return errTooBig(dir, "", "")
	}
	if err != nil {
		return err
	}
	st.links = skipped
	st.kind, st.source = "folder", dir
	st.commit, st.date = st.folderCommit(real)
	return nil
}

// folderCommit is the commit a folder that is a git repository is at (its
// own .git, never a repository above it), and that commit's date: what its
// row and an update show as its version. "" when it is not one, or its
// files do not say. It reads the files: git never runs in a folder Kyro
// does not own (headOf).
func (st *stage) folderCommit(dir string) (string, time.Time) {
	return headOf(dir)
}

// ---- git --------------------------------------------------------------------

// safeArgs are the settings every git call of an import runs with (§3.3):
// no hooks, no links, upstream's bytes, no sign-in window, https (and file
// for a repository here) only.
func (st *stage) safeArgs() []string {
	hooks := filepath.Join(st.dir, "nohooks")
	os.MkdirAll(hooks, 0o755)
	args := []string{
		"-c", "core.hooksPath=" + filepath.ToSlash(hooks),
		"-c", "core.symlinks=false",
		"-c", "core.autocrlf=false",
		"-c", "core.eol=lf",
		"-c", "core.longpaths=true",
		"-c", "core.fsmonitor=false",
		"-c", "credential.interactive=never",
		"-c", "protocol.allow=never",
		"-c", "protocol.https.allow=always",
		"-c", "advice.detachedHead=false",
		"-c", "init.defaultBranch=main",
		"-c", "gc.auto=0",
		"-c", "maintenance.auto=false",
		"-c", "submodule.recurse=false",
		"-c", "fetch.recurseSubmodules=false",
	}
	if st.local {
		// A repository on this computer serves the partial fetch itself.
		args = append(args, "-c", "protocol.file.allow=always", "-c", "uploadpack.allowFilter=true", "-c", "uploadpack.allowAnySHA1InWant=true")
	}
	return args
}

// gitEnv is the environment of every git call: no prompt, no sign-in
// window, no LFS download.
func gitEnv() []string {
	var env []string
	for _, kv := range os.Environ() {
		k, _, _ := strings.Cut(kv, "=")
		switch strings.ToUpper(k) {
		case "GIT_ASKPASS", "SSH_ASKPASS", "GIT_TERMINAL_PROMPT", "GCM_INTERACTIVE", "GIT_LFS_SKIP_SMUDGE", "GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE":
			continue
		}
		env = append(env, kv)
	}
	return append(env, "GIT_TERMINAL_PROMPT=0", "GCM_INTERACTIVE=never", "GIT_LFS_SKIP_SMUDGE=1")
}

// gitCalls records every git call's arguments and environment, for tests.
var gitCalls func(args, env []string)

// run runs git with the safe settings, watched: stopped past the bytes or
// the time an import may take.
func (st *stage) run(stdin string, args ...string) (string, error) {
	full := append(st.safeArgs(), args...)
	env := gitEnv()
	if gitCalls != nil {
		gitCalls(full, env)
	}
	ctx, cancel := context.WithCancel(st.ctx)
	defer cancel()
	done := make(chan struct{})
	defer close(done)
	go st.watch(ctx, cancel, done)
	cmd := exec.CommandContext(ctx, st.e.o.Git, full...)
	cmd.Env = env
	if stdin != "" {
		cmd.Stdin = strings.NewReader(stdin)
	}
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	err := cmd.Run()
	if err == nil {
		return out.String(), nil
	}
	if errors.Is(err, exec.ErrNotFound) || errors.Is(err, fs.ErrNotExist) {
		return "", errNoGit()
	}
	st.mu.Lock()
	reason := st.reason
	st.mu.Unlock()
	switch reason {
	case "E7":
		return "", errTooBig(shown(st.link.Repo), st.link.Ref, st.link.Path)
	case "E8":
		return "", errSlow(shown(st.link.Repo))
	}
	if st.ctx.Err() != nil {
		return "", st.ctx.Err()
	}
	return "", &gitError{args: args, repo: shown(st.link.Repo), msg: st.scrub(strings.TrimSpace(errb.String())), err: err}
}

// scrub takes the quarantine folder's own paths out of what git said: the
// user never typed them, and the folder is gone once the import ends.
func (st *stage) scrub(msg string) string {
	for _, p := range []string{st.src, st.dir} {
		if p == "" {
			continue
		}
		for _, form := range []string{p, filepath.ToSlash(p), strings.ReplaceAll(p, `\`, "/")} {
			msg = strings.ReplaceAll(msg, form, "the download folder")
		}
	}
	return msg
}

// watch stops git when the stage passes MaxBytes or the import its time.
func (st *stage) watch(ctx context.Context, cancel func(), done chan struct{}) {
	lim := st.e.o.Limits
	deadline := time.Now().Add(lim.Timeout)
	if v := st.ctx.Value(startKey{}); v != nil {
		deadline = v.(time.Time).Add(lim.Timeout)
	}
	t := time.NewTicker(watchEvery)
	defer t.Stop()
	for {
		select {
		case <-done:
			return
		case <-ctx.Done():
			return
		case now := <-t.C:
			stop := ""
			if now.After(deadline) {
				stop = "E8"
			} else if dirSize(st.dir) > lim.MaxBytes {
				stop = "E7"
			}
			if stop != "" {
				st.mu.Lock()
				st.reason = stop
				st.mu.Unlock()
				cancel()
				return
			}
		}
	}
}

// watchEvery is how often the watchdog sums the stage.
var watchEvery = 500 * time.Millisecond

// startKey marks when an import began, so every fetch of it shares its time.
type startKey struct{}

type gitError struct {
	args []string
	repo string // the repository, as the lines name it
	msg  string
	err  error
}

func (g *gitError) Error() string {
	msg := g.msg
	if msg == "" {
		msg = g.err.Error()
	}
	var lines []string
	for _, l := range strings.Split(msg, "\n") {
		if l = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(l), "fatal:")); l != "" {
			lines = append(lines, l)
		}
	}
	if len(lines) > 3 {
		lines = lines[len(lines)-3:]
	}
	what := "the repository"
	if g.repo != "" {
		what = g.repo
	}
	return fmt.Sprintf("git could not %s %s: %s", gitVerb(firstArg(g.args)), what, strings.Join(lines, " "))
}

// firstArg is git's command in a call's arguments: the first that is not
// an option or the value of -C or -c.
func firstArg(args []string) string {
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "-C" || a == "-c":
			i++
		case !strings.HasPrefix(a, "-"):
			return a
		}
	}
	return ""
}

// gitVerb says what a git command was doing, in plain words.
func gitVerb(cmd string) string {
	switch cmd {
	case "fetch", "ls-remote":
		return "fetch from"
	case "checkout", "sparse-checkout":
		return "check out the files of"
	case "init", "remote":
		return "set up a download of"
	}
	return "read"
}

// plain turns what git said into the import's own words.
func (st *stage) plain(err error) error {
	var g *gitError
	if !errors.As(err, &g) {
		return err
	}
	low := strings.ToLower(g.msg)
	repo := shown(st.link.Repo)
	host := hostOf(st.link.Repo)
	switch {
	case strings.Contains(low, "could not resolve host"), strings.Contains(low, "failed to connect"), strings.Contains(low, "couldn't connect"),
		strings.Contains(low, "connection refused"), strings.Contains(low, "proxy"), strings.Contains(low, "timed out"), strings.Contains(low, "network is unreachable"),
		strings.Contains(low, "unable to access") && !strings.Contains(low, "403") && !strings.Contains(low, "401"):
		return errOffline(host)
	case strings.Contains(low, "authentication"), strings.Contains(low, "could not read username"), strings.Contains(low, "terminal prompts disabled"),
		strings.Contains(low, "repository not found"), strings.Contains(low, "403"), strings.Contains(low, "401"), strings.Contains(low, "credential"),
		strings.Contains(low, "invalid username or password"), strings.Contains(low, "cannot prompt"), strings.Contains(low, "unable to get password"),
		strings.Contains(low, "interactivity has been disabled"):
		return errSignIn(host, strings.TrimSuffix(st.link.Repo, ".git"))
	case strings.Contains(low, "couldn't find remote ref"), strings.Contains(low, "not our ref"), strings.Contains(low, "unadvertised object"),
		strings.Contains(low, "does not appear to be a git repository"), strings.Contains(low, "no such remote"), strings.Contains(low, "not found"):
		return errNothing(repo, st.ref, st.path)
	}
	return err
}

func hostOf(repo string) string {
	if u, err := url.Parse(repo); err == nil && u.Host != "" {
		return u.Host
	}
	return "this computer"
}

// fetchGit is the partial, sparse fetch of §3.3: trees of one commit, no
// file contents until they are checked out.
func (st *stage) fetchGit() error {
	l := st.link
	repo := l.Repo
	if fi, err := os.Stat(repo); err == nil && fi.IsDir() {
		st.local = true
		repo, _ = filepath.Abs(repo)
	} else if !strings.HasPrefix(strings.ToLower(repo), "https://") {
		return errSSH(repo)
	}
	st.git, st.kind, st.source = true, "git", repo
	st.ref, st.path = l.Ref, l.Path
	if st.ref != "" && !validRef(st.ref) {
		return errBadRef(st.ref, shown(repo))
	}
	if err := os.MkdirAll(st.src, 0o755); err != nil {
		return err
	}
	if _, err := st.run("", "init", "-q", st.src); err != nil {
		return err
	}
	if _, err := st.run("", "-C", st.src, "remote", "add", "--end-of-options", "origin", repo); err != nil {
		return err
	}
	info := filepath.Join(st.src, ".git", "info")
	os.MkdirAll(info, 0o755)
	if err := os.WriteFile(filepath.Join(info, "attributes"), []byte("* -text -eol -filter -ident -working-tree-encoding\n"), 0o644); err != nil {
		return err
	}
	if l.RefPath != "" {
		if err := st.splitRef(repo, l.RefPath); err != nil {
			return err
		}
	}
	want := st.ref
	if want != "" && !validRef(want) {
		return errBadRef(want, shown(repo))
	}
	switch {
	case want == "":
		if err := st.fetchRef("HEAD", 1); err != nil {
			return err
		}
	case isShortSHA(want) && !st.hasRef(repo, want):
		if err := st.fetchRef("HEAD", 200); err != nil {
			return err
		}
		out, err := st.run("", "-C", st.src, "rev-parse", "--verify", "-q", "--end-of-options", want+"^{commit}")
		if err != nil {
			return errNoCommit(want, shown(repo))
		}
		st.commit = strings.TrimSpace(out)
	default:
		if err := st.fetchRef(want, 1); err != nil {
			return err
		}
	}
	if st.commit == "" {
		out, err := st.run("", "-C", st.src, "rev-parse", "--verify", "-q", "--end-of-options", "FETCH_HEAD^{commit}")
		if err != nil {
			return st.plain(err)
		}
		st.commit = strings.TrimSpace(out)
	}
	if !reHex.MatchString(st.commit) {
		return errNoCommit(want, shown(repo))
	}
	if out, err := st.run("", "-C", st.src, "show", "-s", "--format=%cI", "--end-of-options", st.commit); err == nil {
		st.date, _ = time.Parse(time.RFC3339, strings.TrimSpace(out))
	}
	// Modes and names only: with no file contents fetched, asking for their
	// sizes (ls-tree -l) would fetch every blob one by one. The watchdog
	// holds the bytes instead.
	out, err := st.run("", "-C", st.src, "ls-tree", "-r", "-z", "--full-tree", "--end-of-options", st.commit)
	if err != nil {
		return st.plain(err)
	}
	st.tree = map[string]treeEntry{}
	for _, rec := range strings.Split(out, "\x00") {
		head, p, ok := strings.Cut(rec, "\t")
		if !ok {
			continue
		}
		f := strings.Fields(head)
		if len(f) < 3 {
			continue
		}
		st.tree[p] = treeEntry{mode: f[0]}
	}
	if st.path != "" {
		found := false
		for p := range st.tree {
			if strings.HasPrefix(p, st.path+"/") {
				found = true
				break
			}
		}
		if !found {
			return errNothing(shown(repo), st.ref, st.path)
		}
	}
	return st.checkout(st.phase1())
}

// fetchRef fetches one ref (or commit) of origin, depth deep, without file
// contents.
func (st *stage) fetchRef(ref string, depth int) error {
	_, err := st.run("", "-C", st.src, "fetch", "--depth", strconv.Itoa(depth), "--filter=blob:none", "--no-tags", "--no-recurse-submodules", "-q", "--end-of-options", "origin", ref)
	if err != nil {
		return st.plain(err)
	}
	return nil
}

// hasRef reports whether the repository has a branch or tag called name.
func (st *stage) hasRef(repo, name string) bool {
	out, err := st.run("", "ls-remote", "--heads", "--tags", "--end-of-options", repo, name)
	return err == nil && strings.TrimSpace(out) != ""
}

// splitRef tells the ref from the folder in a tree link's "<ref>/<path>":
// the longest branch or tag of the repository that starts it.
func (st *stage) splitRef(repo, refPath string) error {
	parts := strings.Split(refPath, "/")
	var cands []string
	for i := 1; i <= len(parts); i++ {
		cands = append(cands, strings.Join(parts[:i], "/"))
	}
	out, err := st.run("", append([]string{"ls-remote", "--heads", "--tags", "--end-of-options", repo}, cands...)...)
	if err != nil {
		return st.plain(err)
	}
	best := ""
	for _, line := range strings.Split(out, "\n") {
		_, ref, ok := strings.Cut(strings.TrimSpace(line), "\t")
		if !ok {
			continue
		}
		ref = strings.TrimSuffix(ref, "^{}")
		name := strings.TrimPrefix(strings.TrimPrefix(ref, "refs/heads/"), "refs/tags/")
		if (refPath == name || strings.HasPrefix(refPath, name+"/")) && len(name) > len(best) {
			best = name
		}
	}
	if best == "" {
		return nil // a commit or a ref ls-remote does not show: the first part is the ref
	}
	st.ref = best
	st.path = cleanPath(strings.TrimPrefix(strings.TrimPrefix(refPath, best), "/"))
	if st.link.File == "marketplace.json" || path.Base(st.path) == ".claude-plugin" {
		st.path = strings.TrimSuffix(strings.TrimSuffix(st.path, ".claude-plugin"), "/")
	}
	return nil
}

// phase1 are the files Detect reads: the manifests and every SKILL.md (at
// most 400; past that, SKILL.md files in path order). What they hold is
// measured once they are checked out.
func (st *stage) phase1() []string {
	prefix := ""
	if st.path != "" {
		prefix = st.path + "/"
	}
	var manifests, skills []string
	for p, te := range st.tree {
		if !regularMode(te.mode) || !strings.HasPrefix(p, prefix) {
			continue
		}
		rel := strings.TrimPrefix(p, prefix)
		base := path.Base(rel)
		dir := path.Dir(rel)
		depth := strings.Count(rel, "/")
		switch {
		case base == "SKILL.md":
			skills = append(skills, p)
		case dir == ".claude-plugin" && strings.HasSuffix(base, ".json"),
			rel == "plugin.json", rel == "package.json", rel == ".mcp.json", rel == "mcp.json",
			strings.HasSuffix(rel, ".claude-plugin/plugin.json"), strings.HasSuffix(rel, "hooks/hooks.json") && depth <= 4,
			path.Base(dir) == "skills" && strings.HasSuffix(base, ".md") && depth <= 4,
			dir == "prompts" && strings.HasSuffix(base, ".md"),
			dir == "." && strings.HasSuffix(base, ".md") && path.Base(st.path) == "skills":
			manifests = append(manifests, p)
		}
	}
	sort.Strings(manifests)
	sort.Strings(skills)
	var out []string
	for _, p := range append(manifests, skills...) {
		if len(out) >= 400 {
			break
		}
		out = append(out, p)
	}
	return out
}

// under are the regular files of the commit inside folder (a path from
// the repository's root; "" = all), with the links and submodules in it.
func (st *stage) under(folder string) (files []string, links int) {
	prefix := ""
	if folder != "" {
		prefix = strings.TrimSuffix(folder, "/") + "/"
	}
	for p, te := range st.tree {
		if !strings.HasPrefix(p, prefix) {
			continue
		}
		if regularMode(te.mode) {
			files = append(files, p)
		} else {
			links++
		}
	}
	sort.Strings(files)
	return files, links
}

// take checks out the files under these folders (relative to root), the
// links and submodules in them left out; it is a no-op for what was not
// fetched with git.
func (st *stage) take(folders ...string) error {
	if !st.git {
		return nil
	}
	var want []string
	links := 0
	for _, f := range folders {
		full := strings.Trim(path.Join(st.path, f), "/")
		if f == "" || f == "." {
			full = st.path
		}
		files, l := st.under(full)
		want = append(want, files...)
		links += l
	}
	for p := range st.checked {
		want = append(want, p)
	}
	sort.Strings(want)
	want = uniq(want)
	if len(want) > st.e.o.Limits.MaxFiles {
		return errTooBig(shown(st.link.Repo), st.ref, st.path)
	}
	st.links += links
	return st.checkout(want)
}

// checkout sets the sparse set to exactly these files and checks them out
// (git fetches their contents then, and nothing else).
func (st *stage) checkout(files []string) error {
	var b strings.Builder
	for _, f := range files {
		b.WriteString("/" + escapePattern(f) + "\n")
	}
	if len(files) == 0 {
		b.WriteString("/.kyro-nothing\n")
	}
	if _, err := st.run(b.String(), "-C", st.src, "sparse-checkout", "set", "--no-cone", "--stdin"); err != nil {
		return st.plain(err)
	}
	if !st.checkedOut {
		if _, err := st.run("", "-C", st.src, "checkout", "-q", "--end-of-options", st.commit); err != nil {
			return st.plain(err)
		}
		st.checkedOut = true
	}
	if st.checked == nil {
		st.checked = map[string]bool{}
	}
	for _, f := range files {
		st.checked[f] = true
	}
	return st.checkSize()
}

// checkSize holds what was checked out to the limits: at most MaxBytes in
// all and MaxFile a file (the watchdog only looks every half second, and
// a checkout from a repository here can be quicker than that).
func (st *stage) checkSize() error {
	lim := st.e.o.Limits
	var total int64
	var big string
	filepath.WalkDir(st.src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if d.Name() == ".git" {
				return filepath.SkipDir
			}
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		total += info.Size()
		if info.Size() > lim.MaxFile && big == "" {
			rel, _ := filepath.Rel(st.src, p)
			big = filepath.ToSlash(rel)
		}
		return nil
	})
	switch {
	case total > lim.MaxBytes:
		return errTooBig(shown(st.link.Repo), st.ref, st.path)
	case big != "":
		return errFileTooBig(shown(st.link.Repo), big)
	}
	return nil
}

// escapePattern makes a file name a gitignore pattern that matches only it.
func escapePattern(p string) string {
	var b strings.Builder
	for _, r := range p {
		switch r {
		case '\\', '*', '?', '[', ']', '!', '#':
			b.WriteRune('\\')
		}
		b.WriteRune(r)
	}
	s := b.String()
	if strings.HasSuffix(s, " ") {
		s = strings.TrimRight(s, " ") + strings.Repeat(`\ `, len(s)-len(strings.TrimRight(s, " ")))
	}
	return s
}

// gitShow reads one file of the commit (for an update's plugin.json).
func (st *stage) gitShow(p string) ([]byte, error) {
	out, err := st.run("", "-C", st.src, "show", "--end-of-options", st.commit+":"+p)
	return []byte(out), err
}

// ---- https downloads ------------------------------------------------------

// client is the http client of the engine: https only, redirects to https
// only.
func (e *Engine) client() *http.Client {
	base := e.o.HTTP
	if base == nil {
		base = &http.Client{}
	}
	c := *base
	inner := base.CheckRedirect
	c.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if req.URL.Scheme != "https" {
			return errHTTP()
		}
		if len(via) > 10 {
			return errors.New("too many redirects")
		}
		if inner != nil {
			return inner(req, via)
		}
		return nil
	}
	if c.Timeout == 0 {
		c.Timeout = e.o.Limits.Timeout
	}
	return &c
}

// download gets an https URL into a file, at most max bytes.
func (st *stage) download(u, to string, max int64, accept string) error {
	if !strings.HasPrefix(strings.ToLower(u), "https://") {
		return errHTTP()
	}
	req, err := http.NewRequestWithContext(st.ctx, "GET", u, nil)
	if err != nil {
		return errUnknown(u)
	}
	if accept != "" {
		req.Header.Set("Accept", accept)
	}
	req.Header.Set("User-Agent", "kyro-skill-import")
	resp, err := st.e.client().Do(req)
	if err != nil {
		var ne net.Error
		var e *Error
		switch {
		case errors.As(err, &e):
			return e
		case errors.As(err, &ne) && ne.Timeout():
			return errSlow(u)
		}
		return errOffline(hostOf(u))
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == 401 || resp.StatusCode == 403:
		return errSignIn(hostOf(u), u)
	case resp.StatusCode == 404 || resp.StatusCode == 410:
		return errNothing(u, "", "")
	case resp.StatusCode != 200:
		return fmt.Errorf("%s answered %s", hostOf(u), resp.Status)
	}
	if resp.ContentLength > max {
		return errTooBig(u, "", "")
	}
	os.MkdirAll(filepath.Dir(to), 0o755)
	f, err := os.Create(to)
	if err != nil {
		return err
	}
	n, err := io.Copy(f, io.LimitReader(resp.Body, max+1))
	f.Close()
	if err != nil {
		return errOffline(hostOf(u))
	}
	if n > max {
		return errTooBig(u, "", "")
	}
	return nil
}

// ---- archives -----------------------------------------------------------------

// fetchArchive downloads (or takes, for a file here) a .zip, .skill or .tgz
// and unpacks it.
func (st *stage) fetchArchive(u string) error {
	file := u
	if strings.HasPrefix(strings.ToLower(u), "https://") {
		file = filepath.Join(st.dir, "download")
		if err := st.download(u, file, st.e.o.Limits.MaxDownload, ""); err != nil {
			return err
		}
		st.kind, st.source = "archive", u
	} else {
		fi, err := os.Stat(u)
		if err != nil {
			return errNothing(u, "", "")
		}
		if fi.Size() > st.e.o.Limits.MaxDownload {
			return errTooBig(u, "", "")
		}
		st.kind, st.source = "archive", u
	}
	sum, err := fileHash(file)
	if err != nil {
		return err
	}
	st.commit = "sha256:" + sum
	if err := st.unpack(file); err != nil {
		return err
	}
	st.stepIn()
	return nil
}

// unpack unpacks a zip or a gzipped tar into src: no absolute paths, no
// .., no links, at most MaxFiles entries and MaxBytes in all, each file at
// most MaxFile, and never 100 times what was packed.
func (st *stage) unpack(file string) error {
	f, err := os.Open(file)
	if err != nil {
		return err
	}
	defer f.Close()
	head := make([]byte, 4)
	io.ReadFull(f, head)
	fi, _ := f.Stat()
	packed := fi.Size()
	f.Seek(0, io.SeekStart)
	lim := st.e.o.Limits
	count, total := 0, int64(0)
	cased := map[string]string{} // a name in lower case, as the archive spells it
	add := func(name string, size int64) (string, error) {
		name = strings.ReplaceAll(name, `\`, "/")
		if !inside(name) {
			return "", fmt.Errorf("the archive has a file outside its folder (%s), so Kyro does not unpack it", name)
		}
		count++
		total += size
		if count > lim.MaxFiles || total > lim.MaxBytes || size > lim.MaxFile {
			return "", errTooBig(st.link.Typed, "", "")
		}
		if packed > 0 && total > 100*packed && total > 1<<20 {
			return "", fmt.Errorf("the archive unpacks to more than 100 times its size, so Kyro does not unpack it")
		}
		parts := strings.Split(strings.TrimSuffix(name, "/"), "/")
		for i, part := range parts {
			if reservedName(part) || !plainPart(part) {
				return "", fmt.Errorf("the archive has a file Windows cannot hold (%s), so Kyro does not unpack it", cutLine(name, 160))
			}
			// Two names that differ only in case are one file on Windows
			// and macOS: the later would replace the earlier unsaid.
			p := strings.Join(parts[:i+1], "/")
			if was, ok := cased[strings.ToLower(p)]; ok && was != p {
				return "", fmt.Errorf("the archive has two files whose names differ only in case (%s and %s), so Kyro does not unpack it", cutLine(was, 80), cutLine(p, 80))
			}
			cased[strings.ToLower(p)] = p
		}
		to := filepath.Join(st.src, filepath.FromSlash(name))
		if rel, err := filepath.Rel(st.src, to); err != nil || !inside(rel) {
			return "", fmt.Errorf("the archive has a file outside its folder (%s), so Kyro does not unpack it", cutLine(name, 160))
		}
		return to, nil
	}
	write := func(to string, r io.Reader, mode fs.FileMode) error {
		rel, _ := filepath.Rel(st.src, to)
		cannot := fmt.Errorf("the archive has a file Kyro cannot unpack (%s)", filepath.ToSlash(rel))
		os.MkdirAll(filepath.Dir(to), 0o755)
		out, err := os.OpenFile(to, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode|0o600)
		if err != nil {
			return cannot
		}
		n, err := io.Copy(out, io.LimitReader(r, lim.MaxFile+1))
		out.Close()
		if err != nil {
			return fmt.Errorf("the archive cannot be read: %v", err)
		}
		if n > lim.MaxFile {
			return errTooBig(st.link.Typed, "", "")
		}
		return nil
	}
	if err := os.MkdirAll(st.src, 0o755); err != nil {
		return err
	}
	if bytes.Equal(head[:2], []byte("PK")) {
		zr, err := zip.NewReader(f, packed)
		if err != nil {
			return fmt.Errorf("the archive cannot be read: %v", err)
		}
		for _, zf := range zr.File {
			mode := zf.Mode()
			if mode&fs.ModeSymlink != 0 || mode&fs.ModeType != 0 && !mode.IsDir() {
				st.links++
				continue
			}
			if strings.HasSuffix(zf.Name, "/") || mode.IsDir() {
				if !inside(strings.TrimSuffix(zf.Name, "/")) && strings.TrimSuffix(zf.Name, "/") != "" {
					return fmt.Errorf("the archive has a folder outside itself (%s), so Kyro does not unpack it", zf.Name)
				}
				continue
			}
			to, err := add(zf.Name, int64(zf.UncompressedSize64))
			if err != nil {
				return err
			}
			rc, err := zf.Open()
			if err != nil {
				return fmt.Errorf("the archive cannot be read: %v", err)
			}
			err = write(to, rc, mode.Perm()&0o755)
			rc.Close()
			if err != nil {
				return err
			}
		}
		return nil
	}
	if head[0] != 0x1f || head[1] != 0x8b {
		return fmt.Errorf("the file is neither a zip nor a .tgz archive")
	}
	gz, err := gzip.NewReader(f)
	if err != nil {
		return fmt.Errorf("the archive cannot be read: %v", err)
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return fmt.Errorf("the archive cannot be read: %v", err)
		}
		switch h.Typeflag {
		case tar.TypeReg, tar.TypeRegA:
		case tar.TypeDir, tar.TypeXGlobalHeader, tar.TypeXHeader:
			continue
		default:
			st.links++
			continue
		}
		to, err := add(h.Name, h.Size)
		if err != nil {
			return err
		}
		if err := write(to, tr, fs.FileMode(h.Mode).Perm()&0o755); err != nil {
			return err
		}
	}
}

// stepIn steps into the one folder an archive holds (package/ of npm, the
// <repo>-<ref>/ of a GitHub archive, the skill's own folder of a .skill).
func (st *stage) stepIn() {
	for {
		entries, err := os.ReadDir(st.root())
		if err != nil || len(entries) != 1 || !entries[0].IsDir() {
			return
		}
		// A .skill holds its skill's folder: keep the folder, so its name is the skill's.
		if _, err := os.Stat(filepath.Join(st.root(), entries[0].Name(), "SKILL.md")); err == nil {
			return
		}
		st.path = strings.Trim(path.Join(st.path, entries[0].Name()), "/")
		st.top = st.path
	}
}

// rel is a folder of the stage as the source names it (the stage's own
// part taken off).
func (st *stage) rel(p string) string {
	switch {
	case st.top == "":
		return p
	case p == st.top:
		return ""
	}
	return strings.TrimPrefix(p, st.top+"/")
}

// ---- npm ------------------------------------------------------------------------

// fetchNpm takes a package's tarball from the registry, checked against
// its integrity; nothing in it runs (no npm install, no scripts).
func (st *stage) fetchNpm(name, version string) error {
	reg := strings.TrimSuffix(st.e.o.Registry, "/")
	meta := filepath.Join(st.dir, "meta.json")
	if err := st.download(reg+"/"+strings.Replace(name, "/", "%2F", 1), meta, 20<<20, "application/vnd.npm.install-v1+json; q=1.0, application/json; q=0.8"); err != nil {
		var e *Error
		if errors.As(err, &e) && e.Code == "E5" {
			return fail("E5", "Nothing found at npm:%s: check the package's name.", name)
		}
		return err
	}
	b, err := os.ReadFile(meta)
	if err != nil {
		return err
	}
	var m struct {
		DistTags map[string]string `json:"dist-tags"`
		Versions map[string]struct {
			Dist struct {
				Tarball   string `json:"tarball"`
				Integrity string `json:"integrity"`
				Shasum    string `json:"shasum"`
			} `json:"dist"`
		} `json:"versions"`
	}
	if err := json.Unmarshal(b, &m); err != nil {
		return fmt.Errorf("the npm registry's answer for %s cannot be read", name)
	}
	v := version
	if v == "" {
		v = "latest"
	}
	if tag, ok := m.DistTags[v]; ok {
		v = tag
	}
	ver, ok := m.Versions[v]
	if !ok {
		return fail("E5", "npm:%s has no version %s.", name, v)
	}
	tarball := ver.Dist.Tarball
	if !strings.HasPrefix(tarball, "https://") {
		return errHTTP()
	}
	file := filepath.Join(st.dir, "package.tgz")
	if err := st.download(tarball, file, st.e.o.Limits.MaxDownload, ""); err != nil {
		return err
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	switch {
	case strings.HasPrefix(ver.Dist.Integrity, "sha512-"):
		sum := sha512.Sum512(data)
		if base64.StdEncoding.EncodeToString(sum[:]) != strings.TrimPrefix(ver.Dist.Integrity, "sha512-") {
			return fmt.Errorf("the package npm:%s@%s does not match its integrity, so Kyro does not use it", name, v)
		}
	case ver.Dist.Shasum != "":
		sum := sha1Hex(data)
		if !strings.EqualFold(sum, ver.Dist.Shasum) {
			return fmt.Errorf("the package npm:%s@%s does not match its checksum, so Kyro does not use it", name, v)
		}
	}
	st.kind, st.source, st.ref, st.version = "npm", "npm:"+name, version, v
	st.commit = ver.Dist.Integrity
	if st.commit == "" {
		s := sha256.Sum256(data)
		st.commit = "sha256:" + hex.EncodeToString(s[:])
	}
	if err := st.unpack(file); err != nil {
		return err
	}
	if fi, err := os.Stat(filepath.Join(st.src, "package")); err == nil && fi.IsDir() {
		st.path, st.top = "package", "package"
	} else {
		st.stepIn()
	}
	return nil
}

// ---- single files ---------------------------------------------------------------

// fetchFile downloads one file: a SKILL.md (into a folder named as the
// one it was in), a flat skill, an index or a marketplace.json.
func (st *stage) fetchFile(u string) error {
	parsed, err := url.Parse(u)
	if err != nil {
		return errUnknown(u)
	}
	// The names come from the link: plain names only (url.Parse turns %5C
	// into a backslash, which Windows reads as a folder), and the file
	// stays in the quarantine folder whatever the link says.
	name := path.Base(parsed.Path)
	if name == "" || name == "/" || !plainPart(name) || name == "." || strings.Contains(name, "..") || reservedName(name) {
		return errUnknown(u)
	}
	to := filepath.Join(st.src, name)
	if strings.EqualFold(name, "SKILL.md") {
		folder := sanitiseName(path.Base(path.Dir(parsed.Path)))
		if folder == "" || reservedName(folder) {
			folder = "skill"
		}
		st.path, st.top = folder, folder
		to = filepath.Join(st.src, folder, "SKILL.md")
	}
	if rel, err := filepath.Rel(st.src, to); err != nil || !inside(rel) {
		return errUnknown(u)
	}
	if err := st.download(u, to, st.e.o.Limits.MaxFile, ""); err != nil {
		return err
	}
	sum, _ := fileHash(to)
	st.kind, st.source, st.commit = "url", u, "sha256:"+sum
	return nil
}

func uniq(list []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, s := range list {
		if k := strings.ToLower(s); !seen[k] {
			seen[k] = true
			out = append(out, s)
		}
	}
	return out
}

func sha1Hex(b []byte) string {
	s := sha1.Sum(b)
	return hex.EncodeToString(s[:])
}
