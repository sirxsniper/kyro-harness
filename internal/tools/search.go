package tools

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

type GrepSearch struct{}

func (GrepSearch) Name() string { return "grep_search" }
func (GrepSearch) Description() string {
	return "Search file contents with an RE2 regex (no lookaround or backreferences) or plain text; results grouped by file, with line numbers. Skips hidden folders such as .kyro, and git-ignored files, unless path names them."
}
func (GrepSearch) Schema() map[string]any {
	return schema([]string{"pattern"}, map[string]any{
		"pattern": map[string]any{"type": "string"},
		"path":    prop("string", "A file or folder."),
		"glob":    prop("string", "Only files matching it, such as *.go."),
		"limit":   prop("integer", "Most hits (default 100)."),
		"literal": prop("boolean", "Plain text, not a regex."),
		"case":    map[string]any{"type": "string", "enum": []string{"smart", "sensitive", "insensitive"}, "description": "smart (default): sensitive only if the pattern has a capital."},
		"context": prop("integer", "Lines before and after each hit, 0 to 5."),
	})
}

// grepQuery is what a search looks for and how.
type grepQuery struct {
	pat     string
	literal bool // plain text, not a regex
	fold    string
	context int // lines shown before and after each hit
}

// errBadPattern is a pattern the search could not read as a regex.
var errBadPattern = errors.New("not a valid regex")

// badPatternNote follows the result of a pattern searched as plain text
// because it was not a valid regex.
const badPatternNote = "The pattern is not a valid RE2 regex, so it was searched as plain text."

// caseMode is how a search treats capitals: "sensitive", "insensitive", or
// "smart" (insensitive unless the pattern has a capital).
func caseMode(v string) string {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "sensitive", "case-sensitive", "exact":
		return "sensitive"
	case "insensitive", "case-insensitive", "ignore", "ignorecase":
		return "insensitive"
	}
	return "smart"
}

// foldsCase reports whether the query matches without regard to capitals.
func (q grepQuery) foldsCase() bool {
	switch q.fold {
	case "sensitive":
		return false
	case "insensitive":
		return true
	}
	escaped := false
	for _, r := range q.pat {
		switch {
		case escaped:
			escaped = false // \S or \W names a class, not a capital
		case r == '\\' && !q.literal:
			escaped = true
		case unicode.IsUpper(r):
			return false
		}
	}
	return true
}

func (GrepSearch) Run(ctx context.Context, env *Env, args map[string]any) Result {
	if h := env.host(); h != nil {
		return hostGrep(ctx, env, h, args)
	}
	pat := str(args, "pattern")
	if pat == "" {
		return errResult("pattern is required")
	}
	base := Resolve(env.Root, str(args, "path"))
	if r, bad := missingPath(env, args, base); bad {
		return r
	}
	limit := num(args, "limit", 100)
	if limit <= 0 || limit > 1000 {
		limit = 100
	}
	glob := str(args, "glob")
	q := grepQuery{pat: pat, literal: boolean(args, "literal"), fold: caseMode(str(args, "case")), context: min(max(num(args, "context", 0), 0), 5)}
	search := func(q grepQuery) ([]string, error) {
		if rg, e := exec.LookPath("rg"); e == nil {
			return ripgrep(ctx, rg, q, base, glob, limit)
		}
		return nativeGrep(ctx, q, base, glob, limit)
	}
	lines, err := search(q)
	plain := false
	if errors.Is(err, errBadPattern) && !q.literal {
		// Code searched for as it is written, "foo(" or "a[i]", is meant
		// as text: it is searched so, and the result says it was.
		q.literal, plain = true, true
		lines, err = search(q)
	}
	if err != nil {
		return errResult("search failed: %v", err)
	}
	if len(lines) == 0 {
		msg := noMatches(env.Root, base, pat)
		if plain {
			msg += " " + badPatternNote
		}
		return Result{Content: msg, Display: "no matches"}
	}
	hits := 0
	for i, l := range lines {
		if strings.HasPrefix(l, env.Root+string(filepath.Separator)) {
			lines[i] = strings.TrimPrefix(l, env.Root+string(filepath.Separator))
		}
		if isHit(l) {
			hits++
		}
	}
	out := groupByFile(lines)
	if plain {
		out = badPatternNote + "\n" + out
	}
	if hits >= limit {
		out += fmt.Sprintf("\n[stopped at %d matches; narrow the search]", limit)
	}
	out, _ = Cap(out, 30000)
	disp := countText(hits, "match", "matches")
	if plain {
		disp += " · as plain text"
	}
	return Result{Content: out, Display: disp}
}

