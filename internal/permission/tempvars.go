package permission

import (
	"os"
	"strings"

	"mvdan.cc/sh/v3/syntax"
)

// Kyro adds these to every command's environment (see tools/shell.go).
var kyroEnv = map[string]bool{"KYRO": true, "KYRO_TMP": true, "GIT_PAGER": true, "PAGER": true, "NO_COLOR": true, "TERM": true, "CI": true}

// shellSet are names bash sets by itself, without an assignment in the text.
var shellSet = map[string]bool{"PWD": true, "OLDPWD": true, "REPLY": true, "OPTARG": true, "OPTIND": true, "_": true,
	"MAPFILE": true, "COPROC": true, "RANDOM": true, "SRANDOM": true, "SECONDS": true, "LINENO": true, "PIPESTATUS": true,
	"BASHPID": true, "EPOCHREALTIME": true, "EPOCHSECONDS": true, "FUNCNAME": true, "HISTCMD": true, "PPID": true,
	"UID": true, "EUID": true, "GROUPS": true, "HOSTNAME": true, "HOSTTYPE": true, "MACHTYPE": true, "OSTYPE": true,
	"SHLVL": true, "COLUMNS": true, "LINES": true, "DIRSTACK": true, "HOME": true, "IFS": true, "PATH": true, "SHELL": true}

// tempVars finds the variables that can only ever hold a throwaway path or
// nothing: not in the environment, not set by bash itself, and set only to
// $(mktemp …) or to a fixed path inside Kyro's scratch folder, everywhere
// the line sets them. However the line runs (in a branch, a loop, a
// subshell or a function, or never reached), "$d" is then one of those
// paths or empty, so deleting exactly "$d" removes only throwaway files.
//
// Anything that could set the variable another way rules it out: any other
// assignment, read, mapfile, getopts, printf -v, unset, declare and friends,
// ${d:=x}, arithmetic, a for or select loop over it, coproc; and eval,
// source, trap or alias anywhere in the line rule out every variable.
// The value is whether the variable may also be used unquoted: when the line
// never sets IFS and the path can hold no space, tab, newline or wildcard,
// $d splits and globs to nothing but itself.
// setScan is how often each name is set in a line, and whether something
// in it (eval, source, trap, alias, a nameref, a name chosen at run time)
// could set any variable at all.
type setScan struct {
	sets     map[string]int
	iters    map[string]int // for loops over the name (each counted 2 in sets)
	unsets   map[string]int // plain `unset name`: empties it, not counted in sets
	kept     map[string]int // bare `export d` / `readonly d`: counted in sets, but the value stays
	cands    []*syntax.Assign
	poisoned bool
}

