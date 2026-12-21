package permission

import (
	"io"
	"os"
	"strings"

	"mvdan.cc/sh/v3/expand"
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
	same     map[string]int // d="$d", alone or before a command: counted in sets, but the value stays
	ifsRead  int            // IFS=x before read, mapfile or readarray (counted in sets): only how it splits its input
	cands    []*syntax.Assign
	poisoned bool
}

// top is set for the outer line itself, whose variables come only from it
// and from Kyro's environment; a nested shell may be given any of them.
func scanSets(f *syntax.File, top bool) setScan {
	sets := map[string]int{}
	var cands []*syntax.Assign
	poisoned := false
	kept := map[string]int{}
	iters := map[string]int{}
	unsets := map[string]int{}
	same := map[string]int{}
	ifsRead := 0
	var fmtVars []string // printf "$m..." formats, fine while m never starts with "-"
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
			for _, a := range x.Assigns {
				if selfAssign(a) {
					same[a.Name.Value]++
				}
			}
			// command read d and builtin read d run the builtin itself.
			args := builtinArgs(x.Args)
			if len(args) == 0 {
				break
			}
			name := args[0].Lit()
			if name == "read" || name == "mapfile" || name == "readarray" {
				for _, a := range x.Assigns {
					if a.Name != nil && a.Name.Value == "IFS" {
						ifsRead++
					}
				}
			}
			switch {
			case name == "" || everything[name]:
				poisoned = poisoned || everything[name]
			case name == "printf":
				// -v NAME or -vNAME among the options before the format,
				// read as bash reads them (quoted too). A word that is not
				// plain text there could be -v itself, unless the text it
				// starts with shows it is the format ("=== $PWD\n").
				opts := args[1:]
				for i := 0; i < len(opts); i++ {
					v, ok := plainText(opts[i])
					if !ok {
						if name, rest := fmtVar(opts[i]); top && rest && name != "" {
							fmtVars = append(fmtVars, name) // judged once every set is known
						} else if !formatWord(opts[i]) {
							poisoned = true
						}
						break
					}
					if v == "--" || v == "-" || !strings.HasPrefix(v, "-") {
						break
					}
					if !strings.HasPrefix(v, "-v") {
						continue
					}
					target := v[2:]
					if target == "" && i+1 < len(opts) {
						i++
						target, ok = plainText(opts[i])
					}
					if !ok || !identifier(varName(target)) || strings.ContainsAny(target, "[{*?") {
						poisoned = true // printf -v KYRO_TM{P,Q} sets KYRO_TMP
						break
					}
					sets[varName(target)] += 2
				}
			case name == "unset" && plainUnset(args[1:]):
				// unset only empties the names: "a throwaway path or nothing"
				// still holds, a certain value does not.
				for _, w := range args[1:] {
					if v := w.Lit(); v != "-v" {
						unsets[v]++
					}
				}
			case setterBuiltins[name]:
				if !setterNames(name, args[1:], sets) {
					poisoned = true
				}
			}
		}
		return true
	})
	for _, name := range fmtVars {
		if !dashFree(name, sets, cands) {
			poisoned = true
		}
	}
	return setScan{sets: sets, iters: iters, unsets: unsets, kept: kept, same: same, ifsRead: ifsRead, cands: cands, poisoned: poisoned}
}

// setterBuiltins set the variables their words name.
var setterBuiltins = set("read", "mapfile", "readarray", "getopts", "unset", "declare", "typeset", "export", "local",
	"readonly", "let", "wait")