// A search's lines are "path:line:text" for a hit, "path\x00line-text" for
// a line around one, and "--" between lines that are not next to each
// other.

// isHit reports whether a line of a search is a hit, not one around it.
func isHit(l string) bool { return l != "--" && !strings.Contains(l, "\x00") }

// missingPath refuses a search of a path that is not there: an empty answer
// would read as "no match".
func missingPath(env *Env, args map[string]any, base string) (Result, bool) {
	if strings.TrimSpace(str(args, "path")) == "" {
		return Result{}, false
	}
	if _, err := os.Stat(base); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return errResult("%s does not exist; give a folder or file in the project, or leave path out", Rel(env.Root, base)), true
		}
		return errResult("%s cannot be searched: %s", Rel(env.Root, base), sysReason(err)), true
	}
	return Result{}, false
}

// noMatches says a search found nothing, and where it looked: a search of
// a folder of the project skips its hidden and git-ignored files, which
// it says, while a path that names one of those, or a file, was searched
// as given.
func noMatches(root, base, pat string) string {
	where := ""
	if base != root {
		where = " in " + Rel(root, base)
	}
	if fi, err := os.Stat(base); err == nil && !fi.IsDir() || leftOut(root, base) {
		return "No matches for " + pat + where + "."
	}
	return "No matches for " + pat + where + " (hidden and git-ignored files were not searched)."
}

// leftOut reports whether a search of the project leaves path out: it, or
// a folder it is in, is hidden, one search never walks into, or ignored.
func leftOut(root, path string) bool {
	rel, err := filepath.Rel(root, path)
	if err != nil || rel == "." || strings.HasPrefix(rel, "..") {
		return false
	}
	ig := newIgnorer(root)
	p := root
	parts := strings.Split(rel, string(filepath.Separator))
	for i, part := range parts {
		p = filepath.Join(p, part)
		dir := i < len(parts)-1
		if !dir {
			if fi, err := os.Stat(p); err == nil && fi.IsDir() {
				dir = true
			}
		}
		if strings.HasPrefix(part, ".") || dir && SkipDirs[part] || ig.ignored(p, dir) {
			return true
		}
		if dir {
			ig.enter(p)
		}
	}
	return false
}

func ripgrep(ctx context.Context, rg string, q grepQuery, base, glob string, limit int) ([]string, error) {
	// --null ends each path with a zero byte, so a hit ("12:") and a line
	// around one ("11-") are told apart whatever the path holds.
	args := []string{"-n", "-H", "--null", "--no-heading", "--color", "never", "--max-columns", "400", "--max-columns-preview"}
	if q.foldsCase() {
		args = append(args, "-i")
	} else {
		args = append(args, "-s")
	}
	if q.literal {
		args = append(args, "-F")
	}
	if q.context > 0 {
		args = append(args, "-C", strconv.Itoa(q.context))
	}
	if glob != "" {
		args = append(args, "-g", glob)
	}
	args = append(args, "-e", q.pat, base)
	// Read as it comes and stop ripgrep once there are enough: a search
	// with millions of matches must not be held whole in memory first.
	rctx, cancel := context.WithCancel(ctx)
	defer cancel()
	cmd := exec.CommandContext(rctx, rg, args...)
	pipe, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	var lines []string
	hits := 0
	sc := bufio.NewScanner(pipe)
	sc.Buffer(make([]byte, 0, 64<<10), 4<<20)
	for hits < limit && sc.Scan() {
		l := sc.Text()
		if path, rest, ok := strings.Cut(l, "\x00"); ok {
			if i := strings.IndexAny(rest, ":-"); i > 0 && rest[i] == ':' {
				l = path + ":" + rest // a hit
				hits++
			}
		}
		lines = append(lines, l)
	}
	stopped := hits >= limit
	if stopped {
		cancel()
	}
	io.Copy(io.Discard, pipe)
	err = cmd.Wait()
	if err != nil && !stopped {
		if ee, ok := err.(*exec.ExitError); ok && ee.ExitCode() == 1 {
			return nil, nil // no matches
		}
		if strings.Contains(stderr.String(), "regex parse error") {
			return nil, errBadPattern
		}
		if stderr.Len() > 0 {
			return nil, fmt.Errorf("%s", strings.TrimSpace(stderr.String()))
		}
		if len(lines) == 0 {
			return nil, err
		}
	}
	return lines, nil
}

