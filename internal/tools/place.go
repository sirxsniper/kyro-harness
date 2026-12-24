package tools

import (
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf8"
)

// Where a change to a file happened, for its line on screen: "in
// handleLogin" for a change inside a function or type, "removes
// legacyLogin" or "adds limited" for a whole declaration taken out or put
// in, and "and 2 more" after the first when the change touched other
// places too. It is read from the file with simple patterns per language:
// the nearest declaration above a change that still holds it, judged by
// how far left the lines between them start. When unsure it says nothing.

// placeMax is about how many characters a place's name may take.
const placeMax = 30

// declPattern finds a declaration's name on its first line, as its first
// group. A loose one (a method, a constructor, a C function: a name and
// its parameters) also catches statements that look the same, so the
// words in notNames are not names to it.
type declPattern struct {
	re    *regexp.Regexp
	loose bool
}

func declStrict(re string) declPattern { return declPattern{re: regexp.MustCompile(re)} }
func declLoose(re string) declPattern  { return declPattern{re: regexp.MustCompile(re), loose: true} }

// declPatterns find a declaration's name on its first line, by language.
var declPatterns = map[string][]declPattern{
	"go": {
		declStrict(`^\s*func\s+(?:\([^)]*\)\s*)?([A-Za-z_]\w*)`),
		declStrict(`^\s*type\s+([A-Za-z_]\w*)`),
	},
	"js": {
		declStrict(`^\s*(?:export\s+)?(?:default\s+)?(?:async\s+)?function\b\s*\*?\s*([A-Za-z_$][\w$]*)`),
		declStrict(`^\s*(?:export\s+)?(?:default\s+)?(?:declare\s+)?(?:abstract\s+)?class\s+([A-Za-z_$][\w$]*)`),
		declStrict(`^\s*(?:export\s+)?(?:declare\s+)?interface\s+([A-Za-z_$][\w$]*)`),
		declStrict(`^\s*(?:export\s+)?(?:declare\s+)?type\s+([A-Za-z_$][\w$]*)\s*(?:<.*>)?\s*=`),
		declStrict(`^\s*(?:export\s+)?(?:declare\s+)?(?:const\s+)?enum\s+([A-Za-z_$][\w$]*)`),
		declStrict(`^\s*(?:export\s+)?(?:const|let|var)\s+([A-Za-z_$][\w$]*)\s*(?::[^=]*)?=\s*(?:async\s+)?(?:function\b|\([^)]*\)\s*(?::[^=]*)?=>|[A-Za-z_$][\w$]*\s*=>)`),
		// a method in a class: set in, a name, its parameters and a body;
		// parameters holding brackets of their own are a call taking a
		// callback (setTimeout(function () {), not a method
		declLoose(`^\s+(?:(?:public|private|protected|static|async|readonly|override|abstract|get|set)\s+)*\*?\s*([A-Za-z_$][\w$]*)\s*(?:<[^>]*>)?\s*\([^()]*\)\s*(?::\s*[^{=]+)?\{\s*$`),
	},
	"python": {
		declStrict(`^\s*(?:async\s+)?def\s+([A-Za-z_]\w*)`),
		declStrict(`^\s*class\s+([A-Za-z_]\w*)`),
	},
	"rust": {
		declStrict(`^\s*(?:pub(?:\([^)]*\))?\s+)?(?:(?:const|async|unsafe|extern(?:\s+"[^"]*")?)\s+)*fn\s+([A-Za-z_]\w*)`),
		declStrict(`^\s*(?:pub(?:\([^)]*\))?\s+)?(?:struct|enum|trait|union|type|mod)\s+([A-Za-z_]\w*)`),
		// impl Type, impl Trait for Type: the type
		declStrict(`^\s*(?:unsafe\s+)?impl\b(?:\s*<[^{]*?>)?\s+(?:[^{]*?\s+for\s+)?([A-Za-z_]\w*)`),
	},
	"java": { // Java and C#
		declStrict(`^\s*(?:(?:public|private|protected|internal|static|final|abstract|sealed|partial|readonly|unsafe|new|strictfp)\s+)*(?:class|interface|enum|record|struct|@interface)\s+([A-Za-z_]\w*)`),
		// a method: at least one modifier, a type, the name and its parameters
		declLoose(`^\s*(?:(?:public|private|protected|internal|static|final|abstract|virtual|override|async|synchronized|native|sealed|extern|unsafe|new|default)\s+)+(?:<[^>]+>\s+)?[\w<>\[\],.?]+\s+([A-Za-z_]\w*)\s*\(`),
		// a constructor
		declLoose(`^\s*(?:public|private|protected|internal)\s+([A-Z]\w*)\s*\(`),
	},
	"c": { // C and C++
		// a type, not a function returning one (struct config *load(...))
		// or a variable of one (struct config defaults = {)
		declStrict(`^\s*(?:template\s*<[^>]*>\s*)?(?:class|struct|union|enum(?:\s+class)?|namespace)\s+([A-Za-z_]\w*)[^;(=]*$`),
		// a function at the left edge: a type, the name and its parameters,
		// with no ; (that is a declaration of one, not the function)
		declLoose(`^(?:[A-Za-z_][\w:<>,]*[\s*&]+)+\**&?([A-Za-z_~][\w:~]*)\s*\([^;]*$`),
	},
	"php": {
		declStrict(`^\s*(?:(?:public|private|protected|static|final|abstract)\s+)*function\s+&?([A-Za-z_]\w*)`),
		declStrict(`^\s*(?:(?:final|abstract|readonly)\s+)*(?:class|interface|trait|enum)\s+([A-Za-z_]\w*)`),
	},
	"ruby": {
		declStrict(`^\s*def\s+(?:self\.)?([A-Za-z_]\w*[?!=]?)`),
		declStrict(`^\s*(?:class|module)\s+([A-Z]\w*(?:::[A-Z]\w*)*)`),
	},
}

