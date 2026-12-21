package review

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/sirxsniper/kyro-harness/internal/snapshot"
)

// What there is to show.
const (
	OneTurn      = "turn"
	WholeSession = "session"
	Uncommitted  = "uncommitted"
)

// Project is where the changes are: the folder, its snapshots, and what the
// session's turns did to the files.
type Project struct {
	Root    string
	Store   *snapshot.Store
	History History
	Busy    bool // a turn is running now
}

// Source is a change found and ready to be read. Close it when done.
type Source struct {
	// Notes say what the change does not show, whether there is one or not;
	// Known are the ones that only matter once there is a file in it.
	Notes, Known []string

	git     func(ctx context.Context, args ...string) *exec.Cmd
	what    []string        // the two trees, or the one to compare the files with
	paths   []string        // the pathspec
	outside map[string]bool // files someone else changed too, between Kyro's turns
	tmp     *scratch
}

// Close removes what it took to look.
func (s *Source) Close() {
	if s != nil && s.tmp != nil {
		os.RemoveAll(s.tmp.dir)
	}
}

const (
	noteTogether = "Changes you made in these files while Kyro was working show here too: the snapshots cannot tell them apart."
	noteWorking  = "Kyro is still working: these are the files as they are now."
	noteNoEnd    = "Kyro did not see this turn end, so this shows the files as they are now, with what was changed since."
	noteNextTurn = "Kyro did not see this turn end, so changes made before the next message show here too."
	noteUndone   = "This turn was undone: its changes are not in the files now."
)

// Open finds a change: of turn n of the session (counted from 0; only for
// OneTurn), of the whole session, or not committed yet. Its error is a
// sentence for the user.
func Open(ctx context.Context, what string, n int, p Project) (*Source, error) {
	var s *Source
	var err error
	if what == Uncommitted {
		s, err = uncommitted(ctx, p.Root)
	} else {
		s, err = fromSnapshots(ctx, what, n, p)
	}
	if ctx.Err() != nil {
		err = errors.New("Reading the changes took too long, so nothing is shown.")
	}
	if err != nil {
		s.Close()
		return nil, err
	}
	return s, nil
}

func fromSnapshots(ctx context.Context, what string, n int, p Project) (*Source, error) {
	st, h := p.Store, p.History
	if !st.Available() {
		why := "git is not installed"
		if st != nil && st.Reason != "" {
			why = st.Reason
		}
		return nil, errors.New("Snapshots are off here (" + why + "), so Kyro cannot show what a turn or a session changed.")
	}
	if len(h.Turns) == 0 {
		return nil, errors.New("No turn of this session has a snapshot yet, so there is nothing to compare with.")
	}
	tmp, err := newScratch(st.Objects())
	if err != nil {
		return nil, err
	}
	s := &Source{paths: snapshot.Paths, tmp: tmp}
	s.git = func(ctx context.Context, args ...string) *exec.Cmd {
		cmd := st.Git(ctx, args...)
		cmd.Env = append(cmd.Env, tmp.env...)
		return cmd
	}
	if what == OneTurn {
		if n < 0 || n >= len(h.Turns) {
			return s, errors.New("There is no such turn.")
		}
		return s, s.turn(ctx, p, n)
	}
	return s, s.session(ctx, p)
}

func (s *Source) turn(ctx context.Context, p Project, n int) error {
	t := p.History.Turns[n]
	to := t.To
	switch {
	case t.Undone:
		s.Notes = append(s.Notes, noteUndone)
	case to == "" && p.Busy:
		s.Notes = append(s.Notes, noteWorking)
	case to == "":
		s.Notes = append(s.Notes, noteNoEnd)
	case t.Open:
		s.Notes = append(s.Notes, noteNextTurn)
	}
	s.Known = []string{noteTogether}
	if to == "" {
		var err error
		if to, err = s.now(ctx, p.Store); err != nil {
			return err
		}
	}
	trees, err := s.trees(ctx, []string{t.From, to})
	if err != nil {
		return err
	}
	if trees[t.From] == "" || trees[to] == "" {
		return errors.New("The snapshots of this turn are not there any more.")
	}
	s.what = []string{trees[t.From], trees[to]}
	return nil
}

