package tools

import (
	"bytes"
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"regexp"
	"strings"
)

// foundDef is a definition as it stands in a file: the names it gives, its
// signature on one line, and the definition it is a member of (-1: none).
type foundDef struct {
	names []string
	sig   string
	line  int
	in    int
}

// sigMax is how long a signature may be on the map.
const sigMax = 160

// codeLang is how the definitions of a language are read where Go's own
// parser cannot: by the shape of a line at the level where definitions
// stand, comments and strings taken out first.
type codeLang struct {
	name   string // files of one language refer to each other
	hash   bool   // # starts a comment
	slash  bool   // // and /* */ are comments
	triple bool   // """ holds text of many lines
	tick   bool   // ` holds text of many lines
	colon  bool   // a body starts with a colon, not a brace
	rules  []defRule
}

// defRule finds one kind of definition; its first group is the name.
type defRule struct {
	re     *regexp.Regexp
	holds  bool // other definitions stand in it: a class, a namespace
	inside bool // only as a member of one that holds others
	outer  bool // only outside one
	value  bool // what follows "=" is its value, not its signature
}

func rx(s string) *regexp.Regexp { return regexp.MustCompile(s) }

// memberRule is a method or a constructor of Java and C#.
var memberRule = defRule{inside: true, re: rx(`^(?:@\w+(?:\([^)]*\))?\s+|\[[^\]]*\]\s*)*(?:(?:public|private|protected|internal|static|final|abstract|synchronized|default|native|async|override|virtual|sealed|partial|extern|unsafe|new)\s+)*(?:<[^>]+>\s+)?(?:[\w<>\[\],.?]+\s+)*(\w+)\s*(?:<[^>]*>)?\s*\([^=]*$`)}