// notNames are words the loose patterns catch that start statements, not
// declarations. A strict pattern's keyword says it is one, so there they
// are names like any other (Rust's fn new, Python's def delete).
var notNames = map[string]bool{"if": true, "for": true, "while": true, "switch": true, "catch": true, "return": true,
	"else": true, "do": true, "with": true, "sizeof": true, "function": true, "new": true, "typeof": true, "delete": true,
	"await": true, "yield": true, "throw": true, "case": true, "foreach": true, "using": true, "lock": true, "fixed": true}

// longLine is how long a line may be, in characters, and still be read
// for a declaration: a longer one is minified or generated code, whose
// first name says nothing of where a change in it is.
const longLine = 400

// reLabel is a label on a line of its own (outer:, public:), which a
// language with braces sets further left than the code it marks.
var reLabel = regexp.MustCompile(`^[A-Za-z_]\w*:$`)

// declLang is the language whose declaration patterns fit path, "" for
// none.
func declLang(path string) string {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".go":
		return "go"
	case ".js", ".mjs", ".cjs", ".jsx", ".ts", ".tsx", ".mts", ".cts":
		return "js"
	case ".py", ".pyi":
		return "python"
	case ".rs":
		return "rust"
	case ".java", ".cs":
		return "java"
	case ".c", ".h", ".cc", ".cpp", ".cxx", ".hpp", ".hh", ".hxx":
		return "c"
	case ".php":
		return "php"
	case ".rb":
		return "ruby"
	}
	return ""
}

// declName is the name a declaration's first line gives, "" when the line
// starts none.
func declName(lang, line string) string {
	if len(line) > longLine && utf8.RuneCountInString(line) > longLine {
		return ""
	}
	for _, p := range declPatterns[lang] {
		m := p.re.FindStringSubmatch(line)
		if m == nil || p.loose && notNames[m[1]] || m[1] == "extends" || m[1] == "implements" {
			continue // a class with no name (class extends Base) is not named extends
		}
		name := m[1]
		if i := strings.LastIndex(name, "::"); i >= 0 {
			name = name[i+2:] // Server::handle is handle, as a Go method is its own name
		}
		if name != "" {
			return name
		}
	}
	return ""
}