// session compares the files before the first turn with how Kyro last left
// them. A file only someone else changed, between two turns, is left out.
func (s *Source) session(ctx context.Context, p Project) error {
	h := p.History
	last := h.Last
	if last == "" {
		if p.Busy {
			s.Notes = append(s.Notes, noteWorking)
		} else {
			s.Notes = append(s.Notes, strings.Replace(noteNoEnd, "this turn", "the last turn", 1))
		}
		var err error
		if last, err = s.now(ctx, p.Store); err != nil {
			return err
		}
	}
	s.Known = []string{noteTogether}
	ids := []string{h.Turns[0].From, last}
	var turns, gaps []Gap
	for _, t := range h.Turns {
		if t.Undone {
			continue
		}
		to := t.To
		if to == "" {
			to = last
		}
		turns, ids = append(turns, Gap{t.From, to}), append(ids, t.From, to)
	}
	for _, g := range h.Gaps {
		gaps, ids = append(gaps, g), append(ids, g.From, g.To)
	}
	trees, err := s.trees(ctx, ids)
	if err != nil {
		return err
	}
	from, to := trees[h.Turns[0].From], trees[last]
	if from == "" || to == "" {
		return errors.New("The snapshots of this session are not there any more.")
	}
	s.what = []string{from, to}
	if len(gaps) == 0 {
		return nil
	}
	kyros, all1, err := s.names(ctx, turns, trees)
	if err != nil {
		return err
	}
	others, all2, err := s.names(ctx, gaps, trees)
	if err != nil {
		return err
	}
	if !all1 || !all2 {
		s.Notes = append(s.Notes, "Some snapshots of this session are not there any more, so files changed outside Kyro may show here too.")
	}
	out, err := s.kept(ctx, from, to, func(path string) bool { return kyros[path] || !others[path] || !all1 })
	if err != nil {
		return err
	}
	if len(out) > 0 {
		s.Notes = append(s.Notes, leftOut(out))
	}
	s.outside = map[string]bool{}
	for path := range others {
		s.outside[path] = kyros[path]
	}
	return nil
}

// leftOut says which files of the session are not Kyro's.
func leftOut(paths []string) string {
	names := strings.Join(paths[:min(len(paths), 3)], ", ")
	if n := len(paths) - 3; n > 0 {
		names += fmt.Sprintf(" and %d more", n)
	}
	if len(paths) == 1 {
		return "Left out: 1 file changed outside Kyro, between its turns (" + names + ")."
	}
	return fmt.Sprintf("Left out: %d files changed outside Kyro, between its turns (%s).", len(paths), names)
}

// now is the tree of the files as they are, made in the scratch folder.
func (s *Source) now(ctx context.Context, st *snapshot.Store) (string, error) {
	if err := st.CopyIndex(s.tmp.index); err != nil {
		return "", err
	}
	if _, err := s.run(ctx, nil, "add", "-A", "--ignore-errors", "."); err != nil && ctx.Err() != nil {
		return "", err // a file that cannot be read is only left out
	}
	out, err := s.run(ctx, nil, "write-tree")
	return strings.TrimSpace(out), err
}

// trees gives the tree of every snapshot or tree id. One that is not there
// any more, or is no id, has none.
func (s *Source) trees(ctx context.Context, ids []string) (map[string]string, error) {
	m := map[string]string{}
	var ask []string
	var in strings.Builder
	for _, id := range ids {
		if _, seen := m[id]; seen {
			continue
		}
		m[id] = ""
		if strings.Trim(id, "0123456789abcdef") == "" && len(id) >= 40 {
			ask = append(ask, id)
			in.WriteString(id + "^{tree}\n")
		}
	}
	out, err := s.run(ctx, strings.NewReader(in.String()), "cat-file", "--batch-check=%(objectname) %(objecttype)")
	if err != nil {
		return nil, err
	}
	for i, l := range strings.Split(strings.TrimSpace(out), "\n") {
		if id, kind, _ := strings.Cut(strings.TrimSpace(l), " "); kind == "tree" && i < len(ask) {
			m[ask[i]] = id
		}
	}
	return m, nil
}

// names is every file that differs in any of the pairs. all says every pair
// could be looked at.
func (s *Source) names(ctx context.Context, pairs []Gap, trees map[string]string) (names map[string]bool, all bool, err error) {
	names, all = map[string]bool{}, true
	var heads []string
	var in strings.Builder
	for _, p := range pairs {
		a, b := trees[p.From], trees[p.To]
		if a == "" || b == "" {
			all = false
			continue
		}
		heads = append(heads, a+" "+b+"\n")
		in.WriteString(a + " " + b + "\n")
	}
	if len(heads) == 0 {
		return names, all, nil
	}
	out, err := s.run(ctx, strings.NewReader(in.String()), "diff-tree", "--stdin", "-r", "-z", "--name-only", "--no-renames")
	if err != nil {
		return nil, false, err
	}
	// Each pair is written again on a line of its own, then its names.
	for out != "" {
		if len(heads) > 0 && strings.HasPrefix(out, heads[0]) {
			out, heads = out[len(heads[0]):], heads[1:]
			continue
		}
		name, rest, _ := strings.Cut(out, "\x00")
		names[name] = true
		out = rest
	}
	return names, all, nil
}

