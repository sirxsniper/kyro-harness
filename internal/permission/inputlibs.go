package permission

import (
	"path"
	"regexp"
	"strings"
)

// A library that presses keys or clicks counts in a program's code only
// when the code imports it and calls one of its calls that do: an import
// alone, or a call of the same name on something else, presses nothing. A
// Python module of the project's own, next to the script (or in the folder
// python -c runs in), shadows the library of its name: bot.py's import
// keyboard is then the project's keyboard.py.

// pyInputLibs and jsInputLibs are the libraries that press keys or click;
// inputCalls their calls that do, in lower case and without _ (press,
// key_down, keyTap, type_keys, click...).
var (
	pyInputLibs = set("pyautogui", "pynput", "keyboard", "mouse", "autopy", "pydirectinput", "pywinauto", "uinput", "ahk",
		"autoit", "pyuinput")
	jsInputLibs = set("robotjs", "@jitsi/robotjs", "@hurdlegroup/robotjs", "@nut-tree/nut-js", "@nut-tree-fork/nut-js",
		"@nut-tree/libnut", "@nut-tree-fork/libnut", "node-key-sender", "keysender")
	inputCalls = set("press", "release", "tap", "type", "typewrite", "write", "hotkey", "click", "doubleclick",
		"tripleclick", "rightclick", "middleclick", "leftclick", "keydown", "keyup", "mousedown", "mouseup", "send",
		"sendkeys", "sendkey", "sendtext", "sendcombination", "sendinput", "pressandrelease", "typekeys", "clickinput",
		"doubleclickinput", "rightclickinput", "presskey", "releasekey", "pressbutton", "releasebutton", "emit",
		"emitclick", "emitcombo", "typestring", "typestringdelayed", "keytap", "keytoggle", "toggle", "togglekey",
		"mouseclick", "mousetoggle", "dragmouse", "drag", "dragto", "dragrel", "scroll", "scrollmouse", "hscroll",
		"vscroll", "wheel", "controlclick", "controlsend", "keypress", "printtext", "play", "pressed")
	rePyImportCall = regexp.MustCompile(`\b(?:__import__|import_module)\s*\(\s*["']([\w.]+)["']\s*\)`)
	reJSRequire    = regexp.MustCompile(`\b(?:require|import)\s*\(\s*(["'])([^"'\s]+)["']\s*\)`)
	reJSImport     = regexp.MustCompile(`\bimport\s+([\w$*\s{},]+?)\s*from\s*["']([^"'\s]+)["']`)
	reIdent        = regexp.MustCompile(`^[A-Za-z_$][\w$]*$`)
)

// libUse is how code reaches a library it imports: the names it binds to
// it (import pyautogui as pg, const robot = require('robotjs')) or to what
// it gives (from pynput.keyboard import Controller), those of its calls
// imported by name (from pyautogui import press), all of them (import *),
// and the places where an expression is the library (require('robotjs')).
type libUse struct {
	names, bare map[string]bool
	star        bool
	sites       [][2]int
}

// name binds n to the library; bare when it is one of its calls itself.
func (u *libUse) name(n string, bare bool) {
	if !reIdent.MatchString(n) {
		return
	}
	u.names[n] = true
	if bare {
		u.bare[n] = true
	}
}

func callKey(n string) string { return strings.ToLower(strings.ReplaceAll(n, "_", "")) }