var (
	langGo = &codeLang{name: "Go", slash: true, tick: true}
	langJS = &codeLang{name: "JavaScript", slash: true, tick: true, rules: []defRule{
		{re: rx(`^(?:export\s+)?(?:default\s+)?(?:declare\s+)?(?:async\s+)?function\s*\*?\s*([\w$]+)`)},
		{re: rx(`^(?:export\s+)?(?:default\s+)?(?:declare\s+)?(?:abstract\s+)?class\s+([\w$]+)`), holds: true},
		{re: rx(`^(?:export\s+)?(?:declare\s+)?namespace\s+([\w$.]+)`), holds: true},
		{re: rx(`^(?:export\s+)?(?:default\s+)?(?:declare\s+)?(?:const\s+)?(?:interface|enum)\s+([\w$]+)`)},
		{re: rx(`^(?:export\s+)?(?:declare\s+)?type\s+([\w$]+)[^=]*=`)},
		{re: rx(`^(?:export\s+)?(?:const|let|var)\s+([\w$]+)[^=]*=\s*(?:async\s*)?(?:function\b|\([^)]*$|\([^=]*\)[^=]*=>|[\w$]+\s*=>)`), outer: true},
		{re: rx(`^export\s+(?:declare\s+)?(?:const|let|var)\s+([\w$]+)`), value: true},
		{re: rx(`^(?:(?:public|private|protected|static|async|override|abstract|get|set)\s+)*\*?\s*(#?[\w$]+)\s*(?:<[^>]*>)?\([^;]*$`), inside: true},
	}}
	langPython = &codeLang{name: "Python", hash: true, triple: true, colon: true, rules: []defRule{
		{re: rx(`^(?:async\s+)?def\s+(\w+)`)},
		{re: rx(`^class\s+(\w+)`), holds: true},
		{re: rx(`^([A-Z][A-Z0-9_]+)\s*(?::[^=]*)?=(?:[^=]|$)`), outer: true, value: true},
	}}
	langRust = &codeLang{name: "Rust", slash: true, rules: []defRule{
		{re: rx(`^(?:pub(?:\([^)]*\))?\s+)?(?:(?:default|const|async|unsafe|extern)\s+)*fn\s+(\w+)`)},
		{re: rx(`^(?:pub(?:\([^)]*\))?\s+)?(?:unsafe\s+)?trait\s+(\w+)`), holds: true},
		{re: rx(`^(?:pub(?:\([^)]*\))?\s+)?(?:struct|enum|union|type)\s+(\w+)`)},
		{re: rx(`^(?:pub(?:\([^)]*\))?\s+)?mod\s+(\w+)\s*\{`), holds: true},
		{re: rx(`^(?:unsafe\s+)?impl\b()`), holds: true},
		{re: rx(`^(?:pub(?:\([^)]*\))?\s+)?(?:const|static)\s+(?:mut\s+)?(\w+)\s*:`), value: true},
		{re: rx(`^macro_rules!\s*(\w+)`)},
	}}
	langC = &codeLang{name: "C", slash: true, rules: []defRule{
		{re: rx(`^#\s*define\s+(\w+)(?:\([^)]*\))?\s+\S`), value: true},
		{re: rx(`^namespace\s+([\w:]+)`), holds: true},
		{re: rx(`^(?:typedef\s+)?(?:template\s*<.*>\s*)?(?:struct|class|union|enum(?:\s+class)?)\s+(?:[A-Z][A-Z0-9_]+\s+)?(\w+)\s*(?:final\s*)?(?::[^:].*|\{.*)?$`), holds: true},
		{re: rx(`^using\s+(\w+)\s*=`)},
		{re: rx(`^[A-Za-z_][\w\s*&:<>,~\[\]]*?[\s*&]((?:\w+::)*~?\w+)\s*\([^;]*$`)},
		{re: rx(`^((?:\w+::)+~?\w+)\s*\([^;]*$`)},
	}}
	// A header's prototypes are what other files use.
	langCHeader = &codeLang{name: "C", slash: true, rules: append(langC.rules[:len(langC.rules):len(langC.rules)],
		defRule{re: rx(`^[A-Za-z_][\w\s*&:<>,~\[\]]*?[\s*&](~?\w+)\s*\([^{]*;`)},
		defRule{re: rx(`^(~?\w+)\s*\([^=]*[;{]`), inside: true})}
	langPHP = &codeLang{name: "PHP", slash: true, hash: true, rules: []defRule{
		{re: rx(`^(?:(?:abstract|final|readonly)\s+)*(?:class|interface|trait|enum)\s+(\w+)`), holds: true},
		{re: rx(`^(?:(?:public|private|protected|static|abstract|final)\s+)*function\s+&?\s*(\w+)`)},
		{re: rx(`^(?:(?:public|private|protected|final)\s+)*const\s+(?:\w+\s+)?(\w+)\s*=`), value: true},
	}}
	langJava = &codeLang{name: "Java", slash: true, triple: true, rules: []defRule{
		{re: rx(`^(?:@\w+(?:\([^)]*\))?\s+)*(?:(?:public|private|protected|static|final|abstract|sealed|non-sealed|strictfp)\s+)*(?:class|interface|enum|record|@interface)\s+(\w+)`), holds: true},
		memberRule,
	}}
	langCSharp = &codeLang{name: "C#", slash: true, triple: true, rules: []defRule{
		{re: rx(`^namespace\s+([\w.]+)\s*(?:\{.*)?$`), holds: true},
		{re: rx(`^(?:\[[^\]]*\]\s*)*(?:(?:public|private|protected|internal|static|sealed|abstract|partial|readonly|ref|file|unsafe)\s+)*(?:class|interface|struct|enum|record(?:\s+(?:class|struct))?)\s+(\w+)`), holds: true},
		{re: rx(`^(?:(?:public|protected|internal|static|virtual|override|abstract|required|new)\s+)+[\w<>\[\],.?\s]+?\s(\w+)\s*(?:\{\s*get\b.*|\{\s*$|=>.*)`), inside: true},
		memberRule,
	}}
)

