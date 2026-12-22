package ext

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
)

// A guide is a short note for the model that Kyro gives when its trigger
// fires, instead of keeping it in the system prompt where it is read once
// and forgotten. Guides are Markdown files with a front matter:
//
//	---
//	when: files
//	paths: ["**/migrations/**"]
//	---
//	Never edit an existing migration; add a new one.
//
// in ~/.kyro/guides/, <project>/.kyro/guides/ or a plugin's guides/ folder.
type Guide struct {
	Name   string
	When   string   // one of GuideTriggers
	Match  []string // words, or /regular expressions/
	Paths  []string // globs, relative to the project
	Once   string   // "turn" (default) or "session"
	Text   string
	Source string // user, project or plugin:<name>
	File   string

	words []string
	res   []*regexp.Regexp
}

// GuideTriggers are the moments a guide can be given, and what each one
// matches.
var GuideTriggers = map[string]string{
	"prompt":  "the user's message contains one of match",
	"files":   "a file matching paths is read, edited or written",
	"command": "a shell command containing one of match runs",
	"failure": "a tool call fails (with match: an error containing one of them)",
	"phase":   "a workflow phase named in match starts (no match: every phase)",
	"finish":  "the model is about to finish (with paths: only when a matching file changed)",
}

const (
	maxGuideText  = 1200 // characters of one guide given to the model
	maxGuideFiles = 100
)

// FindGuides reads the guides in userDir, projectDir (when not empty) and
// the plugins' guides folders. A project guide replaces a user guide of the
// same name, and both replace a plugin's.
func FindGuides(userDir, projectDir string, plugins ...SkillSource) (list []Guide, warnings []string) {
	byName := map[string]Guide{}
	sources := append(append([]SkillSource(nil), plugins...), SkillSource{Dir: userDir, Source: "user"}, SkillSource{Dir: projectDir, Source: "project"})
	for _, src := range sources {
		if src.Dir == "" {
			continue
		}
		entries, err := os.ReadDir(src.Dir)
		if err != nil {
			continue
		}
		n := 0
		for _, e := range entries {
			if e.IsDir() || !strings.HasSuffix(strings.ToLower(e.Name()), ".md") {
				continue
			}
			if n++; n > maxGuideFiles {
				warnings = append(warnings, fmt.Sprintf("%s: only the first %d guides are read", src.Dir, maxGuideFiles))
				break
			}
			g, warn, ok := ReadGuide(filepath.Join(src.Dir, e.Name()), src.Source)
			for _, w := range warn {
				warnings = append(warnings, e.Name()+": "+w)
			}
			if ok {
				byName[strings.ToLower(g.Name)] = g
			}
		}
	}
	for _, g := range byName {
		list = append(list, g)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Name < list[j].Name })
	return list, warnings
}