// libInput is the first library of the code's language that it imports and
// calls to press keys or click ("" for none).
func libInput(t codeText) string {
	var order []string
	uses := map[string]*libUse{}
	use := func(lib string) *libUse {
		if uses[lib] == nil {
			uses[lib] = &libUse{names: map[string]bool{}, bare: map[string]bool{}}
			order = append(order, lib)
		}
		return uses[lib]
	}
	switch t.lang {
	case "py":
		top := func(m string) string { return strings.Split(strings.TrimSpace(m), ".")[0] }
		lib := func(m string) bool { return pyInputLibs[m] && !t.ownModule(m) }
		for _, st := range pyStatements(t.code) {
			f := strings.Fields(st)
			switch {
			case len(f) >= 2 && f[0] == "import":
				for _, item := range strings.Split(strings.TrimSpace(st[len("import"):]), ",") {
					w := strings.Fields(item)
					if len(w) == 0 || !lib(top(w[0])) {
						continue
					}
					if len(w) >= 3 && w[1] == "as" {
						use(top(w[0])).name(w[2], false)
					} else {
						use(top(w[0])).name(top(w[0]), false)
					}
				}
			case len(f) >= 4 && f[0] == "from" && f[2] == "import" && lib(top(f[1])):
				u := use(top(f[1]))
				_, rest, _ := strings.Cut(st, " import ")
				for _, item := range strings.Split(strings.Trim(strings.TrimSpace(rest), "()"), ",") {
					switch w := strings.Fields(item); {
					case len(w) == 1 && w[0] == "*":
						u.star = true
					case len(w) >= 3 && w[1] == "as":
						u.name(w[2], inputCalls[callKey(w[0])])
					case len(w) >= 1:
						u.name(w[0], inputCalls[callKey(w[0])])
					}
				}
			}
		}
		for _, m := range rePyImportCall.FindAllStringSubmatchIndex(t.raw, -1) {
			if mod := top(t.raw[m[2]:m[3]]); t.atCode(m[0]) && lib(mod) {
				use(mod).sites = append(use(mod).sites, [2]int{m[0], m[1]})
			}
		}
	case "js":
		for _, m := range reJSRequire.FindAllStringSubmatchIndex(t.raw, -1) {
			if mod := t.raw[m[4]:m[5]]; t.atCode(m[0]) && jsInputLibs[mod] {
				use(mod).sites = append(use(mod).sites, [2]int{m[0], m[1]})
			}
		}
		for _, m := range reJSImport.FindAllStringSubmatchIndex(t.raw, -1) {
			mod := t.raw[m[4]:m[5]]
			if !t.atCode(m[0]) || !jsInputLibs[mod] {
				continue
			}
			u := use(mod)
			clause := t.raw[m[2]:m[3]]
			if i := strings.Index(clause, "{"); i >= 0 {
				j := strings.Index(clause, "}")
				if j < i {
					j = len(clause)
				}
				for _, item := range strings.Split(clause[i+1:j], ",") {
					w := strings.Fields(item)
					switch {
					case len(w) >= 3 && w[1] == "as":
						u.name(w[2], inputCalls[callKey(w[0])])
					case len(w) >= 1:
						u.name(w[0], inputCalls[callKey(w[0])])
					}
				}
				clause = clause[:i] + clause[j:]
			}
			for _, w := range strings.FieldsFunc(clause, func(r rune) bool { return r == ',' || r == ' ' || r == '}' }) {
				if w != "*" && w != "as" {
					u.name(w, false)
				}
			}
		}
	}
	for _, lib := range order {
		if uses[lib].called(t.code) {
			return lib
		}
	}
	return ""
}

// pyStatements are the statements of Python code: its lines and the parts
// between ;, a statement in ( ) over several lines as one.
func pyStatements(code string) []string {
	var out []string
	var cur strings.Builder
	depth := 0
	for _, line := range strings.FieldsFunc(code, func(r rune) bool { return r == '\n' || r == ';' }) {
		cur.WriteByte(' ')
		cur.WriteString(strings.ReplaceAll(line, string(noText), " "))
		if depth += strings.Count(line, "(") - strings.Count(line, ")"); depth > 0 {
			continue
		}
		depth = 0
		out = append(out, strings.TrimSpace(cur.String()))
		cur.Reset()
	}
	if cur.Len() > 0 {
		out = append(out, strings.TrimSpace(cur.String()))
	}
	return out
}

// called reports code that calls one of the library's calls that press
// keys or click: through a name bound to it, or to what it gives, at most
// two assignments away (kb = Controller(); kb.press(...)), a call of it
// imported by name, or through an expression that is the library.
func (u *libUse) called(code string) bool {
	sites := append([][2]int(nil), u.sites...)
	occurrences := func(n string) [][2]int {
		var out [][2]int
		re := regexp.MustCompile(`(?:^|[^\w$.])(` + regexp.QuoteMeta(n) + `)\b`)
		for _, m := range re.FindAllStringSubmatchIndex(code, -1) {
			out = append(out, [2]int{m[2], m[3]})
		}
		return out
	}
	for round := 0; round < 2; round++ {
		all := append([][2]int(nil), sites...)
		for n := range u.names {
			all = append(all, occurrences(n)...)
		}
		for _, s := range all {
			for _, v := range assignedTo(code, s[0]) {
				u.names[v] = true
			}
		}
	}
	for n := range u.names {
		sites = append(sites, occurrences(n)...)
	}
	for _, s := range sites {
		if chainCall(code, s[1]) {
			return true
		}
	}
	for n := range u.bare {
		for _, s := range occurrences(n) {
			if q := skipBlank(code, s[1]); q < len(code) && code[q] == '(' && !defined(code, s[0]) {
				return true
			}
		}
	}
	if u.star {
		for _, m := range reBareCall.FindAllStringSubmatchIndex(code, -1) {
			// type( is Python's own, not one the library gives.
			if k := callKey(code[m[2]:m[3]]); inputCalls[k] && k != "type" && (m[2] == 0 || code[m[2]-1] != '.' && code[m[2]-1] != '$') && !defined(code, m[2]) {
				return true
			}
		}
	}
	return false
}