var reMatchLine = regexp.MustCompile(`^(.*?):(\d+):(.*)$`)

// groupByFile writes "path:line:text" matches under one heading per file,
// so a path is not repeated on every line of it.
// Lines around a hit are written "11- text", and a gap between them "--".
func groupByFile(lines []string) string {
	var b strings.Builder
	cur, gap := "", false
	for _, l := range lines {
		if l == "--" {
			gap = true
			continue
		}
		path, num, sep, text := "", "", ": ", ""
		if p, rest, ok := strings.Cut(l, "\x00"); ok {
			n, t, _ := strings.Cut(rest, "-")
			path, num, sep, text = p, n, "- ", t
		} else if m := reMatchLine.FindStringSubmatch(l); m != nil {
			path, num, text = m[1], m[2], m[3]
		} else {
			b.WriteString(l + "\n")
			cur, gap = "", false
			continue
		}
		if path != cur {
			cur = path
			b.WriteString(cur + "\n")
		} else if gap {
			b.WriteString("  --\n")
		}
		gap = false
		b.WriteString("  " + num + sep + text + "\n")
	}
	return strings.TrimRight(b.String(), "\n")
}

// nativeGrep searches without ripgrep, the way ripgrep does by default:
// hidden files and folders are left out (unless the glob names them),
// files ignored by .gitignore (in a git repository), .ignore or .rgignore
// too, and links are not followed. A path the search is given is searched
// whatever it is.
func nativeGrep(ctx context.Context, q grepQuery, base, glob string, limit int) ([]string, error) {
	pat := q.pat
	if q.literal {
		pat = regexp.QuoteMeta(pat)
	}
	if q.foldsCase() {
		pat = "(?i)" + pat
	}
	re, err := regexp.Compile(pat)
	if err != nil {
		return nil, errBadPattern
	}
	var gre *regexp.Regexp
	var hiddenParts []*regexp.Regexp // the parts of the glob that name hidden files or folders
	if glob != "" {
		if gre, err = globRegexp(glob); err != nil {
			return nil, err
		}
		for _, part := range strings.Split(glob, "/") {
			if strings.HasPrefix(part, ".") || strings.Contains(part, "{.") || strings.Contains(part, ",.") {
				if r, err := globRegexp(part); err == nil {
					hiddenParts = append(hiddenParts, r)
				}
			}
		}
	}
	hidden := func(name string) bool {
		if !strings.HasPrefix(name, ".") {
			return false
		}
		for _, r := range hiddenParts {
			if r.MatchString(name) {
				return false
			}
		}
		return true
	}
	// A folder the search is given as a link is searched where it leads;
	// the lines still name it as given.
	root := base
	if fi, err := os.Lstat(base); err == nil && fi.Mode()&fs.ModeSymlink != 0 {
		if st, err := os.Stat(base); err == nil && st.IsDir() {
			if real, err := filepath.EvalSymlinks(base); err == nil {
				root = real
			}
		}
	}
	var ig *ignorer
	var lines []string
	hits := 0
	walkErr := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if d.IsDir() {
			if p == root {
				ig = newIgnorer(root)
				return nil
			}
			if SkipDirs[d.Name()] || hidden(d.Name()) || ig.ignored(p, true) {
				return filepath.SkipDir
			}
			ig.enter(p)
			return nil
		}
		if p != root {
			if !d.Type().IsRegular() || hidden(d.Name()) || ig.ignored(p, false) {
				return nil // links, devices and pipes too
			}
		}
		if gre != nil {
			rel, _ := filepath.Rel(root, p)
			rel = filepath.ToSlash(rel)
			if !gre.MatchString(rel) && !gre.MatchString(filepath.Base(rel)) {
				return nil
			}
		}
		if fi, err := d.Info(); err != nil || fi.Size() > 4<<20 {
			return nil
		}
		f, err := os.Open(p)
		if err != nil {
			return nil
		}
		defer f.Close()
		shown := p
		if root != base {
			shown = base + strings.TrimPrefix(p, root)
		}
		sc := bufio.NewScanner(f)
		sc.Buffer(make([]byte, 0, 64<<10), 4<<20)
		n, last, after := 0, 0, 0 // last is the last line written
		var before []string       // the lines just above, for context
		for sc.Scan() {
			n++
			raw := sc.Text()
			if n == 1 && strings.IndexByte(raw, 0) >= 0 {
				return nil
			}
			t := raw
			if len(t) > 400 {
				t = cutBytes(t, 400) + "…"
			}
			// A zero byte later in a file, as in a PNG's text, is shown
			// as a replacement character: the lines use one to mark a
			// line around a hit.
			t = strings.ReplaceAll(t, "\x00", "\uFFFD")
			if !re.MatchString(raw) {
				if after > 0 {
					after--
					lines = append(lines, fmt.Sprintf("%s\x00%d-%s", shown, n, t))
					last = n
				} else if q.context > 0 {
					before = append(before, t)
					if len(before) > q.context {
						before = before[1:]
					}
				}
				continue
			}
			// A gap from the lines written before, in this file or the
			// one before it, is marked as ripgrep marks it.
			first := n - len(before)
			if q.context > 0 && (last > 0 && first > last+1 || last == 0 && hits > 0) {
				lines = append(lines, "--")
			}
			for i, bt := range before {
				lines = append(lines, fmt.Sprintf("%s\x00%d-%s", shown, first+i, bt))
			}
			before = before[:0]
			lines = append(lines, fmt.Sprintf("%s:%d:%s", shown, n, t))
			last, after = n, q.context
			if hits++; hits >= limit {
				return fs.SkipAll
			}
		}
		return nil
	})
	if walkErr != nil && walkErr != fs.SkipAll && ctx.Err() == nil {
		return lines, walkErr
	}
	return lines, nil
}