// codeLangs are the languages the map reads, by extension.
var codeLangs = map[string]*codeLang{
	".go": langGo,
	".ts": langJS, ".tsx": langJS, ".js": langJS, ".jsx": langJS, ".mjs": langJS, ".cjs": langJS, ".mts": langJS, ".cts": langJS,
	".py": langPython, ".pyi": langPython, ".rs": langRust, ".php": langPHP, ".java": langJava, ".cs": langCSharp,
	".c": langC, ".cc": langC, ".cpp": langC, ".cxx": langC, ".h": langCHeader, ".hh": langCHeader, ".hpp": langCHeader, ".hxx": langCHeader,
}

// codeLangOf is the language of a file by its name, nil for one the map
// does not read.
func codeLangOf(name string) *codeLang {
	low := strings.ToLower(name)
	if strings.Contains(low, ".min.") {
		return nil
	}
	return codeLangs[filepath.Ext(low)]
}

// notDefs are words a pattern can take for a name: they start a statement.
var notDefs = map[string]bool{"if": true, "else": true, "for": true, "foreach": true, "while": true, "switch": true, "catch": true, "return": true,
	"function": true, "new": true, "throw": true, "do": true, "try": true, "using": true, "lock": true, "sizeof": true, "defined": true, "await": true,
	"super": true, "this": true, "assert": true, "delete": true, "__attribute__": true, "__declspec": true}

var (
	// statement is the start of a line that is one, whatever follows it.
	statement = rx(`^(?:return|else|throw|goto|case|delete|yield|await)\b`)
	// cAccess is a label among the members of a C++ class.
	cAccess = rx(`^(?:public|private|protected|signals)\b[\w\s]*:`)
	// cTypedef is the end of a C type that is named after its body.
	cTypedef = rx(`^\}\s*(\w+)\s*;`)
	// defineSig is a C macro without what it stands for.
	defineSig = rx(`^#\s*define\s+\w+(?:\([^)]*\))?`)
)

// readDefs finds the definitions of a file. bare is src with its comments
// and strings taken out.
func readDefs(l *codeLang, src, bare []byte) []foundDef {
	if l == langGo {
		return goDefs(src)
	}
	type holder struct{ indent, member, def int }
	var held []holder
	var defs []foundDef
	line := 0
	for at := 0; at < len(bare); {
		end := len(bare)
		if i := bytes.IndexByte(bare[at:], '\n'); i >= 0 {
			end = at + i
		}
		start := at
		line++
		at = end + 1
		indent, body := leadOf(strings.TrimRight(string(bare[start:end]), " \t\r"))
		if body == "" {
			continue
		}
		if strings.IndexByte("{})]", body[0]) >= 0 {
			if m := cTypedef.FindStringSubmatch(body); m != nil && l.name == "C" && indent == 0 {
				defs = append(defs, foundDef{names: []string{m[1]}, sig: "typedef " + m[1], line: line, in: -1})
			}
			continue
		}
		if l.name == "C" && cAccess.MatchString(body) {
			continue
		}
		for len(held) > 0 && indent <= held[len(held)-1].indent {
			held = held[:len(held)-1]
		}
		in := -1
		if n := len(held); n > 0 {
			h := &held[n-1]
			if h.member < 0 {
				h.member = indent
			}
			if indent != h.member {
				continue
			}
			in = h.def
		} else if indent != 0 {
			continue
		}
		if statement.MatchString(body) {
			continue
		}
		for _, r := range l.rules {
			if r.inside && in < 0 || r.outer && in >= 0 {
				continue
			}
			m := r.re.FindStringSubmatch(body)
			if m == nil || notDefs[m[1]] || strings.Contains(m[1], "~") {
				continue
			}
			d := foundDef{sig: signature(l, src, bare, start, r.value), line: line, in: in}
			name := m[1]
			if i := strings.LastIndexAny(name, ":."); i >= 0 {
				name = name[i+1:] // Class::method, a.b
			}
			if name = strings.TrimLeft(name, "#"); name != "" {
				d.names = []string{name}
			}
			defs = append(defs, d)
			if r.holds {
				held = append(held, holder{indent, -1, len(defs) - 1})
			}
			break
		}
	}
	return defs
}

