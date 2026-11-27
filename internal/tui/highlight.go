package tui

import (
	"path/filepath"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// Syntax colour for code blocks and new files, one line at a time. What
// runs on from one line to the next (an open /* */ comment, a Python
// triple-quoted string, a Go or JavaScript backtick string) is carried in
// hlState. Odd syntax may be coloured wrongly, but no text is ever dropped.

type hlKind uint8

const (
	hlPlain hlKind = iota
	hlString
	hlNumber
	hlKeyword
	hlComment
	hlAdd
	hlDel
	hlHunk
	hlHead
)

type hlSpan struct {
	text string
	kind hlKind
}

// hlState is what is still open at the end of a line: the mark that
// opened a /* comment, a triple-quoted string or a backtick string, or
// nothing.
type hlState struct {
	open string
}

// codeFamily names the highlighter for a fence's language: c (C-like),
// python, shell, data (json, yaml, toml) or diff; "" draws it plain.
func codeFamily(lang string) string {
	switch strings.ToLower(strings.TrimSpace(lang)) {
	case "go", "golang", "js", "javascript", "mjs", "cjs", "ts", "typescript", "tsx", "jsx",
		"java", "rust", "rs", "c", "h", "cpp", "c++", "cc", "cxx", "hpp", "swift", "kotlin", "kt", "kts", "cs", "csharp":
		return "c"
	case "python", "py", "python3":
		return "python"
	case "sh", "bash", "shell", "zsh", "ksh", "console":
		return "shell"
	case "json", "jsonc", "yaml", "yml", "toml":
		return "data"
	case "diff", "patch":
		return "diff"
	}
	return ""
}

// extLang is the fence language for a file's extension, for drawing a new
// file's code; "" for files drawn plain.
func extLang(path string) string {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".go":
		return "go"
	case ".js", ".mjs", ".jsx":
		return "js"
	case ".ts":
		return "ts"
	case ".tsx":
		return "tsx"
	case ".py":
		return "python"
	case ".sh", ".bash":
		return "sh"
	case ".json":
		return "json"
	case ".yaml", ".yml":
		return "yaml"
	case ".toml":
		return "toml"
	case ".rs":
		return "rust"
	case ".java":
		return "java"
	case ".c", ".h":
		return "c"
	}
	return ""
}

var (
	kwC = words("break case chan const continue default defer else fallthrough for func go goto if import interface map package range return select struct switch type var " +
		"function let class new this typeof instanceof async await yield export from extends try catch finally throw delete in of void null undefined true false nil " +
		"fn mut pub impl trait enum match loop while use mod crate self Self where as ref move unsafe dyn " +
		"public private protected static final int long char float double boolean byte short bool string abstract implements super throws do sizeof typedef union unsigned signed extern volatile inline " +
		"val fun object when is override open data sealed guard struct protocol extension init deinit")
	kwPython = words("False None True and as assert async await break class continue def del elif else except finally for from global if import in is lambda nonlocal not or pass raise return try while with yield match case self")
	kwShell  = words("if then else elif fi for while until do done case esac in function return export local set unset select readonly declare source exit")
	kwData   = words("true false null yes no on off")
)

func words(s string) map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields(s) {
		m[w] = true
	}
	return m
}

// highlight splits one line of code into coloured spans and says what is
// still open at its end.
func highlight(line, lang string, st hlState) ([]hlSpan, hlState) {
	switch fam := codeFamily(lang); fam {
	case "diff":
		return diffSpans(line), hlState{}
	case "c", "python", "shell", "data":
		return scanCode(line, lang, fam, st)
	}
	return []hlSpan{{line, hlPlain}}, hlState{}
}

func diffSpans(l string) []hlSpan {
	k := hlPlain
	switch {
	case strings.HasPrefix(l, "+++") || strings.HasPrefix(l, "---"):
		k = hlHead
	case strings.HasPrefix(l, "+"):
		k = hlAdd
	case strings.HasPrefix(l, "-"):
		k = hlDel
	case strings.HasPrefix(l, "@@"):
		k = hlHunk
	}
	return []hlSpan{{l, k}}
}

