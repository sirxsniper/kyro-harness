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
	"strings"
)

type GrepSearch struct{}

func (GrepSearch) Name() string { return "grep_search" }
func (GrepSearch) Description() string {
	return "Search file contents with a case-insensitive regex (RE2: no lookaround or backreferences). Hidden folders such as .kyro, and git-ignored files, are skipped unless path names them. Results are grouped by file, with line numbers."
}
func (GrepSearch) Schema() map[string]any {
	return schema([]string{"pattern"}, map[string]any{
		"pattern": map[string]any{"type": "string"},
		"path":    prop("string", "File or folder (default: the project)."),
		"glob":    prop("string", "Only files matching this glob, e.g. *.go."),
		"limit":   prop("integer", "Most lines returned (default 100)."),
	})
}

func (GrepSearch) Run(ctx context.Context, env *Env, args map[string]any) Result {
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
	var lines []string
	var err error
	if rg, e := exec.LookPath("rg"); e == nil {
		lines, err = ripgrep(ctx, rg, pat, base, glob, limit)
	} else {
		lines, err = nativeGrep(ctx, pat, base, glob, limit)
	}
	if err != nil {
		return errResult("search failed: %v", err)
	}
	if len(lines) == 0 {
		return Result{Content: noMatches(env.Root, base, pat), Display: "no matches"}
	}
	for i, l := range lines {
		if strings.HasPrefix(l, env.Root+string(filepath.Separator)) {
			lines[i] = strings.TrimPrefix(l, env.Root+string(filepath.Separator))
		}
	}
	out := groupByFile(lines)
	if len(lines) >= limit {
		out += fmt.Sprintf("\n[stopped at %d matches; narrow the search]", limit)
	}
	out, _ = Cap(out, 30000)
	return Result{Content: out, Display: countText(len(lines), "match", "matches")}
}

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
		return errResult("cannot search %s: %v", Rel(env.Root, base), err), true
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

func ripgrep(ctx context.Context, rg, pat, base, glob string, limit int) ([]string, error) {
	args := []string{"-n", "-i", "--no-heading", "--color", "never", "--max-columns", "400", "--max-columns-preview"}
	if glob != "" {
		args = append(args, "-g", glob)
	}
	args = append(args, "-e", pat, base)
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
	sc := bufio.NewScanner(pipe)
	sc.Buffer(make([]byte, 0, 64<<10), 4<<20)
	for len(lines) < limit && sc.Scan() {
		lines = append(lines, sc.Text())
	}
	stopped := len(lines) >= limit
	if stopped {
		cancel()
	}
	io.Copy(io.Discard, pipe)
	err = cmd.Wait()
	if err != nil && !stopped {
		if ee, ok := err.(*exec.ExitError); ok && ee.ExitCode() == 1 {
			return nil, nil // no matches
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
func groupByFile(lines []string) string {
	var b strings.Builder
	cur := ""
	for _, l := range lines {
		m := reMatchLine.FindStringSubmatch(l)
		if m == nil {
			b.WriteString(l + "\n")
			cur = ""
			continue
		}
		if m[1] != cur {
			cur = m[1]
			b.WriteString(cur + "\n")
		}
		b.WriteString("  " + m[2] + ": " + m[3] + "\n")
	}
	return strings.TrimRight(b.String(), "\n")
}

// nativeGrep searches without ripgrep, the way ripgrep does by default:
// hidden files and folders are left out (unless the glob names them),
// files ignored by .gitignore (in a git repository), .ignore or .rgignore
// too, and links are not followed. A path the search is given is searched
// whatever it is.
func nativeGrep(ctx context.Context, pat, base, glob string, limit int) ([]string, error) {
	re, err := regexp.Compile("(?i)" + pat)
	if err != nil {
		return nil, fmt.Errorf("bad pattern: %v", err)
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
		n := 0
		for sc.Scan() {
			n++
			t := sc.Text()
			if n == 1 && strings.IndexByte(t, 0) >= 0 {
				return nil
			}
			if re.MatchString(t) {
				if len(t) > 400 {
					t = cutBytes(t, 400) + "…"
				}
				lines = append(lines, fmt.Sprintf("%s:%d:%s", shown, n, t))
				if len(lines) >= limit {
					return fs.SkipAll
				}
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

// load reads a folder's ignore files; top is the git repository's own
// folder, whose .git/info/exclude counts too.
func (ig *ignorer) load(dir string, top bool) ignoreList {
	var names []string
	if top {
		names = append(names, filepath.Join(".git", "info", "exclude"))
	}
	if ig.git {
		names = append(names, ".gitignore")
	}
	names = append(names, ".ignore", ".rgignore")
	l := ignoreList{dir: dir}
	for _, n := range names {
		if b, err := os.ReadFile(filepath.Join(dir, n)); err == nil {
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
// matches decides.
func (ig *ignorer) ignored(p string, isDir bool) bool {
	if ig == nil {
		return false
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