var reBareCall = regexp.MustCompile(`\b([A-Za-z_]\w*)\s*\(`)

// defined reports a name at i that a def or function statement defines,
// not a call.
func defined(code string, i int) bool {
	t := strings.TrimRight(code[:i], " \t")
	return strings.HasSuffix(t, "def") || strings.HasSuffix(t, "function")
}

func skipBlank(code string, i int) int {
	for i < len(code) && (code[i] == ' ' || code[i] == '\t' || code[i] == '\n' || code[i] == '\r') {
		i++
	}
	return i
}

// chainCall reports a call that presses keys or clicks in the chain of
// attributes and calls after i: .press( in pyautogui.press(,
// .key.tap( in autopy.key.tap(, ().press( in Controller().press(.
func chainCall(code string, i int) bool {
	for steps := 0; steps < 16; steps++ {
		i = skipBlank(code, i)
		if i >= len(code) {
			return false
		}
		switch code[i] {
		case '(':
			i = skipParens(code, i)
		case '.':
			j := skipBlank(code, i+1)
			k := j
			for k < len(code) && (isWordByte(code[k]) || code[k] == '$') {
				k++
			}
			if k == j {
				return false
			}
			if q := skipBlank(code, k); q < len(code) && code[q] == '(' && inputCalls[callKey(code[j:k])] {
				return true
			}
			i = k
		default:
			return false
		}
	}
	return false
}

// skipParens is the place after the ) that closes the ( at i.
func skipParens(code string, i int) int {
	depth := 0
	for ; i < len(code); i++ {
		switch code[i] {
		case '(':
			depth++
		case ')':
			if depth--; depth == 0 {
				return i + 1
			}
		}
	}
	return len(code)
}

// assignedTo is the names an assignment that ends at i binds: kb in
// kb = <i>, robot in const robot = <i>, keyboard and mouse in
// const { keyboard, mouse: m } = <i> (m for mouse: m), none for another.
func assignedTo(code string, i int) []string {
	t := strings.TrimRight(code[:i], " \t")
	for _, kw := range []string{"await", "new"} {
		if strings.HasSuffix(t, kw) && (len(t) == len(kw) || !isWordByte(t[len(t)-len(kw)-1])) {
			t = strings.TrimRight(t[:len(t)-len(kw)], " \t")
		}
	}
	if !strings.HasSuffix(t, "=") || len(t) >= 2 && strings.IndexByte("=!<>+-*/%&|^:", t[len(t)-2]) >= 0 {
		return nil
	}
	t = strings.TrimRight(t[:len(t)-1], " \t")
	if strings.HasSuffix(t, "}") {
		open := strings.LastIndexByte(t, '{')
		if open < 0 {
			return nil
		}
		var out []string
		for _, item := range strings.Split(t[open+1:len(t)-1], ",") {
			if _, as, ok := strings.Cut(item, ":"); ok {
				item = as
			}
			if n := strings.TrimSpace(item); reIdent.MatchString(n) {
				out = append(out, n)
			}
		}
		return out
	}
	j := len(t)
	for j > 0 && (isWordByte(t[j-1]) || t[j-1] == '$') {
		j--
	}
	if n := t[j:]; reIdent.MatchString(n) {
		return []string{n}
	}
	return nil
}

// ownModule reports a Python module of that name in the folder Python looks
// in first for what code imports: the project's own, not a library.
func (t codeText) ownModule(mod string) bool {
	if t.pyDir == "" {
		return false
	}
	for _, p := range []string{mod + ".py", mod + "/__init__.py"} {
		if fi, err := statPath(path.Join(t.pyDir, p)); err == nil && fi.Mode().IsRegular() {
			return true
		}
	}
	return false
}