// kept makes s compare from with to as it is without the changes keep turns
// down, and gives the files left out.
func (s *Source) kept(ctx context.Context, from, to string, keep func(path string) bool) (out []string, err error) {
	raw, err := s.run(ctx, nil, append([]string{"diff", "--raw", "-z", "--no-renames", "--no-abbrev", from, to, "--"}, s.paths...)...)
	if err != nil {
		return nil, err
	}
	var gone, put strings.Builder // what is gone first: a file may be a folder now
	f := strings.Split(raw, "\x00")
	for i := 0; i+1 < len(f); i += 2 {
		p, path := strings.Fields(f[i]), f[i+1]
		switch {
		case len(p) != 5:
			return nil, fmt.Errorf("git said %q", f[i])
		case !keep(path):
			out = append(out, path)
		case p[4] == "D":
			gone.WriteString("0 " + p[3] + "\t" + path + "\x00")
		default:
			put.WriteString(p[1] + " " + p[3] + "\t" + path + "\x00")
		}
	}
	if len(out) == 0 {
		return nil, nil
	}
	os.Remove(s.tmp.index)
	if _, err := s.run(ctx, nil, "read-tree", from); err != nil {
		return nil, err
	}
	if _, err := s.run(ctx, strings.NewReader(gone.String()+put.String()), "update-index", "-z", "--index-info"); err != nil {
		return nil, err
	}
	tree, err := s.run(ctx, nil, "write-tree")
	if err != nil {
		return nil, err
	}
	s.what = []string{from, strings.TrimSpace(tree)}
	return out, nil
}

// uncommitted compares the project's files with its last commit, new files
// included. The index it works with is a copy, so the project's git stays
// exactly as it was.
func uncommitted(ctx context.Context, root string) (*Source, error) {
	if _, err := exec.LookPath("git"); err != nil {
		return nil, errors.New("git is not installed, so Kyro cannot show what is not committed.")
	}
	s := &Source{paths: []string{"."}}
	s.git = func(ctx context.Context, args ...string) *exec.Cmd {
		// fsmonitor and a split index would write beside the real index;
		// looking runs none of the project's hooks.
		cmd := exec.CommandContext(ctx, "git", append([]string{"-C", root, "-c", "core.fsmonitor=false", "-c", "core.splitIndex=false", "-c", "core.hooksPath=" + os.DevNull}, args...)...)
		cmd.Env = append(cmd.Environ(), "GIT_TERMINAL_PROMPT=0", "GIT_OPTIONAL_LOCKS=0", "LC_ALL=C")
		if s.tmp != nil {
			cmd.Env = append(cmd.Env, s.tmp.env...)
		}
		return cmd
	}
	out, err := s.run(ctx, nil, "rev-parse", "--git-path", "index", "--git-path", "objects")
	if err != nil {
		if strings.Contains(err.Error(), "not a git repository") {
			return nil, errors.New("This folder is not in a git repository, so nothing is waiting to be committed.")
		}
		return nil, err
	}
	at := strings.Split(strings.TrimRight(strings.ReplaceAll(out, "\r\n", "\n"), "\n"), "\n")
	if len(at) != 2 {
		return nil, fmt.Errorf("git said %q", out)
	}
	for i, p := range at {
		if !filepath.IsAbs(p) {
			at[i] = filepath.Join(root, p)
		}
	}
	base := "HEAD"
	if _, err := s.run(ctx, nil, "rev-parse", "-q", "--verify", "HEAD^{commit}"); err != nil {
		s.Notes = append(s.Notes, "Nothing is committed yet: every file is new.")
		if base, err = s.run(ctx, strings.NewReader(""), "hash-object", "-t", "tree", "--stdin"); err != nil {
			return nil, err
		}
	}
	tmp, err := newScratch(at[1])
	if err != nil {
		return nil, err
	}
	b, err := os.ReadFile(at[0])
	if err == nil {
		err = os.WriteFile(tmp.index, b, 0o600)
	} else if errors.Is(err, os.ErrNotExist) {
		err = nil // nothing was ever added
	}
	s.tmp = tmp
	if err != nil {
		return s, err
	}
	// Files git does not know yet are only marked as coming, so git diff
	// shows them whole.
	if _, err := s.run(ctx, nil, "add", "-N", "--ignore-errors", "."); err != nil {
		s.Notes = append(s.Notes, "Some new files could not be read and are not shown.")
	}
	s.what = []string{strings.TrimSpace(base), "--relative"}
	return s, nil
}