// setsCode reports a builtin run as a command that gives a variable whose
// value runs as code (see codeVar) a value no assignment shows: read,
// mapfile, printf -v, getopts, wait -p or command export naming one, or a
// setter naming a variable Kyro cannot read (a word chosen at run time, a
// nameref).
func setsCode(ce *syntax.CallExpr) bool {
	args := builtinArgs(ce.Args)
	if len(args) == 0 {
		return false
	}
	names := map[string]int{}
	switch cmd := args[0].Lit(); {
	case cmd == "printf":
		opts := args[1:]
		for i := 0; i < len(opts); i++ {
			v, ok := plainText(opts[i])
			if !ok || v == "--" || v == "-" || !strings.HasPrefix(v, "-") {
				break
			}
			if !strings.HasPrefix(v, "-v") {
				continue
			}
			target := v[2:]
			if target == "" && i+1 < len(opts) {
				i++
				target, ok = plainText(opts[i])
			}
			if !ok || !identifier(varName(target)) || strings.ContainsAny(target, "[{*?") {
				return true
			}
			names[varName(target)]++
		}
	case cmd == "getopts" || cmd == "wait":
		// Their other words are option letters, the words getopts reads,
		// or job and process numbers (wait $pid), never names.
		setterNames(cmd, args[1:], names)
	case setterBuiltins[cmd] && cmd != "unset" && cmd != "let":
		if !setterNames(cmd, args[1:], names) {
			return true
		}
	}
	for n := range names {
		if codeVar(n) {
			return true
		}
	}
	return false
}

// setterOpts are, for the builtins that set the variables their operands
// name, the options that take a value (the rest of the word or the next
// one), and those whose value is a name too (read -a arr, wait -p id).
var setterOpts = map[string]struct{ valued, names string }{
	"read":      {"adinNptu", "a"},
	"mapfile":   {"dnOsuCc", ""},
	"readarray": {"dnOsuCc", ""},
	"wait":      {"p", "p"},
}

// setterNames counts, in sets, the variables a setter builtin's words name
// (read d, mapfile -t a, getopts ab: opt, unset -v d, command export d=x),
// reading its options as bash does. It reports false when a name may not
// be the one written: a word chosen at run time, or text bash changes
// before it sets anything (read \F sets F, unset KYRO_TM{P,Q} unsets
// KYRO_TMP, read KYRO_TM? matches a file name); and for mapfile -C, whose
// callback runs in this shell and may set any variable.
func setterNames(cmd string, words []*syntax.Word, sets map[string]int) bool {
	if cmd == "let" {
		return false // arithmetic, whose names Kyro does not read here
	}
	spec := setterOpts[cmd]
	plus := cmd == "declare" || cmd == "typeset" || cmd == "export" || cmd == "local" || cmd == "readonly"
	name := func(v string) bool {
		n, _, _ := strings.Cut(v, "=")
		if !identifier(n) || strings.ContainsAny(v, `\{}*?~'"$`+"`") {
			return false
		}
		sets[n] += 2
		return true
	}
	operand, end := 0, false
	for i := 0; i < len(words); i++ {
		v := words[i].Lit()
		if v == "" {
			// A word chosen at run time, or quoted: it may be any name, or
			// split into several. Quoted text that names nothing (getopts'
			// option letters) is only itself.
			if _, static := staticText(words[i]); static && cmd == "getopts" && operand == 0 {
				operand++
				continue
			}
			return cmd == "getopts" && operand >= 2
		}
		if !end && len(v) > 1 && (v[0] == '-' || plus && v[0] == '+') {
			if v == "--" {
				end = true
				continue
			}
			if plus && strings.ContainsAny(v[1:], "nI") {
				return false // a nameref, or attributes inherited from elsewhere
			}
			for j := 1; j < len(v); j++ {
				c := v[j]
				if c == 'C' && (cmd == "mapfile" || cmd == "readarray") {
					return false
				}
				if strings.IndexByte(spec.valued, c) < 0 {
					continue
				}
				val := v[j+1:]
				if val == "" {
					if i+1 == len(words) {
						return true // bash refuses an option without its value
					}
					i++
					if val = words[i].Lit(); val == "" {
						// Quoted text is only itself (read -d ''), but a
						// name must be written out.
						if _, static := staticText(words[i]); !static || strings.IndexByte(spec.names, c) >= 0 {
							return false
						}
					}
				}
				if strings.IndexByte(spec.names, c) >= 0 && !name(val) {
					return false
				}
				break
			}
			continue
		}
		operand++
		switch {
		case cmd == "wait":
			// Job and process numbers, not names.
		case cmd == "getopts" && operand != 2:
			// The option letters, then the words getopts reads.
		case !name(v):
			return false
		}
	}
	return true
}