// leadOf is how far a line is in, a tab being four spaces, and the rest.
func leadOf(s string) (int, string) {
	n := 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case ' ':
			n++
		case '\t':
			n += 4
		default:
			return n, s[i:]
		}
	}
	return n, ""
}

// signature is the definition that starts at a line, up to its body or its
// value, on one line.
func signature(l *codeLang, src, bare []byte, at int, value bool) string {
	end, depth, lines := at, 0, 0
scan:
	for ; end < len(bare); end++ {
		switch bare[end] {
		case '(', '[':
			depth++
		case ')', ']':
			depth--
		case '{', ';':
			if depth <= 0 {
				break scan
			}
		case ':':
			if l.colon && depth <= 0 && !value {
				break scan
			}
		case '=':
			if value {
				break scan
			}
		case '\n':
			if lines++; depth <= 0 || lines > 8 {
				break scan
			}
		}
	}
	text := src[at:end]
	if bytes.Contains(text, []byte("//")) || bytes.Contains(text, []byte("/*")) || l.hash && bytes.IndexByte(text, '#') >= 0 {
		text = bare[at:end]
	}
	s := strings.TrimSpace(strings.TrimSuffix(sigLine(string(text)), "=>"))
	if value && strings.HasPrefix(s, "#") {
		s = defineSig.FindString(s)
	}
	if strings.HasSuffix(s, "<") || strings.HasSuffix(s, ":") {
		s += " …" // cut at a type in braces, not at its body
	}
	return s
}

// sigLine is a signature on one line, cut where it is too long.
func sigLine(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	s = strings.NewReplacer("( ", "(", ", )", ")", " )", ")").Replace(s)
	if len(s) > sigMax {
		s = cutBytes(s, sigMax) + "…"
	}
	return s
}

// goDefs finds the definitions of a Go file with Go's own parser.
func goDefs(src []byte) []foundDef {
	fset := token.NewFileSet()
	f, _ := parser.ParseFile(fset, "", src, parser.SkipObjectResolution)
	if f == nil {
		return nil
	}
	text := func(from, to token.Pos) string {
		a, b := fset.PositionFor(from, false).Offset, fset.PositionFor(to, false).Offset
		if a < 0 || b > len(src) || a >= b {
			return ""
		}
		return sigLine(string(src[a:b]))
	}
	line := func(p token.Pos) int { return fset.PositionFor(p, false).Line }
	var defs []foundDef
	add := func(line int, sig string, names ...string) {
		defs = append(defs, foundDef{names: names, sig: sig, line: line, in: -1})
	}
	for _, d := range f.Decls {
		switch d := d.(type) {
		case *ast.FuncDecl:
			end := d.End()
			if d.Body != nil {
				end = d.Body.Pos()
			}
			add(line(d.Pos()), text(d.Pos(), end), d.Name.Name)
		case *ast.GenDecl:
			var names []string
			at := 0
			for _, s := range d.Specs {
				switch s := s.(type) {
				case *ast.TypeSpec:
					sig := "type " + text(s.Pos(), s.End())
					switch t := s.Type.(type) {
					case *ast.StructType:
						sig = "type " + text(s.Pos(), t.Pos()) + " struct"
					case *ast.InterfaceType:
						sig = sigLine("type " + text(s.Pos(), t.Pos()) + " interface{ " + strings.Join(methodNames(t), ", ") + " }")
					}
					add(line(s.Pos()), sig, s.Name.Name)
				case *ast.ValueSpec:
					for _, n := range s.Names {
						if n.Name == "_" {
							continue
						}
						if at == 0 {
							at = line(n.Pos())
						}
						names = append(names, n.Name)
					}
				}
			}
			if len(names) > 0 {
				add(at, sigLine(d.Tok.String()+" "+strings.Join(names, ", ")), names...)
			}
		}
	}
	return defs
}

func methodNames(t *ast.InterfaceType) []string {
	var out []string
	for _, m := range t.Methods.List {
		for _, n := range m.Names {
			out = append(out, n.Name)
		}
	}
	return out
}