// scratch is a folder with an index and new objects of its own, for git to
// work in while only looking: nothing is written in the snapshots or in the
// project's git.
type scratch struct {
	dir, index string
	env        []string
}

func newScratch(objects string) (*scratch, error) {
	dir, err := os.MkdirTemp("", "kyro-diff-")
	if err != nil {
		return nil, err
	}
	own := filepath.Join(dir, "objects")
	if err := os.Mkdir(own, 0o700); err != nil {
		os.RemoveAll(dir)
		return nil, err
	}
	if strings.ContainsRune(objects, os.PathListSeparator) || strings.HasPrefix(objects, `"`) {
		objects = `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(objects) + `"`
	}
	index := filepath.Join(dir, "index")
	return &scratch{dir: dir, index: index, env: []string{
		"GIT_INDEX_FILE=" + index, "GIT_OBJECT_DIRECTORY=" + own, "GIT_ALTERNATE_OBJECT_DIRECTORIES=" + objects,
	}}, nil
}

// run runs a git command and gives what it printed. Its error is git's own
// last word.
func (s *Source) run(ctx context.Context, in io.Reader, args ...string) (string, error) {
	cmd := s.git(ctx, args...)
	var out, errb bytes.Buffer
	cmd.Stdin, cmd.Stdout, cmd.Stderr = in, &out, &errb
	err := cmd.Run()
	return out.String(), said(ctx, err, errb.String())
}

// said is a failed command's error in git's own words.
func said(ctx context.Context, err error, text string) error {
	if err == nil || ctx.Err() != nil {
		return ctx.Err()
	}
	for _, l := range strings.Split(text, "\n") {
		if l = strings.TrimSpace(l); strings.HasPrefix(l, "fatal: ") || strings.HasPrefix(l, "error: ") {
			return errors.New("git could not read the changes: " + l[len("fatal: "):])
		}
	}
	return fmt.Errorf("git could not read the changes: %v", err)
}

// args is the git diff that shows the change, whatever the user's own git
// settings ask for.
func (s *Source) args(more ...string) []string {
	args := append([]string{"diff"}, more...)
	args = append(args, "-p", "-U3", "-M", "--no-color", "--no-ext-diff", "--no-textconv", "--submodule=short", "--src-prefix=a/", "--dst-prefix=b/")
	return append(append(append(args, s.what...), "--"), s.paths...)
}

// Files reads the change for the screen. When it takes longer than ctx
// allows it gives what it has, and says so.
func (s *Source) Files(ctx context.Context) (Result, error) {
	ctx2, stop := context.WithCancel(ctx)
	defer stop()
	cmd := s.git(ctx2, s.args("--raw", "--numstat", "-z")...)
	var errb bytes.Buffer
	cmd.Stderr = &errb
	out, err := cmd.StdoutPipe()
	if err != nil {
		return Result{}, err
	}
	if err := cmd.Start(); err != nil {
		return Result{}, said(ctx, err, "")
	}
	res, err := parse(out)
	stop() // it may have more to say than is kept
	werr := cmd.Wait()
	switch {
	case ctx.Err() != nil && len(res.Files) > 0:
		s.Notes = append(s.Notes, "Reading all of it took too long: some changes are not shown.")
	case ctx.Err() != nil:
		return res, errors.New("Reading the changes took too long, so nothing is shown.")
	case err != nil:
		return res, said(ctx, err, errb.String())
	case len(res.Files) == 0 && errb.Len() > 0 && werr != nil:
		if e := said(ctx, werr, errb.String()); strings.Contains(errb.String(), "fatal: ") {
			return res, e
		}
	}
	for i := range res.Files {
		f := &res.Files[i]
		f.Outside = s.outside[f.Path] || f.Old != "" && s.outside[f.Old]
	}
	return res, nil
}

// Patch writes the whole change as a plain patch, and says whether there
// was one.
func (s *Source) Patch(ctx context.Context, w io.Writer) (any bool, err error) {
	cmd := s.git(ctx, s.args()...)
	c := &counter{w: w}
	var errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = c, &errb
	err = said(ctx, cmd.Run(), errb.String())
	return c.n > 0, err
}

type counter struct {
	w io.Writer
	n int
}

func (c *counter) Write(b []byte) (int, error) {
	n, err := c.w.Write(b)
	c.n += n
	return n, err
}