func scanSets(f *syntax.File) setScan {
	sets := map[string]int{}
	var cands []*syntax.Assign
	poisoned := false
	kept := map[string]int{}
	iters := map[string]int{}
	unsets := map[string]int{}
	setter := map[string]bool{"read": true, "mapfile": true, "readarray": true, "getopts": true,
		"unset": true, "declare": true, "typeset": true, "export": true, "local": true, "readonly": true, "let": true, "wait": true}
	everything := map[string]bool{"eval": true, "source": true, ".": true, "trap": true, "alias": true, "enable": true, "hash": true}
	syntax.Walk(f, func(n syntax.Node) bool {
		switch x := n.(type) {
		case *syntax.Assign:
			if x.Name == nil {
				poisoned = true
				break
			}
			sets[x.Name.Value]++
			cands = append(cands, x)
		case *syntax.DeclClause:
			if x.Variant != nil && x.Variant.Value == "nameref" {
				poisoned = true
			}
			if x.Variant != nil && (x.Variant.Value == "export" || x.Variant.Value == "readonly") {
				for _, a := range x.Args {
					if a.Naked && a.Name != nil {
						kept[a.Name.Value]++
					}
				}
			}
			for _, a := range x.Args {
				if a.Naked && a.Value != nil && strings.HasPrefix(a.Value.Lit(), "-") && strings.ContainsAny(a.Value.Lit(), "nI") {
					poisoned = true // a nameref, or attributes inherited from elsewhere
				}
			}
		case *syntax.FuncDecl:
			// A function named mktemp prints whatever it likes.
			if x.Name != nil && (x.Name.Value == "mktemp" || x.Name.Value == "command" || x.Name.Value == "builtin") {
				poisoned = true
			}
		case *syntax.WordIter:
			if x.Name != nil {
				sets[x.Name.Value] += 2
				iters[x.Name.Value]++
			}
		case *syntax.CoprocClause:
			if x.Name != nil {
				if v := x.Name.Lit(); v != "" {
					sets[v] += 2
				} else {
					poisoned = true
				}
			}
		case *syntax.ParamExp:
			if x.Exp != nil && (x.Exp.Op == syntax.AssignUnset || x.Exp.Op == syntax.AssignUnsetOrNull) && x.Param != nil {
				sets[x.Param.Value] += 2
			}
		case *syntax.ArithmCmd, *syntax.ArithmExp, *syntax.LetClause:
			syntax.Walk(n, func(m syntax.Node) bool {
				if l, ok := m.(*syntax.Lit); ok {
					sets[l.Value] += 2
				}
				if p, ok := m.(*syntax.ParamExp); ok && p.Param != nil {
					sets[p.Param.Value] += 2
				}
				return true
			})
			return false
		case *syntax.CallExpr:
			if len(x.Args) == 0 {
				break
			}
			name := x.Args[0].Lit()
			switch {
			case name == "" || everything[name]:
				poisoned = poisoned || everything[name]
			case name == "printf":
				for i, w := range x.Args {
					if w.Lit() == "-v" {
						if i+1 >= len(x.Args) || x.Args[i+1].Lit() == "" {
							poisoned = true
						} else {
							sets[x.Args[i+1].Lit()] += 2
						}
					}
				}
			case name == "unset" && plainUnset(x.Args[1:]):
				// unset only empties the names: "a throwaway path or nothing"
				// still holds, a certain value does not.
				for _, w := range x.Args[1:] {
					if v := w.Lit(); v != "-v" {
						unsets[v]++
					}
				}
			case setter[name]:
				for _, w := range x.Args[1:] {
					v := w.Lit()
					if v == "" {
						poisoned = true // a name chosen at run time
					}
					if i := strings.IndexByte(v, '='); i > 0 {
						v = v[:i]
					}
					sets[v] += 2
				}
			}
		}
		return true
	})
	return setScan{sets: sets, iters: iters, unsets: unsets, kept: kept, cands: cands, poisoned: poisoned}
}

func (cl *classifier) tempVars(sc setScan) map[string]bool {
	sets, cands, poisoned := sc.sets, sc.cands, sc.poisoned
	if poisoned || sets["PATH"] > 0 {
		return nil // PATH set in the line: mktemp may be any program
	}
	// Every place that sets the variable must set a throwaway path; then,
	// however the line runs, it holds one of those paths or nothing.
	type tally struct {
		throwaway int
		plain     bool
	}
	seen := map[string]*tally{}
	for _, a := range cands {
		name := a.Name.Value
		if a.Append || a.Naked || a.Index != nil || a.Array != nil {
			continue
		}
		cl.pos = int(a.Pos().Offset())
		ok, plain := cl.mktempSubst(a.Value)
		if !ok {
			cl.pos = int(a.Pos().Offset())
			ok, plain = cl.scratchWord(a.Value)
		}
		if !ok {
			continue
		}
		t := seen[name]
		if t == nil {
			t = &tally{plain: true}
			seen[name] = t
		}
		t.throwaway++
		t.plain = t.plain && plain
	}
	out := map[string]bool{}
	ifs := sets["IFS"] > 0
	for name, t := range seen {
		if t.throwaway != sets[name] || shellSet[name] || kyroEnv[name] || strings.HasPrefix(name, "BASH") || strings.HasPrefix(name, "COMP") {
			continue
		}
		if _, inEnv := os.LookupEnv(name); inEnv {
			continue
		}
		out[name] = t.plain && !ifs
	}
	return out
}