// selfAssign reports d="$d" (or d=$d, d=${d}): a plain assignment of a
// variable's own value, which leaves it as it was.
func selfAssign(a *syntax.Assign) bool {
	if a == nil || a.Name == nil || a.Append || a.Naked || a.Index != nil || a.Array != nil || a.Value == nil || len(a.Value.Parts) != 1 {
		return false
	}
	part := a.Value.Parts[0]
	if dq, ok := part.(*syntax.DblQuoted); ok {
		if len(dq.Parts) != 1 {
			return false
		}
		part = dq.Parts[0]
	}
	pe, ok := part.(*syntax.ParamExp)
	return ok && pe.Param != nil && pe.Param.Value == a.Name.Value && pe.Flags == nil && !pe.Excl && !pe.Length && !pe.Width &&
		!pe.IsSet && pe.NestedParam == nil && pe.Index == nil && len(pe.Modifiers) == 0 && pe.Slice == nil && pe.Repl == nil &&
		pe.Names == 0 && pe.Exp == nil
}

// builtinArgs is a command's words without the command and builtin words
// before it (and command's -p): bash runs the builtin after them all the
// same.
func builtinArgs(ws []*syntax.Word) []*syntax.Word {
	after := false
	for len(ws) > 0 {
		switch v := ws[0].Lit(); {
		case v == "command" || v == "builtin":
			after = true
		case after && (v == "-p" || v == "--"):
		default:
			return ws
		}
		ws = ws[1:]
	}
	return ws
}

// varName is the variable a setter's operand names: d in d=x, and in d[0],
// which for a plain variable is the variable itself.
func varName(v string) string {
	if i := strings.IndexAny(v, "=["); i > 0 {
		v = v[:i]
	}
	return v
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
			v := cl.wordArg(cl.cfg(&scope{}), a.Value)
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
			if b, ok := x.Cmd.(*syntax.BinaryCmd); ok && !x.Negated && !x.Background && b.Op == syntax.AndStmt {
				return flat(b.X) && flat(b.Y)
			}
			// A pipeline or an || list is one step of the chain: the steps
			// after it run only once it has, and it sets nothing out here
			// (take reads only plain assignments).
			steps = append(steps, x)
			return true
		}
		if b, ok := s.Cmd.(*syntax.BinaryCmd); ok && b.Op == syntax.AndStmt && flat(s) {
			// While every step before it is a cd into a folder that exists or a
			// plain assignment, an assignment step surely runs, so it holds to
			// the end of the line, not only of the chain: cd /p && d=x; use "$d".
			sure := true
			for _, st := range steps {
				if sure {
					take(st, end)
				} else {
					take(st, int(s.End().Offset()))
				}
				sure = sure && (cl.cdExisting(st) || plainAssignStep(st))
			}
		}
	}
	return out
}

// cdExisting reports a step that is only `cd DIR`, with DIR a known
// absolute path to a folder that exists now, so the step does not fail.
func (cl *classifier) cdExisting(st *syntax.Stmt) bool {
	ce, ok := st.Cmd.(*syntax.CallExpr)
	if !ok || st.Negated || st.Background || len(st.Redirs) > 0 || len(ce.Assigns) > 0 || len(ce.Args) != 2 || ce.Args[0].Lit() != "cd" {
		return false
	}
	a := cl.wordArg(cl.cfg(&scope{}), ce.Args[1])
	if !a.known || !isAbsPath(a.val) || cl.pe.remote {
		return false
	}
	fi, err := statPath(cl.pe.canon(a.val))
	return err == nil && fi.IsDir()
}