// ---- ignore files ---------------------------------------------------------------

// ignoreRule is one line of an ignore file, matched against a path
// relative to the folder that holds the file.
type ignoreRule struct {
	re      *regexp.Regexp
	negate  bool // "!": the path is searched after all
	dirOnly bool // a trailing "/": folders only
}

// ignoreList is the rules of one folder's ignore files.
type ignoreList struct {
	dir   string
	rules []ignoreRule
}

// ignorer says which paths a search leaves out by the ignore files of the
// folders on the way: .gitignore (only in a git repository, from its top
// down, with .git/info/exclude), .ignore and .rgignore, the deeper ones
// last. A nil ignorer leaves nothing out.
type ignorer struct {
	git    bool
	chains map[string][]ignoreList // a folder's lists and those of the folders above it
}

func newIgnorer(root string) *ignorer {
	ig := &ignorer{chains: map[string][]ignoreList{}}
	top := root
	for d := root; ; d = filepath.Dir(d) {
		if _, err := os.Stat(filepath.Join(d, ".git")); err == nil {
			ig.git, top = true, d
			break
		}
		if filepath.Dir(d) == d {
			break
		}
	}
	var dirs []string
	for d := root; ; d = filepath.Dir(d) {
		dirs = append([]string{d}, dirs...)
		if d == top || filepath.Dir(d) == d {
			break
		}
	}
	var chain []ignoreList
	for i, d := range dirs {
		if l := ig.load(d, i == 0 && ig.git); len(l.rules) > 0 {
			chain = append(chain, l)
		}
	}
	ig.chains[root] = chain
	return ig
}

// commonGit is the .git folder of the repository dir is the top of. In a git
// worktree .git is a file that names the worktree's own part of it
// ("gitdir: <path>"), and commondir in there leads to the shared one.
func commonGit(dir string) string {
	dotGit := filepath.Join(dir, ".git")
	b, err := os.ReadFile(dotGit)
	own, ok := strings.CutPrefix(strings.TrimSpace(string(b)), "gitdir:")
	if err != nil || !ok {
		return dotGit
	}
	if own = filepath.FromSlash(strings.TrimSpace(own)); !filepath.IsAbs(own) {
		own = filepath.Join(dir, own)
	}
	if b, err = os.ReadFile(filepath.Join(own, "commondir")); err != nil {
		return own // a submodule's: it has everything itself
	}
	common := filepath.FromSlash(strings.TrimSpace(string(b)))
	if !filepath.IsAbs(common) {
		common = filepath.Join(own, common)
	}
	return common
}

// load reads a folder's ignore files; top is the git repository's own
// folder, whose .git/info/exclude counts too.
func (ig *ignorer) load(dir string, top bool) ignoreList {
	var names []string
	if top {
		names = append(names, filepath.Join(commonGit(dir), "info", "exclude"))
	}
	if ig.git {
		names = append(names, ".gitignore")
	}
	names = append(names, ".ignore", ".rgignore")
	l := ignoreList{dir: dir}
	for _, n := range names {
		if !filepath.IsAbs(n) {
			n = filepath.Join(dir, n)
		}
		if b, err := os.ReadFile(n); err == nil {
			l.rules = append(l.rules, parseIgnore(string(b))...)
		}
	}
	return l
}