// definite is a variable's certain value between two offsets of the line.
type definite struct {
	value        string
	after, until int
}

// definiteVars are the variables whose value is certain over part of the
// line: set at exactly one place (a bare `export d` aside), by a plain
// assignment that is either a top-level statement of its own, which always
// runs, or a step of a top-level && chain, which the later steps of that
// chain only follow once it ran; to a plain value that expands with nothing
// run (no space or wildcard, and IFS never set, so it never splits). The
// value may use the variables made certain before it. From the end of the
// assignment it holds everywhere this shell uses it: to the end of the line
// for a statement of its own, to the end of the chain for a step of one.
// Not in another shell: nested `bash -c` strings are judged without them.
func (cl *classifier) definiteVars(f *syntax.File, sc setScan) map[string]definite {
	if sc.poisoned || sc.sets["IFS"] > 0 {
		return nil
	}
	out := map[string]definite{}
	cl.defs = out // each value may use the ones before it
	defer func() { cl.defs = nil }()
	end := int(^uint(0) >> 1)
	take := func(s *syntax.Stmt, until int) {
		if s == nil || s.Background || s.Coprocess || s.Negated {
			return
		}
		ce, ok := s.Cmd.(*syntax.CallExpr)
		if !ok || len(ce.Args) > 0 {
			return
		}
		cl.pos = int(s.Pos().Offset())
		for _, a := range ce.Assigns {
			if a.Name == nil || a.Append || a.Naked || a.Index != nil || a.Array != nil || a.Value == nil {
				continue
			}
			name := a.Name.Value
			if sc.sets[name]-sc.kept[name]+sc.unsets[name] != 1 || shellSet[name] || kyroEnv[name] || strings.HasPrefix(name, "BASH") || strings.HasPrefix(name, "COMP") {
				continue
			}
			v := wordArg(cl.cfg(&scope{}), a.Value)
			if !v.known || !plainPath(v.val) {
				continue
			}
			out[name] = definite{value: v.val, after: int(s.End().Offset()), until: until}
		}
	}
	for _, s := range f.Stmts {
		if s.Background || s.Coprocess || s.Negated {
			continue
		}
		if _, ok := s.Cmd.(*syntax.CallExpr); ok {
			take(s, end)
			continue
		}
		// The steps of a && chain, left to right.
		var steps []*syntax.Stmt
		var flat func(x *syntax.Stmt) bool
		flat = func(x *syntax.Stmt) bool {
			if b, ok := x.Cmd.(*syntax.BinaryCmd); ok && !x.Negated && !x.Background {
				if b.Op != syntax.AndStmt {
					return false
				}
				return flat(b.X) && flat(b.Y)
			}
			steps = append(steps, x)
			return true
		}
		if b, ok := s.Cmd.(*syntax.BinaryCmd); ok && b.Op == syntax.AndStmt && flat(s) {
			for _, st := range steps {
				take(st, int(s.End().Offset()))
			}
		}
	}
	return out
}

// scratchWord reports a value that expands, with nothing run, to one path
// inside Kyro's scratch folder, and whether that path is plain (no space
// or wildcard).
func (cl *classifier) scratchWord(w *syntax.Word) (ok, plain bool) {
	if w == nil || cl.pe.realScratch == "" {
		return false, false
	}
	a := wordArg(cl.cfg(&scope{}), w)
	if !a.known || !strings.HasPrefix(a.val, "/") || !cl.pe.inScratch(cl.pe.abs(a.val, "/")) {
		return false, false
	}
	return true, plainPath(a.val)
}

// plainPath reports a path with nothing that word splitting or globbing acts on.
func plainPath(s string) bool { return !strings.ContainsAny(s, " \t\n*?[") }