func isIdentStart(c byte) bool {
	return c == '_' || c == '$' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

func isIdent(c byte) bool { return isIdentStart(c) || c >= '0' && c <= '9' }

func isDigit(c byte) bool { return c >= '0' && c <= '9' }

// scanCode is the tokenizer the C-like, Python, shell and data families
// share; they differ in comments, string quotes and keywords.
func scanCode(line, lang, fam string, st hlState) ([]hlSpan, hlState) {
	var out []hlSpan
	add := func(text string, k hlKind) {
		if text == "" {
			return
		}
		if n := len(out); n > 0 && out[n-1].kind == k {
			out[n-1].text += text
			return
		}
		out = append(out, hlSpan{text, k})
	}
	i := 0
	// What the line before left open.
	if st.open != "" {
		end, closed := closeOf(line, 0, st.open)
		k := hlString
		if st.open == "/*" {
			k = hlComment
		}
		add(line[:end], k)
		if !closed {
			return out, st
		}
		i = end
		st.open = ""
	}
	kw := kwC
	switch fam {
	case "python":
		kw = kwPython
	case "shell":
		kw = kwShell
	case "data":
		kw = kwData
	}
	lower := strings.ToLower(lang)
	backtick := fam == "c" && (lower == "go" || lower == "golang" || strings.HasPrefix(lower, "js") || strings.HasPrefix(lower, "ts") ||
		lower == "javascript" || lower == "typescript" || lower == "mjs" || lower == "cjs")
	hashComment := fam == "python" || fam == "shell" || fam == "data"
	for i < len(line) {
		c := line[i]
		switch {
		case fam == "c" && strings.HasPrefix(line[i:], "//"):
			add(line[i:], hlComment)
			return out, st
		case fam == "c" && strings.HasPrefix(line[i:], "/*"):
			end, closed := closeOf(line, i+2, "/*")
			add(line[i:end], hlComment)
			if !closed {
				return out, hlState{open: "/*"}
			}
			i = end
		case hashComment && c == '#' && (fam != "shell" && fam != "data" || i == 0 || line[i-1] == ' ' || line[i-1] == '\t'):
			add(line[i:], hlComment)
			return out, st
		case (fam == "python" || fam == "data") && (strings.HasPrefix(line[i:], `"""`) || strings.HasPrefix(line[i:], "'''")):
			q := line[i : i+3]
			end, closed := closeOf(line, i+3, q)
			add(line[i:end], hlString)
			if !closed {
				return out, hlState{open: q}
			}
			i = end
		case c == '`' && backtick:
			end, closed := closeOf(line, i+1, "`")
			add(line[i:end], hlString)
			if !closed {
				return out, hlState{open: "`"}
			}
			i = end
		case c == '"' || c == '\'':
			end, closed := quoted(line, i, fam == "shell" && c == '\'')
			if c == '\'' && fam == "c" && !closed {
				add(line[i:i+1], hlPlain) // a lifetime or an apostrophe, not a string
				i++
				continue
			}
			add(line[i:end], hlString)
			i = end
		case isDigit(c) && (i == 0 || !isIdent(line[i-1])) || c == '-' && fam == "data" && i+1 < len(line) && isDigit(line[i+1]) && (i == 0 || !isIdent(line[i-1])):
			j := i + 1
			for j < len(line) && (isIdent(line[j]) || line[j] == '.' || (line[j] == '-' || line[j] == '+') && (line[j-1] == 'e' || line[j-1] == 'E')) {
				j++
			}
			if fam == "shell" && j < len(line) && !strings.ContainsRune(" \t;|&)<>", rune(line[j])) {
				add(line[i:j], hlPlain) // part of a word, not a number
			} else {
				add(line[i:j], hlNumber)
			}
			i = j
		case isIdentStart(c):
			j := i + 1
			for j < len(line) && (isIdent(line[j]) || fam == "shell" && line[j] == '-') {
				j++
			}
			w := line[i:j]
			if kw[w] && !(fam == "shell" && i > 0 && line[i-1] == '$') && !(fam == "data" && j < len(line) && line[j] == ':') {
				add(w, hlKeyword)
			} else {
				add(w, hlPlain)
			}
			i = j
		default:
			add(line[i:i+1], hlPlain)
			i++
		}
	}
	return out, st
}

// closeOf finds where an open comment or string closes from position i:
// the index just past the closing mark, or the end of the line and false.
func closeOf(line string, i int, open string) (int, bool) {
	end := open
	if open == "/*" {
		end = "*/"
	}
	for j := i; j < len(line); j++ {
		if line[j] == '\\' && open != "/*" && open != "`" {
			j++
			continue
		}
		if strings.HasPrefix(line[j:], end) {
			return j + len(end), true
		}
	}
	return len(line), false
}

// quoted is the end of the string that opens at i, past its closing quote;
// raw strings ('...' in a shell) have no escapes.
func quoted(line string, i int, raw bool) (int, bool) {
	q := line[i]
	for j := i + 1; j < len(line); j++ {
		if line[j] == '\\' && !raw {
			j++
			continue
		}
		if line[j] == q {
			return j + 1, true
		}
	}
	return len(line), false
}

// hlStyle is how a kind of token is drawn.
func hlStyle(k hlKind) lipgloss.Style {
	switch k {
	case hlString, hlAdd:
		return sOK
	case hlNumber:
		return lipgloss.NewStyle().Foreground(cOrange)
	case hlKeyword:
		return lipgloss.NewStyle().Foreground(cPurple)
	case hlComment:
		return sDim.Italic(true)
	case hlDel:
		return sBad
	case hlHunk:
		return lipgloss.NewStyle().Foreground(cCyan)
	case hlHead:
		return sDim
	}
	return sLight
}

// codeRows draws one line of code highlighted for lang and broken into
// rows: first cells on the first row and rest on each row after it. Every
// character is kept, and each row opens and closes its own styles.
func codeRows(line, lang string, st hlState, first, rest int) []string {
	spans, _ := highlight(untab(line), lang, st)
	return spanRows(spans, first, rest)
}

func spanRows(spans []hlSpan, first, rest int) []string {
	var rows []string
	var b strings.Builder
	room, used := max(first, 2), 0
	for _, sp := range spans {
		style := hlStyle(sp.kind)
		text := sp.text
		for text != "" {
			n, w := takeCells(text, room-used, used == 0)
			if n == 0 {
				rows = append(rows, b.String())
				b.Reset()
				room, used = max(rest, 2), 0
				continue
			}
			b.WriteString(style.Render(text[:n]))
			used += w
			text = text[n:]
		}
	}
	return append(rows, b.String())
}

// takeCells is how many bytes of s fit in room cells, and their width. At
// the start of a row at least one character is taken, so a row always
// moves on.
func takeCells(s string, room int, start bool) (int, int) {
	n, w := 0, 0
	for i, r := range s {
		rw := ansi.StringWidth(string(r))
		if w+rw > room {
			if n == 0 && start {
				return i + len(string(r)), rw
			}
			return n, w
		}
		w += rw
		n = i + len(string(r))
	}
	return n, w
}