// enter notes a folder the search walks into, with its own ignore files.
func (ig *ignorer) enter(dir string) {
	if ig == nil {
		return
	}
	chain := ig.chains[filepath.Dir(dir)]
	if l := ig.load(dir, false); len(l.rules) > 0 {
		chain = append(chain[:len(chain):len(chain)], l)
	}
	ig.chains[dir] = chain
}

// ignored reports whether the ignore files leave p out; the last rule that
// matches decides. .git never counts as a file of the project, a worktree's
// or submodule's .git file no more than the folder.
func (ig *ignorer) ignored(p string, isDir bool) bool {
	if ig == nil {
		return false
	}
	if ig.git && filepath.Base(p) == ".git" {
		return true
	}
	out := false
	for _, l := range ig.chains[filepath.Dir(p)] {
		rel, err := filepath.Rel(l.dir, p)
		if err != nil {
			continue
		}
		rel = filepath.ToSlash(rel)
		for _, r := range l.rules {
			if (!r.dirOnly || isDir) && r.re.MatchString(rel) {
				out = !r.negate
			}
		}
	}
	return out
}

// parseIgnore reads the lines of an ignore file in the .gitignore format.
func parseIgnore(text string) []ignoreRule {
	var rules []ignoreRule
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSuffix(line, "\r")
		for strings.HasSuffix(line, " ") && !strings.HasSuffix(line, `\ `) {
			line = line[:len(line)-1]
		}
		if line == "" || line[0] == '#' {
			continue
		}
		var r ignoreRule
		switch {
		case line[0] == '!':
			r.negate, line = true, line[1:]
		case strings.HasPrefix(line, `\!`), strings.HasPrefix(line, `\#`):
			line = line[1:]
		}
		if strings.HasSuffix(line, "/") {
			r.dirOnly, line = true, strings.TrimRight(line, "/")
		}
		if line == "" {
			continue
		}
		// A pattern with a slash before its end is from the file's folder;
		// one without matches at any depth.
		if strings.Contains(line, "/") {
			line = strings.TrimPrefix(line, "/")
		} else {
			line = "**/" + line
		}
		re, err := ignoreRegexp(line)
		if err != nil {
			continue
		}
		r.re = re
		rules = append(rules, r)
	}
	return rules
}

// ignoreRegexp turns a .gitignore pattern into a regexp for a slash
// separated path: * and ? never match a slash, ** matches any folders.
func ignoreRegexp(pat string) (*regexp.Regexp, error) {
	var b strings.Builder
	b.WriteString("^")
	for i := 0; i < len(pat); i++ {
		c := pat[i]
		atStart := i == 0 || pat[i-1] == '/'
		switch {
		case c == '*' && atStart && strings.HasPrefix(pat[i:], "**/"):
			b.WriteString("(?:.*/)?")
			i += 2
		case c == '*' && atStart && pat[i:] == "**":
			b.WriteString(".*")
			i++
		case c == '*':
			b.WriteString("[^/]*")
		case c == '?':
			b.WriteString("[^/]")
		case c == '\\' && i+1 < len(pat):
			i++
			b.WriteString(regexp.QuoteMeta(pat[i : i+1]))
		case c == '[':
			j := i + 1
			if j < len(pat) && (pat[j] == '!' || pat[j] == '^') {
				j++
			}
			if j < len(pat) && pat[j] == ']' {
				j++
			}
			for j < len(pat) && pat[j] != ']' {
				j++
			}
			if j >= len(pat) {
				b.WriteString(`\[`)
				continue
			}
			body := pat[i+1 : j]
			b.WriteString("[")
			if body[0] == '!' || body[0] == '^' {
				b.WriteString("^/")
				body = body[1:]
			}
			for k := 0; k < len(body); k++ {
				if strings.IndexByte(`\[]^`, body[k]) >= 0 {
					b.WriteByte('\\')
				}
				b.WriteByte(body[k])
			}
			b.WriteString("]")
			i = j
		default:
			b.WriteString(regexp.QuoteMeta(pat[i : i+1]))
		}
	}
	b.WriteString("$")
	return regexp.Compile(b.String())
}