// mktempSubst reports a value that is exactly $(mktemp …) with literal
// arguments: a new file or folder, or with -u a new random name in the temp
// folder that nothing had (whatever is there later, the line put there),
// and whether the path it prints is plain: its folder (-p, --tmpdir or
// $TMPDIR) and template hold no space or wildcard.
// plainUnset reports `unset [-v] name…` with every name written out.
func plainUnset(args []*syntax.Word) bool {
	if len(args) == 0 {
		return false
	}
	for _, w := range args {
		v := w.Lit()
		if v == "-v" {
			continue
		}
		if v == "" || strings.HasPrefix(v, "-") {
			return false
		}
	}
	return true
}

func (cl *classifier) mktempSubst(w *syntax.Word) (ok, plain bool) {
	if w == nil || len(w.Parts) != 1 {
		return false, false
	}
	part := w.Parts[0]
	if dq, ok := part.(*syntax.DblQuoted); ok {
		if len(dq.Parts) != 1 {
			return false, false
		}
		part = dq.Parts[0]
	}
	cs, ok := part.(*syntax.CmdSubst)
	if !ok || len(cs.Stmts) != 1 {
		return false, false
	}
	st := cs.Stmts[0]
	ce, ok := st.Cmd.(*syntax.CallExpr)
	if !ok || st.Background || len(ce.Args) == 0 || ce.Args[0].Lit() != "mktemp" {
		return false, false
	}
	plain, dir := true, false
	// TMPDIR=... mktemp: the new file is made in that folder, new and
	// unique wherever it is. Nothing else may be set for it (PATH could make
	// mktemp another program).
	for _, a := range ce.Assigns {
		if a.Name == nil || a.Name.Value != "TMPDIR" || a.Append || a.Index != nil || a.Array != nil || a.Value == nil {
			return false, false
		}
		v := wordArg(cl.cfg(&scope{}), a.Value)
		dir, plain = true, plain && v.known && plainPath(v.val)
	}
	args := ce.Args[1:]
	for i, a := range args {
		v, lit := staticText(a)
		if !lit {
			// A word Kyro can expand with nothing run ("$KYRO_TMP/x-XXXXXX",
			// "$T/x-XXXXXX" for a T set once before) is as good as written.
			if e := wordArg(cl.cfg(&scope{}), a); e.known && e.val != "" && !strings.HasPrefix(e.val, "-") {
				v, lit = e.val, true
			}
		}
		if !lit && i > 0 {
			// The folder after -p may be anything ("$PWD"): the new file is
			// still new and unique. Its path may hold spaces, so it is
			// trusted quoted only.
			if p, _ := staticText(args[i-1]); p == "-p" || strings.HasSuffix(p, "p") && strings.HasPrefix(p, "-") && !strings.HasPrefix(p, "--") || p == "--tmpdir" {
				plain, dir = false, true
				continue
			}
		}
		switch {
		case !lit && i == len(args)-1:
			// The template, made at run time ("$T/x-XXXXXX"): mktemp still
			// prints a new, unique path or fails and prints nothing. Trusted
			// quoted only.
			plain = false
		case !lit || v == "": // made at run time
			return false, false
		case v == "--directory" || v == "--quiet" || v == "--dry-run":
		case v == "--tmpdir" || strings.HasPrefix(v, "--tmpdir=") || strings.HasPrefix(v, "--suffix="):
			dir = dir || strings.HasPrefix(v, "--tmpdir")
			plain = plain && plainPath(v)
		case strings.HasPrefix(v, "--"): // --help, --version: no path at all
			return false, false
		case strings.HasPrefix(v, "-"):
			if strings.Trim(v[1:], "dqtpu") != "" {
				return false, false
			}
			if strings.HasSuffix(v, "p") && i+1 < len(args) { // -p DIR: the next word is the folder
				dir = true
				next, _ := staticText(args[i+1])
				plain = plain && next != "" && plainPath(next)
			}
		default: // the template, or the folder after -p
			plain = plain && plainPath(v)
		}
	}
	if !dir {
		plain = plain && plainPath(os.Getenv("TMPDIR"))
	}
	return true, plain
}