// ReadGuide reads one guide file. It is not used (ok false) when it has no
// text or its trigger cannot fire; warnings say why.
func ReadGuide(path, source string) (g Guide, warnings []string, ok bool) {
	b, err := readSmall(path)
	if err != nil {
		return g, []string{err.Error()}, false
	}
	front, body := splitFront(b)
	g = Guide{
		Name:   strings.TrimSpace(front["name"]),
		When:   strings.ToLower(strings.TrimSpace(front["when"])),
		Match:  splitList(front["match"]),
		Paths:  splitList(front["paths"]),
		Once:   strings.ToLower(strings.TrimSpace(front["once"])),
		Text:   strings.TrimSpace(body),
		Source: source,
		File:   path,
	}
	if g.Name == "" {
		g.Name = strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	}
	if g.Once != "session" {
		g.Once = "turn"
	}
	if _, known := GuideTriggers[g.When]; !known {
		return g, []string{fmt.Sprintf("when: %q is not a trigger (prompt, files, command, failure, phase, finish)", g.When)}, false
	}
	if g.Text == "" {
		return g, []string{"it has no text below the front matter"}, false
	}
	if len(g.Text) > maxGuideText {
		g.Text = strings.TrimSpace(g.Text[:maxGuideText]) + " […]"
		warnings = append(warnings, fmt.Sprintf("only its first %d characters are given: keep a guide to a few sentences", maxGuideText))
	}
	for _, m := range g.Match {
		if len(m) > 2 && strings.HasPrefix(m, "/") && (strings.HasSuffix(m, "/") || strings.HasSuffix(m, "/i")) {
			expr := strings.TrimSuffix(strings.TrimSuffix(m[1:], "i"), "/")
			if strings.HasSuffix(m, "/i") {
				expr = "(?i)" + expr
			}
			re, err := regexp.Compile(expr)
			if err != nil {
				warnings = append(warnings, fmt.Sprintf("match %s is not a valid regular expression: %v", m, err))
				continue
			}
			g.res = append(g.res, re)
			continue
		}
		g.words = append(g.words, strings.ToLower(m))
	}
	switch {
	case (g.When == "prompt" || g.When == "command") && len(g.words)+len(g.res) == 0:
		return g, append(warnings, "when: "+g.When+" needs match: the words that trigger it"), false
	case g.When == "files" && len(g.Paths) == 0:
		return g, append(warnings, "when: files needs paths: the files it is about"), false
	}
	return g, warnings, true
}

// Matches reports whether text contains one of the guide's words (any case)
// or matches one of its expressions. A guide without match matches anything.
func (g *Guide) Matches(text string) bool {
	if len(g.words)+len(g.res) == 0 {
		return true
	}
	low := strings.ToLower(text)
	for _, w := range g.words {
		if strings.Contains(low, w) {
			return true
		}
	}
	for _, re := range g.res {
		if re.MatchString(text) {
			return true
		}
	}
	return false
}

// splitList reads a front matter list: [a, "b"], a, b or YAML's "- a - b"
// (the indented lines splitFront joined).
func splitList(v string) []string {
	v = strings.TrimSpace(v)
	if v == "" {
		return nil
	}
	var parts []string
	switch {
	case strings.HasPrefix(v, "[") && strings.HasSuffix(v, "]"):
		parts = splitOutsideQuotes(v[1 : len(v)-1])
	case strings.HasPrefix(v, "- "):
		for _, p := range strings.Split(" "+v, " - ") {
			parts = append(parts, p)
		}
	default:
		parts = splitOutsideQuotes(v)
	}
	var out []string
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if len(p) >= 2 && (p[0] == '"' && p[len(p)-1] == '"' || p[0] == '\'' && p[len(p)-1] == '\'') {
			p = p[1 : len(p)-1]
		}
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

// splitOutsideQuotes splits on commas that are not inside quotes or a
// regular expression's slashes.
func splitOutsideQuotes(s string) []string {
	var out []string
	var cur strings.Builder
	var quote byte
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case quote != 0:
			if c == quote {
				quote = 0
			}
		case c == '"' || c == '\'':
			quote = c
		case c == '/' && strings.TrimSpace(cur.String()) == "":
			quote = '/'
		case c == ',':
			out = append(out, cur.String())
			cur.Reset()
			continue
		}
		cur.WriteByte(c)
	}
	return append(out, cur.String())
}

// Guides holds the loaded guides; it is safe to use from several turns.
type Guides struct {
	mu       sync.Mutex
	list     []Guide
	warnings []string
}

// Load reads the guides again from the same places FindGuides reads.
func (g *Guides) Load(userDir, projectDir string, plugins ...SkillSource) {
	list, warn := FindGuides(userDir, projectDir, plugins...)
	g.mu.Lock()
	g.list, g.warnings = list, warn
	g.mu.Unlock()
}

// List returns the guides.
func (g *Guides) List() []Guide {
	if g == nil {
		return nil
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	return append([]Guide(nil), g.list...)
}

// Warnings are the problems found when the guides were read.
func (g *Guides) Warnings() []string {
	if g == nil {
		return nil
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	return append([]string(nil), g.warnings...)
}