// quietLine is a line that says nothing about which block holds the lines
// below it: blank, a comment, a brace or bracket on its own, or a label.
func quietLine(lang, l string) bool {
	t := strings.TrimSpace(l)
	switch {
	case t == "" || t == "{" || strings.HasPrefix(t, ")"):
		return true
	case strings.HasPrefix(t, "//") || strings.HasPrefix(t, "/*") || strings.HasPrefix(t, "*") || strings.HasPrefix(t, "#"):
		return true
	case lang != "python" && lang != "ruby" && reLabel.MatchString(t):
		return true
	}
	return false
}

// enclosing is the name of the declaration that holds line at: the line
// itself when it starts one, else the nearest one above it that starts
// further left than every line between them. A line as far left as the
// change, or further, that starts nothing (a closing brace, an end, the
// next statement) means the change is in no declaration: "".
func enclosing(lang string, lines []string, at int) string {
	if at < 0 || at >= len(lines) {
		return ""
	}
	if n := declName(lang, lines[at]); n != "" {
		return n
	}
	least := 1 << 30
	if !quietLine(lang, lines[at]) {
		least = indentOf(lines[at])
	}
	for i := at - 1; i >= 0 && least > 0; i-- {
		if quietLine(lang, lines[i]) {
			continue
		}
		if ind := indentOf(lines[i]); ind < least {
			if n := declName(lang, lines[i]); n != "" {
				return n
			}
			least = ind
		}
	}
	return ""
}

// whole reports whether the declaration that starts on line at changed as
// a whole, body and all: every line after it, up to the next one that is
// kept and starts as far left, is in changed. That kept line may be a
// closing brace or an end the diff matched with another declaration's,
// when one replaced the other. end is where the declaration stops.
func whole(lines []string, at int, changed map[int]bool) (ok bool, end int) {
	ind := indentOf(lines[at])
	for i := at + 1; i < len(lines); i++ {
		t := strings.TrimSpace(lines[i])
		if changed[i] || t == "" || t == "{" {
			continue
		}
		return indentOf(lines[i]) <= ind, i
	}
	return true, len(lines)
}

// Place says where the change from old to new made to the file at path
// happened, for the change's line on screen; "" for a new file, a
// language it has no patterns for, or a change it cannot place.
func Place(path string, old, new []byte) string {
	if declLang(path) == "" || old == nil {
		return ""
	}
	return newLineChange(old, new).place(path)
}

// place is Place for this change to the file at path.
func (c *lineChange) place(path string) string {
	lang := declLang(path)
	if lang == "" || c.big {
		return "" // no patterns for the language, or the diff fell back to all removed and all added: no telling where
	}
	al, bl, ops := c.al, c.bl, c.ops
	removed, added := map[int]bool{}, map[int]bool{}
	var changed []int // the ops that change a line, in order
	for k, o := range ops {
		switch o.kind {
		case '-':
			removed[o.a] = true
			changed = append(changed, k)
		case '+':
			added[o.b] = true
			changed = append(changed, k)
		}
	}
	// The parts are the diff's own: changes close enough to share their
	// lines of context are one part, as the screen shows them.
	var places []string
	for start := 0; start < len(changed); {
		end := start + 1
		for end < len(changed) && changed[end]-changed[end-1] <= 2*diffContext+1 {
			end++
		}
		places = append(places, partPlaces(lang, al, bl, ops, changed[start:end], removed, added)...)
		start = end
	}
	first := ""
	for _, p := range places {
		if p != "" {
			first = p
			break
		}
	}
	if first == "" {
		return ""
	}
	seen, more := map[string]bool{first: true}, 0
	for _, p := range places {
		switch {
		case p == "":
			more++ // a part it cannot place is a place of its own
		case !seen[p]:
			seen[p] = true
			more++
		}
	}
	if more > 0 {
		first += fmt.Sprintf(" and %d more", more)
	}
	return first
}