// staticText is a word's text when nothing in it is expanded: plain,
// 'single-quoted' and "double-quoted" literal parts only.
func staticText(w *syntax.Word) (string, bool) {
	var b strings.Builder
	for _, p := range w.Parts {
		switch x := p.(type) {
		case *syntax.Lit:
			b.WriteString(x.Value)
		case *syntax.SglQuoted:
			if x.Dollar {
				return "", false
			}
			b.WriteString(x.Value)
		case *syntax.DblQuoted:
			for _, q := range x.Parts {
				l, ok := q.(*syntax.Lit)
				if !ok {
					return "", false
				}
				b.WriteString(l.Value)
			}
		default:
			return "", false
		}
	}
	return b.String(), true
}

// tempSuffixUse reports a word that is a throwaway variable followed by a
// plain file-name suffix: $F.out, "$F".err, "$F.log", $F*. The suffix holds
// no slash, so the word names files beside the throwaway path, starting with
// its unique name. Should the variable be empty, the word names files in the
// current folder: the caller allows it only while that is Kyro's scratch
// folder, where they are throwaway too.
func (cl *classifier) tempSuffixUse(w *syntax.Word) bool {
	if w == nil || cl.temps == nil || len(w.Parts) == 0 {
		return false
	}
	base := func(part syntax.WordPart, quoted bool) bool {
		pe, ok := part.(*syntax.ParamExp)
		if !ok || pe.Param == nil || pe.Flags != nil || pe.Excl || pe.Length || pe.Width || pe.IsSet || pe.NestedParam != nil ||
			pe.Index != nil || len(pe.Modifiers) > 0 || pe.Slice != nil || pe.Repl != nil || pe.Names != 0 || pe.Exp != nil {
			return false
		}
		unquoted, found := cl.temps[pe.Param.Value]
		return found && (quoted || unquoted)
	}
	suffix := func(s string, glob bool) bool {
		if s == "" {
			return false
		}
		for _, r := range s {
			ok := r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '.' || r == '_' || r == '-' || glob && r == '*'
			if !ok {
				return false
			}
		}
		return true
	}
	parts := w.Parts
	switch first := parts[0].(type) {
	case *syntax.DblQuoted:
		if len(first.Parts) == 0 || !base(first.Parts[0], true) {
			return false
		}
		in := ""
		for _, q := range first.Parts[1:] {
			l, ok := q.(*syntax.Lit)
			if !ok {
				return false
			}
			in += l.Value
		}
		out := ""
		for _, q := range parts[1:] {
			l, ok := q.(*syntax.Lit)
			if !ok {
				return false
			}
			out += l.Value
		}
		return (in != "" || out != "") && (in == "" || suffix(in, false)) && (out == "" || suffix(out, true))
	default:
		if !base(parts[0], false) || len(parts) != 2 {
			return false
		}
		l, ok := parts[1].(*syntax.Lit)
		return ok && suffix(l.Value, true)
	}
}

// tempUse reports a word that is exactly "$d", or $d when tempVars found
// it can be used unquoted, for a variable tempVars found.
func (cl *classifier) tempUse(w *syntax.Word) bool {
	if w == nil || cl.temps == nil || len(w.Parts) != 1 {
		return false
	}
	part, quoted := w.Parts[0], false
	if dq, ok := part.(*syntax.DblQuoted); ok {
		if len(dq.Parts) != 1 {
			return false
		}
		part, quoted = dq.Parts[0], true
	}
	pe, ok := part.(*syntax.ParamExp)
	if !ok || pe.Param == nil || pe.Flags != nil || pe.Excl || pe.Length || pe.Width || pe.IsSet || pe.NestedParam != nil ||
		pe.Index != nil || len(pe.Modifiers) > 0 || pe.Slice != nil || pe.Repl != nil || pe.Names != 0 || pe.Exp != nil {
		return false
	}
	unquoted, found := cl.temps[pe.Param.Value]
	return found && (quoted || unquoted)
}