// plainAssignStep reports a step that only assigns, with no command and
// no command substitution, so it cannot fail.
func plainAssignStep(st *syntax.Stmt) bool {
	ce, ok := st.Cmd.(*syntax.CallExpr)
	if !ok || st.Negated || st.Background || len(st.Redirs) > 0 || len(ce.Args) > 0 || len(ce.Assigns) == 0 {
		return false
	}
	bad := false
	syntax.Walk(st, func(n syntax.Node) bool {
		switch n.(type) {
		case *syntax.CmdSubst, *syntax.ProcSubst, *syntax.ArithmExp:
			bad = true
		}
		return !bad
	})
	return !bad
}

// scratchWord reports a value that expands, with nothing run, to one path
// inside Kyro's scratch folder, and whether that path is plain (no space
// or wildcard).
func (cl *classifier) scratchWord(w *syntax.Word) (ok, plain bool) {
	if w == nil || cl.pe.realScratch == "" {
		return false, false
	}
	a := cl.wordArg(cl.cfg(&scope{}), w)
	if !a.known || !strings.HasPrefix(a.val, "/") || !cl.pe.inScratch(cl.abs(a.val, "/")) {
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
// plainUnset reports `unset [-v] name…` with every name written out as
// the variable bash unsets (not KYRO\_TMP or KYRO_TM{P,Q}).
func plainUnset(args []*syntax.Word) bool {
	if len(args) == 0 {
		return false
	}
	for _, w := range args {
		v := w.Lit()
		if v == "-v" {
			continue
		}
		if !identifier(v) {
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
		v := cl.wordArg(cl.cfg(&scope{}), a.Value)
		dir, plain = true, plain && v.known && plainPath(v.val)
	}
	args := ce.Args[1:]
	for i, a := range args {
		v, lit := staticText(a)
		if !lit {
			// A word Kyro can expand with nothing run ("$KYRO_TMP/x-XXXXXX",
			// "$T/x-XXXXXX" for a T set once before) is as good as written.
			if e := cl.wordArg(cl.cfg(&scope{}), a); e.known && e.val != "" && !strings.HasPrefix(e.val, "-") {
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

// plainText is staticText of a word with no backslash outside single
// quotes, whose text is then exactly what bash makes of it (\-v is -v).
func plainText(w *syntax.Word) (string, bool) {
	for _, p := range w.Parts {
		switch x := p.(type) {
		case *syntax.Lit:
			if strings.Contains(x.Value, `\`) {
				return "", false
			}
		case *syntax.DblQuoted:
			for _, q := range x.Parts {
				if l, ok := q.(*syntax.Lit); ok && strings.Contains(l.Value, `\`) {
					return "", false
				}
			}
		}
	}
	return staticText(w)
}

// formatWord reports a printf word that is the format, not an option: it
// starts with text written out whose first character, as bash reads it,
// is not "-".
func formatWord(w *syntax.Word) bool {
	if len(w.Parts) == 0 {
		return false
	}
	switch x := w.Parts[0].(type) {
	case *syntax.Lit:
		return formatLead(x.Value, false)
	case *syntax.SglQuoted:
		return !x.Dollar && x.Value != "" && x.Value[0] != '-'
	case *syntax.DblQuoted:
		return formatParts(x.Parts)
	}
	return false
}

// formatParts reports the parts inside double quotes of a printf word
// that start it with text that is not "-"; nothing at all ("") is not an
// option either.
func formatParts(parts []syntax.WordPart) bool {
	if len(parts) == 0 {
		return true
	}
	l, ok := parts[0].(*syntax.Lit)
	return ok && formatLead(l.Value, true)
}

// formatLead reports literal text that does not start with "-" once bash
// has removed a backslash before its first character: always outside
// quotes, before $ ` " \ only inside double quotes.
func formatLead(lead string, quoted bool) bool {
	if lead == "" {
		return false
	}
	c := lead[0]
	if c == '\\' {
		switch {
		case len(lead) < 2 || lead[1] == '\n':
			return false
		case !quoted || strings.IndexByte("$`\"\\", lead[1]) >= 0:
			c = lead[1]
		}
	}
	return c != '-'
}

// fmtVar is the variable a printf word starts with inside double quotes
// ("$m\n"), when the rest of the word cannot start with "-": the word is
// the format unless the variable's value starts with "-".
func fmtVar(w *syntax.Word) (string, bool) {
	if len(w.Parts) != 1 {
		return "", false
	}
	dq, ok := w.Parts[0].(*syntax.DblQuoted)
	if !ok || len(dq.Parts) == 0 {
		return "", false
	}
	pe, ok := dq.Parts[0].(*syntax.ParamExp)
	if !ok || pe.Param == nil || pe.Flags != nil || pe.Excl || pe.Length || pe.Width || pe.IsSet || pe.NestedParam != nil ||
		pe.Index != nil || len(pe.Modifiers) > 0 || pe.Slice != nil || pe.Repl != nil || pe.Names != 0 || pe.Exp != nil ||
		!identifier(pe.Param.Value) {
		return "", false
	}
	return pe.Param.Value, formatParts(dq.Parts[1:])
}

// identifier reports a variable's name (not $1, $@ or $-).
func identifier(name string) bool {
	if name == "" {
		return false
	}
	for i, r := range name {
		if !(r == '_' || r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z' || i > 0 && r >= '0' && r <= '9') {
			return false
		}
	}
	return true
}

// dashFree reports a variable of the line that never holds text starting
// with "-": every place that sets it gives it fixed text that does not,
// and it is not in the environment, so it is that text or empty.
func dashFree(name string, sets map[string]int, cands []*syntax.Assign) bool {
	if shellSet[name] || kyroEnv[name] || strings.HasPrefix(name, "BASH") {
		return false
	}
	if _, inEnv := os.LookupEnv(name); inEnv {
		return false
	}
	n := 0
	for _, a := range cands {
		if a.Name.Value != name {
			continue
		}
		if a.Append || a.Naked || a.Index != nil || a.Array != nil || a.Value == nil {
			return false
		}
		v, ok := plainText(a.Value)
		if !ok || strings.HasPrefix(v, "-") {
			return false
		}
		n++
	}
	return n > 0 && n == sets[name]
}

// heldValue is text the line gives a variable (see heldWords): an
// assignment's value, an array's words joined by spaces, or a for loop's
// list, each word of which is a value of its own; with add, text added to
// what it holds (CMD+=" -rf x"), after a space for an array's words.
type heldValue struct {
	words            []*syntax.Word
	each, add, array bool
}

// literalValues are the values each variable is given in f, as written.
func literalValues(f *syntax.File) map[string][]heldValue {
	out := map[string][]heldValue{}
	syntax.Walk(f, func(n syntax.Node) bool {
		switch x := n.(type) {
		case *syntax.Assign:
			var ws []*syntax.Word
			if x.Array != nil {
				for _, e := range x.Array.Elems {
					if e.Value != nil {
						ws = append(ws, e.Value)
					}
				}
			}
			if x.Value != nil {
				ws = append(ws, x.Value)
			}
			if x.Name != nil && len(ws) > 0 {
				out[x.Name.Value] = append(out[x.Name.Value], heldValue{words: ws, add: x.Append, array: x.Array != nil})
			}
		case *syntax.WordIter:
			if x.Name != nil && len(x.Items) > 0 {
				out[x.Name.Value] = append(out[x.Name.Value], heldValue{words: x.Items, each: true})
			}
		}
		return true
	})
	return out
}

// unknownPart stands for a part of a value Kyro does not know: a byte no
// command writes in a line (a substitution's output loses its NULs).
const unknownPart = "\x01"

// heldValues gives a variable at most maxHeld values, and follows one
// value into another at most heldDepth variables deep.
const (
	maxHeld   = 32
	heldDepth = 8
)

// heldValues are the texts the line gives a variable, each expanded as
// bash would with what Kyro knows (see heldConfig). clear is unset when
// the line also sets it in a way that gives no text (read, a loop with no
// list), or gives it more values than Kyro follows.
func (cl *classifier) heldValues(name string, sc *scope, depth int) (vals []string, clear bool) {
	held := cl.literals[name]
	n := 0
	for _, h := range held {
		if n++; h.each {
			n++ // a for loop counts as two sets (see scanSets)
		}
	}
	clear = n >= cl.sets[name]
	cfg := cl.heldConfig(sc, depth, map[string]string{name: unknownPart})
	for _, h := range held {
		// A value that uses the variable itself (CMD="$CMD more") is
		// expanded with each value it held before, as += adds to them.
		olds := []string{unknownPart}
		if !h.each && !h.add && len(vals) > 0 && usesVar(h.words, name) {
			olds = append([]string(nil), vals...)
		}
		for _, old := range olds {
			c := cfg
			if old != unknownPart {
				c = cl.heldConfig(sc, depth, map[string]string{name: old})
			}
			var joined []string
			for _, w := range h.words {
				fs := cl.expandHeld(c, w, h.each)
				if h.each {
					vals = append(vals, fs...)
				} else {
					joined = append(joined, fs...)
				}
			}
			v := strings.Join(joined, " ")
			if h.add {
				// What it held, with the text added, or not where a branch
				// adds it.
				sep := ""
				if h.array {
					sep = " "
				}
				for _, p := range vals {
					vals = append(vals, p+sep+v)
				}
			}
			if !h.each {
				vals = append(vals, v)
			}
		}
		if len(vals) > maxHeld {
			return vals[:maxHeld], false
		}
	}
	return vals, clear
}

// usesVar reports words that expand the variable name.
func usesVar(words []*syntax.Word, name string) bool {
	found := false
	for _, w := range words {
		syntax.Walk(w, func(n syntax.Node) bool {
			if pe, ok := n.(*syntax.ParamExp); ok && pe.Param != nil && pe.Param.Value == name {
				found = true
			}
			return !found
		})
	}
	return found
}

// heldConfig expands words as bash would with what Kyro knows: over's
// values, a variable Kyro knows, or one the line gives a single value
// (followed at most heldDepth deep); any other part, or what runs, is
// unknownPart. Words split as bash's own IFS splits them, unless over
// gives IFS (see heldWords).
func (cl *classifier) heldConfig(sc *scope, depth int, over map[string]string) *expand.Config {
	known := cl.cfg(sc).Env
	memo := map[string]string{}
	return &expand.Config{
		Env: expand.FuncEnviron(func(v string) string {
			if x, ok := over[v]; ok {
				return x
			}
			if v == "IFS" {
				return "" // unset: bash's own
			}
			if x := known.Get(v); x.IsSet() {
				return x.String()
			}
			if x, ok := memo[v]; ok {
				return x
			}
			memo[v] = unknownPart
			if depth < heldDepth {
				if vs, _ := cl.heldValues(v, sc, depth+1); len(vs) == 1 && len(vs[0]) <= maxValue {
					memo[v] = vs[0]
				}
			}
			return memo[v]
		}),
		CmdSubst:  func(w io.Writer, _ *syntax.CmdSubst) error { _, err := io.WriteString(w, unknownPart); return err },
		ProcSubst: func(*syntax.ProcSubst) (string, error) { return unknownPart, nil },
	}
}

// expandHeld expands w with cfg (see heldConfig): into the words bash
// makes of it with each, or else its text as an assignment takes it.
func (cl *classifier) expandHeld(cfg *expand.Config, w *syntax.Word, each bool) (out []string) {
	defer func() {
		if x := recover(); x != nil {
			if x == errTooDeep {
				panic(x)
			}
			out = []string{unknownPart}
		}
	}()
	if !cl.sized(cfg, w, maxWord) {
		return []string{unknownPart}
	}
	if each {
		out, err := expand.Fields(cfg, w)
		if err != nil {
			return []string{unknownPart}
		}
		cl.spend(len(out))
		return out
	}
	s, err := expand.Literal(cfg, w)
	if err != nil {
		return []string{unknownPart}
	}
	cl.spend(1)
	return []string{s}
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
