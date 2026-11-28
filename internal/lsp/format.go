package lsp

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"
)

// report formats diagnostics for the model.
type report struct {
	server string
	root   string
	path   string                  // the file that changed
	file   []Diagnostic            // its diagnostics
	others map[string][]Diagnostic // other files: only their errors are shown
	all    bool                    // every severity, not only errors and warnings
	limit  int
	lineOf func(path string, line int) string
}

type problem struct {
	path string
	own  bool // in the changed file
	d    Diagnostic
	sev  int
}

func severity(d Diagnostic) int {
	if d.Severity < SevError || d.Severity > SevHint {
		return SevError // no severity: the protocol leaves it to the client
	}
	return d.Severity
}

var severityNames = map[int]string{SevError: "error", SevWarning: "warning", SevInfo: "info", SevHint: "hint"}

// format returns the problem lines (errors first, at most limit) and how
// many problems there are in all.
func (r report) format() (string, int) {
	var ps []problem
	for _, d := range r.file {
		s := severity(d)
		if r.all || s <= SevWarning {
			ps = append(ps, problem{path: r.path, own: true, d: d, sev: s})
		}
	}
	for p, list := range r.others {
		for _, d := range list {
			if s := severity(d); s == SevError {
				ps = append(ps, problem{path: p, d: d, sev: s})
			}
		}
	}
	sort.SliceStable(ps, func(i, j int) bool {
		a, b := ps[i], ps[j]
		if a.sev != b.sev {
			return a.sev < b.sev
		}
		if a.own != b.own {
			return a.own
		}
		if a.path != b.path {
			return a.path < b.path
		}
		if a.d.Range.Start.Line != b.d.Range.Start.Line {
			return a.d.Range.Start.Line < b.d.Range.Start.Line
		}
		return a.d.Range.Start.Character < b.d.Range.Start.Character
	})
	rel := relPath(r.root, r.path)
	if len(ps) == 0 {
		if r.all {
			return fmt.Sprintf("%s reports no problems in %s.", r.server, rel), 0
		}
		return fmt.Sprintf("%s reports no errors or warnings in %s.", r.server, rel), 0
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s reports %d problem%s:\n", r.server, len(ps), plural(len(ps)))
	for i, p := range ps {
		if i == r.limit {
			fmt.Fprintf(&b, "… and %d more\n", len(ps)-r.limit)
			break
		}
		line := ""
		if r.lineOf != nil {
			line = r.lineOf(p.path, p.d.Range.Start.Line)
		}
		col := charColumn(line, p.d.Range.Start.Character)
		fmt.Fprintf(&b, "%s:%d:%d %s: %s\n", relPath(r.root, p.path), p.d.Range.Start.Line+1, col, severityNames[p.sev], oneLine(p.d.Message, 300))
	}
	return strings.TrimRight(b.String(), "\n"), len(ps)
}

// formatSymbols lists an outline, children indented under their parent.
func formatSymbols(rel string, syms []Symbol, limit int) (string, int) {
	var b strings.Builder
	n := 0
	var walk func(list []Symbol, depth int)
	walk = func(list []Symbol, depth int) {
		for _, s := range list {
			n++
			if n <= limit {
				line := fmt.Sprintf("%s%d: %s %s", strings.Repeat("  ", depth), s.Range.Start.Line+1, KindName(s.Kind), s.Name)
				if d := oneLine(s.Detail, 100); d != "" {
					line += "  " + d
				}
				b.WriteString(line + "\n")
			}
			walk(s.Children, depth+1)
		}
	}
	walk(syms, 0)
	if n == 0 {
		return "No symbols in " + rel + ".", 0
	}
	if n > limit {
		fmt.Fprintf(&b, "… and %d more\n", n-limit)
	}
	return fmt.Sprintf("Symbols in %s (line: kind name):\n%s", rel, strings.TrimRight(b.String(), "\n")), n
}

// formatLocations lists locations as path:line:col with the line's text.
func (m *Manager) formatLocations(locs []Location, lines *lineCache, sorted bool, limit int) (string, int) {
	type loc struct {
		path      string
		line, u16 int
	}
	seen := map[loc]bool{}
	var list []loc
	for _, l := range locs {
		k := loc{canonical(URIToPath(l.URI)), l.Range.Start.Line, l.Range.Start.Character}
		if !seen[k] {
			seen[k] = true
			list = append(list, k)
		}
	}
	if sorted {
		sort.SliceStable(list, func(i, j int) bool {
			if list[i].path != list[j].path {
				return list[i].path < list[j].path
			}
			if list[i].line != list[j].line {
				return list[i].line < list[j].line
			}
			return list[i].u16 < list[j].u16
		})
	}
	var b strings.Builder
	for i, l := range list {
		if i == limit {
			fmt.Fprintf(&b, "… and %d more\n", len(list)-limit)
			break
		}
		text := lines.get(l.path, l.line)
		fmt.Fprintf(&b, "%s:%d:%d: %s\n", relPath(m.root, l.path), l.line+1, charColumn(text, l.u16), oneLine(text, 200))
	}
	return strings.TrimRight(b.String(), "\n"), len(list)
}

// lineCache reads lines of files: the server's copy for open files, else the
// file on disk.
type lineCache struct {
	c     *Client
	files map[string][]string
}

func (m *Manager) lines(c *Client) *lineCache {
	return &lineCache{c: c, files: map[string][]string{}}
}

func (l *lineCache) get(path string, line int) string {
	ls, ok := l.files[path]
	if !ok {
		text, open := l.c.text(path)
		if !open {
			if b, err := os.ReadFile(path); err == nil && len(b) < 8<<20 {
				text = string(b)
			}
		}
		ls = strings.Split(text, "\n")
		l.files[path] = ls
	}
	if line < 0 || line >= len(ls) {
		return ""
	}
	return strings.TrimRight(ls[line], "\r")
}

// relPath shows a path relative to root when it is inside it, with
// forward slashes, as the file tools give it: the model copies it into
// shell commands, and the Git Bash of Windows drops the backslashes of an
// unquoted path.
func relPath(root, p string) string {
	if r, err := filepath.Rel(root, p); err == nil && !strings.HasPrefix(r, "..") {
		return filepath.ToSlash(r)
	}
	return filepath.ToSlash(p)
}

// oneLine collapses whitespace and cuts long text.
func oneLine(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if len([]rune(s)) > n {
		s = string([]rune(s)[:n]) + "…"
	}
	return s
}

func capText(s string, n int) (string, bool) {
	if len(s) <= n {
		return s, false
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n] + "\n[cut]", true
}

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}