// partPlaces are the places one part of a change touched: each whole
// declaration it removed or added, else the declaration holding it, else
// "" for a part it cannot place.
func partPlaces(lang string, al, bl []string, ops []diffOp, part []int, removed, added map[int]bool) []string {
	type decl struct {
		name string
		at   int
	}
	var gone, put []decl
	for _, k := range part {
		o := ops[k]
		if o.kind == '-' {
			if n := declName(lang, al[o.a]); n != "" {
				gone = append(gone, decl{n, o.a})
			}
		} else if n := declName(lang, bl[o.b]); n != "" {
			put = append(put, decl{n, o.b})
		}
	}
	named := func(list []decl, n string) bool {
		for _, d := range list {
			if d.name == n {
				return true
			}
		}
		return false
	}
	var out []string
	// Each whole declaration once: a method inside a class that went or
	// came with it is part of that class.
	wholes := func(list, other []decl, lines []string, changed map[int]bool, verb string) {
		past := -1
		for _, d := range list {
			if d.at < past || named(other, d.name) {
				continue
			}
			if ok, end := whole(lines, d.at, changed); ok {
				out = append(out, verb+shortName(d.name))
				past = end
			}
		}
	}
	wholes(gone, put, al, removed, "removes ")
	wholes(put, gone, bl, added, "adds ")
	if len(out) > 0 {
		return out
	}
	// The line the part is about: the first of its added lines, not blank,
	// that a declaration holds, in the file as it is now; failing that the
	// first such of its removed lines, in the file as it was. A part may
	// start outside every declaration (an import) and go on into one.
	for _, k := range part {
		if o := ops[k]; o.kind == '+' && strings.TrimSpace(bl[o.b]) != "" {
			if n := enclosing(lang, bl, o.b); n != "" {
				return []string{"in " + shortName(n)}
			}
		}
	}
	for _, k := range part {
		if o := ops[k]; o.kind == '-' && strings.TrimSpace(al[o.a]) != "" {
			if n := enclosing(lang, al, o.a); n != "" {
				return []string{"in " + shortName(n)}
			}
		}
	}
	// A part of blank lines only (one added inside a function, one taken
	// out) is placed by its first line, in the file it is in.
	lines, at := al, ops[part[0]].a
	for _, k := range part {
		if o := ops[k]; o.kind == '+' {
			lines, at = bl, o.b
			break
		}
	}
	if n := enclosing(lang, lines, at); n != "" {
		return []string{"in " + shortName(n)}
	}
	return []string{""}
}

// shortName keeps a name to about placeMax characters.
func shortName(n string) string {
	if utf8.RuneCountInString(n) <= placeMax {
		return n
	}
	r := []rune(n)
	return string(r[:placeMax-1]) + "…"
}

// atPlace puts where a change happened after the path its display starts
// with: "server.go  +7 -3" becomes "server.go · in handleLogin · +7 -3".
func atPlace(display, shown, place string) string {
	if place == "" || !strings.HasPrefix(display, shown) {
		return display
	}
	rest := strings.TrimLeft(display[len(shown):], " ·")
	if rest == "" {
		return shown + " · " + place
	}
	return shown + " · " + place + " · " + rest
}

// WithoutPlace is a change's display with its place taken out, for a line
// too narrow to hold it and the counts: the first part after the path,
// when it says where ("in ", "removes ", "adds "), goes.
func WithoutPlace(display string) string {
	path, rest, ok := strings.Cut(display, " · ")
	if !ok || !strings.HasPrefix(rest, "in ") && !strings.HasPrefix(rest, "removes ") && !strings.HasPrefix(rest, "adds ") {
		return display
	}
	if _, after, ok := strings.Cut(rest, " · "); ok {
		return path + " · " + after
	}
	return path
}