// bareCode is src with the comments and the text of strings made spaces, so
// a word in them is neither a definition nor a use. Every byte stays where
// it was. A plain string ends with its line at the latest.
func bareCode(l *codeLang, src []byte) []byte {
	out := append([]byte(nil), src...)
	blank := func(from, to int) int {
		to = min(to, len(out))
		for i := from; i < to; i++ {
			if out[i] != '\n' {
				out[i] = ' '
			}
		}
		return to
	}
	until := func(from int, mark string) int {
		from = min(from, len(src))
		if i := bytes.Index(src[from:], []byte(mark)); i >= 0 {
			return from + i + len(mark)
		}
		return len(src)
	}
	last := byte('\n') // the last byte of code that is not a space
	for i := 0; i < len(src); {
		c, next := src[i], byte(0)
		if i+1 < len(src) {
			next = src[i+1]
		}
		switch {
		case l.slash && c == '/' && next == '/', l.hash && c == '#' && !(next == '[' && l == langPHP):
			i = blank(i, until(i, "\n"))
			continue
		case l.slash && c == '/' && next == '*':
			i = blank(i, until(i+2, "*/"))
			continue
		case l.triple && (c == '"' || c == '\'' && l == langPython) && bytes.HasPrefix(src[i:], []byte{c, c, c}):
			i = blank(i, until(i+3, string([]byte{c, c, c})))
			continue
		case l.tick && c == '`':
			i, last = blank(i, tickEnd(src, i, l == langGo)), c
			continue
		case c == '\'' && (l == langRust && next != '\\' && !(i+2 < len(src) && src[i+2] == '\'') || l.name == "C" && i > 0 && hexByte(src[i-1])):
			// a lifetime, or the mark between the digits of a number
		case c == '"' || c == '\'':
			i, last = blank(i, quoteEnd(src, i, c)), c
			continue
		case l == langJS && c == '/' && strings.IndexByte("(,=:[!&|?{};\n", last) >= 0:
			i, last = blank(i, quoteEnd(src, i, c)), c // a regular expression
			continue
		}
		if c != ' ' && c != '\t' && c != '\r' && c != '\n' {
			last = c
		}
		i++
	}
	return out
}

func hexByte(c byte) bool {
	return c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F'
}

// quoteEnd is where the string that starts at i ends: after its closing
// mark, or at the end of its line.
func quoteEnd(src []byte, i int, mark byte) int {
	class := false // in a regular expression's [ ]
	for i++; i < len(src); i++ {
		switch c := src[i]; {
		case c == '\n':
			return i
		case c == '\\' && i+1 < len(src) && src[i+1] != '\n':
			i++
		case mark == '/' && c == '[':
			class = true
		case mark == '/' && c == ']':
			class = false
		case c == mark && !class:
			return i + 1
		}
	}
	return len(src)
}

// tickEnd is where the ` text that starts at i ends, with the templates in
// its ${ } passed over. raw: a \ is a plain character, as in Go.
func tickEnd(src []byte, i int, raw bool) int {
	depth := 0
	for i++; i < len(src); i++ {
		switch c := src[i]; {
		case raw:
			if c == '`' {
				return i + 1
			}
		case c == '\\':
			i++
		case c == '$' && depth == 0 && i+1 < len(src) && src[i+1] == '{':
			depth = 1
			i++
		case c == '{' && depth > 0:
			depth++
		case c == '}' && depth > 0:
			depth--
		case c == '`' && depth > 0:
			i = tickEnd(src, i, false) - 1
		case c == '`':
			return i + 1
		}
	}
	return len(src)
}

// eachWord calls f with every word of the code that can be a name.
func eachWord(bare []byte, f func(w []byte)) {
	word := func(c byte) bool {
		return c == '_' || c == '$' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= 0x80
	}
	for i := 0; i < len(bare); {
		if !word(bare[i]) {
			i++
			continue
		}
		at := i
		for i < len(bare) && word(bare[i]) {
			i++
		}
		if w := bare[at:i]; len(w) >= 3 && len(w) <= 80 && (w[0] < '0' || w[0] > '9') {
			f(w)
		}
	}
}
