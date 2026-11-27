package permission

import (
	"errors"
	"os"
	"path"
	"strings"

	"mvdan.cc/sh/v3/expand"
	"mvdan.cc/sh/v3/syntax"
)

// Finding is the judgement on one simple command of a shell line.
type Finding struct {
	Category Category
	Reason   string
	Detail   string // the simple command as written, redirections included

	readOnly bool     // clearly read-only (allowed without asking in Ask mode)
	inside   bool     // a delete whose every target is inside the project
	cmdText  string   // the command without its redirections
	effText  string   // the command from its real command word on (after sudo, env, ...)
	redirCat Category // what the redirections alone do
	cwd      string   // the folder it runs in ("" when not known)
	// words are the command as it runs, its words expanded: rules match
	// these as well as the text, so "docker" run and /usr/bin/docker run
	// are docker run. The first is the line as run, then the real command
	// (after sudo, env...), then forms with the program's base name and
	// without the options before its subcommand, for deny and ask rules.
	words      []string
	unknownCmd bool // the command word cannot be read: no allow rule covers it
	hdoc       bool // it reads a heredoc, whose body is not in Detail
}

// Classify parses a shell line and judges every simple command in it,
// including those inside pipelines, lists, subshells, command and process
// substitutions, compound commands, functions and `bash -c` strings. A line
// that cannot be parsed yields a single unclear finding.
func Classify(command string, root, home string) []Finding {
	return classifyWith(command, newPathEnv(root, home, ""))
}

const maxDepth = 8

var errNotLiteral = errors.New("not a literal")

const (
	hdocOp     = syntax.Hdoc
	dashHdocOp = syntax.DashHdoc
	wordHdocOp = syntax.WordHdoc
	rdrInOp    = syntax.RdrIn
	rdrOutOp   = syntax.RdrOut
	appOutOp   = syntax.AppOut
	rdrClobOp  = syntax.RdrClob
	rdrAllOp   = syntax.RdrAll
)

type classifier struct {
	pe        *pathEnv
	out       []Finding
	downloads map[string]bool // files fetched from the network earlier in the line
	depth     int
	temps     map[string]bool   // variables that hold only a throwaway path or nothing (see tempVars)
	scan      *setScan          // where the outer line sets each variable
	loop      map[string]string // a for loop's variable while one of its values is judged
	// changed are the variables Kyro knows the value of (KYRO_TMP, HOME,
	// TMPDIR, PWD) that this line, or a shell it starts, sets itself: from
	// then on their value is unknown, so "$KYRO_TMP" after KYRO_TMP=. is not
	// taken for the scratch folder. Kept across nested `bash -c` strings.
	changed map[string]bool
	defs    map[string]definite // variables with a certain value from a point on (see definiteVars)
	pos     int                 // offset of the statement being judged
	src     string              // the source being walked: word positions point into it
	sets    map[string]int      // how often this source sets each variable (see scanSets)
	// stdin is what a statement reads on standard input when the line shows
	// it: a pipe from echo or printf, or a folder whose paths a pipe from
	// find, git ls-files or grep -l prints.
	stdin map[*syntax.Stmt]input
	// xargsRepl is xargs -I's replace string while its command is judged
	// with input nobody can see: an argument holding it is not known.
	xargsRepl string
	// linked is set once the line makes a link (ln, cp -s, cp -l): a path
	// checked now may lead elsewhere when the line runs.
	linked bool
	links  map[string]string // links the line makes whose target is known: link -> target
	// distrust is set when the line makes a link anywhere: it is judged a
	// second time from the start, trusting no path checked now to stay
	// where it is.
	distrust bool
	cdpath   bool                  // CDPATH is set: cd to a plain name may go elsewhere
	slashed  bool                  // judging a line again with / for \ (see parse)
	ps       bool                  // judging a PowerShell or cmd script
	funcs    map[string]funcDef    // functions the line defines
	aliases  map[string]string     // aliases the line defines, and the text each stands for
	top      map[*syntax.Stmt]bool // the outer line's own statements
	calling  map[string]bool       // functions being judged at a call, against recursion
	// configHits counts writes to Kyro's or git's settings (see configFile),
	// so the finding can say so.
	configHits int
}

// funcDef is a function the line defines: its body runs, in the shell that
// calls it, wherever its name is called.
type funcDef struct {
	src  string
	body *syntax.Stmt
	pos  int  // where it is defined
	top  bool // defined by a statement of the outer line itself, which always runs
}

// callFunc judges a call of a function the line defines: its body runs
// here, in this folder, and a cd in it moves this shell. A function defined
// by a statement of the line before the call is the one that runs; one
// defined elsewhere (in a branch, later) may or may not be, so a folder it
// changes to is not known after it.
func (cl *classifier) callFunc(name string, st *syntax.Stmt, sc *scope, piped bool) {
	def, ok := cl.funcs[name]
	if !ok || cl.calling[name] || cl.depth >= maxDepth {
		return
	}
	if cl.calling == nil {
		cl.calling = map[string]bool{}
	}
	cl.calling[name] = true
	savedSrc, savedTemps, savedDefs, savedScan, savedLoop, savedPos := cl.src, cl.temps, cl.defs, cl.scan, cl.loop, cl.pos
	same := def.src == cl.src
	if !same {
		cl.temps, cl.defs, cl.scan, cl.loop = nil, nil, nil, nil
	}
	cl.src = def.src
	runs := same && def.top && def.pos < int(st.Pos().Offset())
	c := *sc
	cl.stmt(def.src, def.body, &c, piped)
	cl.src, cl.temps, cl.defs, cl.scan, cl.loop, cl.pos = savedSrc, savedTemps, savedDefs, savedScan, savedLoop, savedPos
	delete(cl.calling, name)
	switch {
	case runs:
		*sc = c
	case c != *sc:
		sc.known = false
	}
}

// modelled reports a command name whose meaning Kyro reads into a line: a
// function or alias of that name changes what the line does.
func modelled(name string) bool {
	b := strings.ToLower(name)
	if modelledNames[b] || roUtils[b] || nonReading[b] || leaveAny[b] || systemAny[b] || taskRunners[b] || shellNames[b] || pkgVerbs[b] != nil {
		return true
	}
	if _, ok := interpreterName(b); ok {
		return true
	}
	return strings.HasPrefix(b, "mkfs") || strings.HasPrefix(b, "newfs")
}

var modelledNames = set(
	"cd", "pushd", "popd", "mktemp", "eval", "source", ".", "trap", "watch", "parallel", "script", "rm", "rmdir", "unlink",
	"srm", "shred", "truncate", "wipefs", "find", "mv", "cp", "install", "ginstall", "touch", "mkdir", "tee", "mkfifo",
	"ln", "dd", "sort", "uniq", "tar", "bsdtar", "gtar", "unzip", "7z", "7za", "7zr", "unrar", "cpio", "jar", "ar",
	"gzip", "gunzip", "bzip2", "bunzip2", "xz", "unxz", "zstd", "unzstd", "lz4", "uncompress", "sed", "mkdosfs",
	"mkntfs", "mkexfatfs", "diskutil", "chmod", "chown", "chgrp", "git", "curl", "wget", "scp", "rsync", "http",
	"https", "xh", "xhs", "httpie", "gh", "docker", "podman", "nerdctl", "docker-compose", "podman-compose", "kubectl",
	"oc", "helm", "terraform", "tofu", "terragrunt", "npm", "pnpm", "yarn", "bun", "npx", "bunx", "pip", "pip3", "uv",
	"cargo", "twine", "flit", "hatch", "poetry", "gem", "dotnet", "go", "brew", "pacman", "yay", "paru", "pamac",
	"dpkg", "rpm", "nix-env", "nix-channel", "nix-collect-garbage", "nix", "softwareupdate", "pipx", "crontab",
	"defaults", "sysctl", "security", "printenv", "set", "kill", "pkill", "killall", "xkill", "skill", "fuser",
	"shutdown", "reboot", "halt", "poweroff", "init", "telinit", "systemctl", "service", "launchctl", "pm2",
	"supervisorctl", "tmux", "screen", "psql", "mysql", "mariadb", "sqlite3", "sqlite", "duckdb", "redis-cli",
	"mongosh", "mongo", "sudo", "doas", "pkexec", "run0", "su", "runuser", "env", "nice", "nohup", "time", "timeout",
	"stdbuf", "ionice", "command", "builtin", "busybox", "setsid", "chronic", "unbuffer", "exec", "caffeinate",
	"xargs", "export", "declare", "typeset", "local", "readonly", "unset", "read", "mapfile", "readarray", "alias",
	"unalias", "shopt", "hash", "enable", "exit", "return", "wait", "true", "false", "printf", "echo", "test", "[",
)

type input struct {
	text  string   // the text itself, when known
	known bool     // text is all of it
	under []string // otherwise: the folders whose paths it lists, if known
}

// scope is the shell state that matters for paths: the working directory.
type scope struct {
	cwd   string
	known bool
	stack string // pushd's folders, newest last, each after a NUL ("\x01" for one not known)
}

// knownCwd is the scope's folder, or "" when it is not known.
func knownCwd(sc *scope) string {
	if sc == nil || !sc.known {
		return ""
	}
	return sc.cwd
}

// cmdCtx is the context one simple command runs in.
type cmdCtx struct {
	src   string
	st    *syntax.Stmt // may be nil for commands run by find -exec and the like
	sc    *scope
	piped bool   // standard input comes from a pipe
	xargs bool   // more arguments arrive on standard input
	in    *input // what standard input holds, when the line shows it
}

// result is the judgement on one command before redirections.
type result struct {
	cat     Category
	ro      bool
	eff     *syntax.Word // the real command word, after wrappers
	secrets bool         // the handler already checked its arguments for secrets
	inside  bool         // a delete whose every target is inside the project
	argv    []arg        // the real command and its arguments, after wrappers
}

// arg is one argument after expansion. known is false when its value depends
// on something we cannot see (a variable, a command substitution, ...).
type arg struct {
	val   string
	known bool
	word  *syntax.Word
}

func classifyWith(command string, pe *pathEnv) (out []Finding) {
	defer func() {
		if recover() != nil {
			out = []Finding{unclearFinding(command)}
		}
	}()
	run := func(distrust bool) *classifier {
		cl := &classifier{pe: pe, downloads: map[string]bool{}, distrust: distrust, linked: distrust}
		sc := &scope{cwd: pe.root, known: pe.root != ""}
		cl.parse(command, sc)
		return cl
	}
	cl := run(false)
	if cl.linked {
		// The line makes a link: what a path leads to may change while it
		// runs, so the line is judged again trusting no path to stay where
		// it is now.
		cl = run(true)
	}
	return cl.out
}

func unclearFinding(detail string) Finding {
	d := strings.TrimSpace(detail)
	return Finding{Category: CatUnclear, Reason: reasonUnclear, Detail: d, cmdText: d}
}

func (cl *classifier) add(f Finding) {
	if f.Reason == "" {
		f.Reason = reasonFor(f.Category)
	}
	cl.out = append(cl.out, f)
}

// parse parses src as a bash script and walks it.
func (cl *classifier) parse(src string, sc *scope) {
	if strings.TrimSpace(src) == "" {
		return
	}
	if cl.depth >= maxDepth {
		cl.add(unclearFinding(src))
		return
	}
	f, err := syntax.NewParser(syntax.Variant(syntax.LangBash)).Parse(strings.NewReader(src), "")
	if err != nil {
		cl.add(unclearFinding(src))
		if !cl.slashed && strings.Contains(src, `\`) && looksWindows(src) {
			// Written for cmd or PowerShell, where \ escapes nothing (cmd /c
			// "rd /s /q C:\"): judged once more with / for \, so what it
			// would destroy is still seen.
			cl.slashed = true
			cl.parse(strings.ReplaceAll(src, `\`, "/"), sc)
			cl.slashed = false
		}
		return
	}
	// Offsets belong to one source: the outer line's temp variables mean
	// nothing inside a nested `bash -c` string.
	savedTemps, savedDefs, savedPos, savedScan, savedLoop := cl.temps, cl.defs, cl.pos, cl.scan, cl.loop
	savedSrc, savedSets := cl.src, cl.sets
	cl.temps, cl.defs, cl.scan, cl.loop = nil, nil, nil, nil
	cl.src = src
	if cl.changed == nil {
		cl.changed = map[string]bool{}
	}
	{
		sc := scanSets(f)
		for _, name := range []string{"KYRO_TMP", "HOME", "TMPDIR", "PWD"} {
			if sc.poisoned || sc.sets[name] > 0 {
				cl.changed[name] = true
			}
		}
		cl.sets = map[string]int{}
		for k, v := range sc.sets {
			cl.sets[k] = v - sc.kept[k]
		}
		if sc.sets["CDPATH"] > 0 || sc.poisoned || os.Getenv("CDPATH") != "" {
			cl.cdpath = true
		}
	}
	if cl.depth == 0 {
		cl.top = map[*syntax.Stmt]bool{}
		for _, s := range f.Stmts {
			cl.top[s] = true
		}
		sc := scanSets(f)
		defs := cl.definiteVars(f, sc)
		cl.defs = defs // a throwaway value may be built from a certain one
		cl.temps = cl.tempVars(sc)
		cl.scan = &sc
	} else if cl.depth == 1 && savedScan != nil && !savedScan.poisoned {
		// A `sh -c` string run by the line: its own throwaway variables, but
		// only names the outer line never sets (it could export one into
		// the new shell, where a branch not taken would leave its value).
		sc := scanSets(f)
		for name, plain := range cl.tempVars(sc) {
			if savedSets[name] > 0 {
				continue
			}
			if cl.temps == nil {
				cl.temps = map[string]bool{}
			}
			cl.temps[name] = plain
		}
	}
	cl.depth++
	defer func() {
		cl.depth--
		cl.temps, cl.defs, cl.pos, cl.scan, cl.loop = savedTemps, savedDefs, savedPos, savedScan, savedLoop
		cl.src, cl.sets = savedSrc, savedSets
	}()
	cl.stmts(src, f.Stmts, sc, false)
}

func (cl *classifier) stmts(src string, list []*syntax.Stmt, sc *scope, piped bool) {
	for _, s := range list {
		cl.stmt(src, s, sc, piped)
	}
}

func (cl *classifier) stmt(src string, s *syntax.Stmt, sc *scope, piped bool) {
	if s == nil {
		return
	}
	cl.pos = int(s.Pos().Offset())
	switch x := s.Cmd.(type) {
	case nil:
		cl.call(src, s, nil, sc, piped)
		return
	case *syntax.CallExpr:
		cl.call(src, s, x, sc, piped)
		return
	case *syntax.DeclClause:
		cl.decl(src, s, x, sc)
		return
	case *syntax.BinaryCmd:
		if x.Op == syntax.Pipe || x.Op == syntax.PipeAll {
			l, r := *sc, *sc
			if in, ok := cl.output(x.X, &l); ok {
				if cl.stdin == nil {
					cl.stdin = map[*syntax.Stmt]input{}
				}
				cl.stdin[x.Y] = in
			}
			cl.stmt(src, x.X, &l, piped)
			cl.stmt(src, x.Y, &r, true)
		} else {
			cl.stmt(src, x.X, sc, piped)
			cl.stmt(src, x.Y, sc, piped)
		}
	case *syntax.Subshell:
		c := *sc
		cl.stmts(src, x.Stmts, &c, piped)
	case *syntax.Block:
		cl.stmts(src, x.Stmts, sc, piped)
	case *syntax.IfClause:
		for c := x; c != nil; c = c.Else {
			cl.stmts(src, c.Cond, sc, piped)
			cl.stmts(src, c.Then, sc, piped)
		}
	case *syntax.WhileClause:
		cl.stmts(src, x.Cond, sc, piped)
		cl.stmts(src, x.Do, sc, piped)
	case *syntax.ForClause:
		switch l := x.Loop.(type) {
		case *syntax.WordIter:
			for _, w := range l.Items {
				cl.subsWord(src, w, sc)
			}
			if name, vals, ok := cl.loopValues(l, x.Do, sc); ok {
				cl.eachValue(src, name, vals, x.Do, sc, piped)
				break
			}
			cl.stmts(src, x.Do, sc, piped)
		case *syntax.CStyleLoop:
			cl.subsNode(src, l, sc)
			cl.stmts(src, x.Do, sc, piped)
		default:
			cl.stmts(src, x.Do, sc, piped)
		}
	case *syntax.CaseClause:
		cl.subsWord(src, x.Word, sc)
		for _, it := range x.Items {
			for _, p := range it.Patterns {
				cl.subsWord(src, p, sc)
			}
			cl.stmts(src, it.Stmts, sc, piped)
		}
	case *syntax.FuncDecl:
		d := text(src, s.Pos(), stmtEnd(s))
		if forkBomb(x) {
			cl.add(Finding{Category: CatDisaster, Detail: d, cmdText: d})
		}
		if x.Name != nil {
			name := x.Name.Value
			if modelled(name) {
				// A function named like a command Kyro reads (cd, mktemp,
				// rm...) changes what that command does in the rest of the
				// line, which Kyro judged as the real one.
				cl.add(Finding{Category: CatUnclear, Detail: d, cmdText: d, cwd: knownCwd(sc)})
			}
			if cl.funcs == nil {
				cl.funcs = map[string]funcDef{}
			}
			cl.funcs[name] = funcDef{src: src, body: x.Body, pos: int(s.Pos().Offset()), top: cl.top[s]}
		}
		c := *sc
		cl.stmt(src, x.Body, &c, false)
	case *syntax.ArithmCmd:
		cl.subsNode(src, x, sc)
	case *syntax.TestClause:
		cl.subsNode(src, x, sc)
	case *syntax.LetClause:
		cl.subsNode(src, x, sc)
	case *syntax.TimeClause:
		cl.stmt(src, x.Stmt, sc, piped)
	case *syntax.CoprocClause:
		c := *sc
		cl.stmt(src, x.Stmt, &c, piped)
	case *syntax.TestDecl:
		cl.stmt(src, x.Body, sc, piped)
	default:
		cl.add(unclearFinding(text(src, s.Pos(), stmtEnd(s))))
	}
	// Redirections on a compound command apply to all of it.
	if len(s.Redirs) > 0 {
		for _, r := range s.Redirs {
			cl.subsWord(src, r.Word, sc)
			cl.subsWord(src, r.Hdoc, sc)
		}
		cat, writes := cl.redirects(s.Redirs, sc)
		if writes || rank(cat) > rank(CatShell) {
			d := text(src, s.Pos(), stmtEnd(s))
			if cat == "" {
				cat = CatShell
			}
			cl.add(Finding{Category: cat, Detail: d, cmdText: d, redirCat: cat, cwd: knownCwd(sc)})
		}
	}
}

// loopValues reports a for loop over fixed words whose variable nothing
// else in the line sets: each value is then known, and the body is judged
// once for each, so "rm -rf m_$m" deletes exactly the paths it names.
func (cl *classifier) loopValues(l *syntax.WordIter, body []*syntax.Stmt, sc *scope) (string, []string, bool) {
	if cl.scan == nil || cl.scan.poisoned || cl.scan.sets["IFS"] > 0 || l.Name == nil || len(l.Items) == 0 || len(l.Items) > 32 {
		return "", nil, false
	}
	name := l.Name.Value
	// Only for loops set it (in this line, the loop's own value holds in
	// its body), and none inside this one sets it again.
	if cl.scan.sets[name]+cl.scan.unsets[name] != 2*cl.scan.iters[name] || shellSet[name] || kyroEnv[name] {
		return "", nil, false
	}
	if _, bound := cl.loop[name]; bound {
		return "", nil, false
	}
	inner := false
	for _, s := range body {
		syntax.Walk(s, func(n syntax.Node) bool {
			if w, ok := n.(*syntax.WordIter); ok && w.Name != nil && w.Name.Value == name {
				inner = true
			}
			return !inner
		})
	}
	if inner {
		return "", nil, false
	}
	var vals []string
	for _, w := range l.Items {
		v, ok := staticText(w)
		if ok && v != "" && cl.unquotedGlob(w) && !strings.ContainsAny(v, "{}~$`\\ \t\n") {
			// A glob: the names it matches now, or itself when it matches
			// none (bash then keeps the word as it is).
			m, ok := cl.globNow(v, sc)
			if !ok {
				return "", nil, false
			}
			vals = append(vals, m...)
			continue
		}
		if !ok || v == "" || !plainPath(v) || strings.ContainsAny(v, "{}~$`\\") {
			return "", nil, false
		}
		vals = append(vals, v)
	}
	if len(vals) > 32 {
		return "", nil, false
	}
	return name, vals, true
}

// unquotedGlob reports a word whose wildcards are not quoted.
func (cl *classifier) unquotedGlob(w *syntax.Word) bool {
	for _, p := range w.Parts {
		if l, ok := p.(*syntax.Lit); ok && hasGlob(l.Value) {
			return true
		}
	}
	return false
}

// globNow lists what a glob matches in the folder the line is in, as bash
// would write each match (relative when the glob is). Not once the line
// has made a link, after which a match may lead anywhere.
func (cl *classifier) globNow(pat string, sc *scope) ([]string, bool) {
	if cl.linked || cl.distrust || !sc.known && !isAbsPath(pat) {
		return nil, false
	}
	abs := cl.pe.canon(pat)
	if !isAbsPath(pat) {
		abs = sc.cwd + "/" + abs
	}
	if _, err := pathMatch(abs, ""); err != nil {
		return nil, false
	}
	matches := globPaths(abs)
	if len(matches) > 32 {
		return nil, false
	}
	if len(matches) == 0 {
		return []string{pat}, true
	}
	out := make([]string, 0, len(matches))
	for _, m := range matches {
		if !isAbsPath(pat) {
			m = strings.TrimPrefix(m, strings.TrimSuffix(sc.cwd, "/")+"/")
		}
		if strings.ContainsAny(m, "{}~$`\\\n") {
			return nil, false
		}
		out = append(out, m)
	}
	return out, true
}

// eachValue judges a loop body once for each of its variable's values.
// After the loop the folder is known only if every pass ends in the same.
func (cl *classifier) eachValue(src, name string, vals []string, body []*syntax.Stmt, sc *scope, piped bool) {
	saved := cl.loop
	defer func() { cl.loop = saved }()
	var end *scope
	same := true
	for _, v := range vals {
		next := map[string]string{}
		for k, x := range saved {
			next[k] = x
		}
		next[name] = v
		cl.loop = next
		c := *sc
		cl.stmts(src, body, &c, piped)
		if end == nil {
			e := c
			end = &e
		} else if *end != c {
			same = false
		}
	}
	if end != nil && same {
		*sc = *end
	} else {
		sc.known = false
	}
}

// subsWord walks command and process substitutions inside a word.
func (cl *classifier) subsWord(src string, w *syntax.Word, sc *scope) {
	if w == nil {
		return
	}
	cl.subsNode(src, w, sc)
}

func (cl *classifier) subsNode(src string, n syntax.Node, sc *scope) {
	syntax.Walk(n, func(x syntax.Node) bool {
		switch x := x.(type) {
		case *syntax.CmdSubst:
			c := *sc
			cl.stmts(src, x.Stmts, &c, false)
			return false
		case *syntax.ProcSubst:
			// >(cmd) feeds the outer command's output into cmd.
			c := *sc
			cl.stmts(src, x.Stmts, &c, x.Op == syntax.CmdOut)
			return false
		}
		return true
	})
}

// text returns the trimmed source between two positions.
func text(src string, a, b syntax.Pos) string {
	s, e := int(a.Offset()), int(b.Offset())
	if s < 0 || e > len(src) || s > e {
		return ""
	}
	return strings.TrimSpace(src[s:e])
}

// stmtEnd is where a statement ends, its trailing ; or & left out.
func stmtEnd(s *syntax.Stmt) syntax.Pos {
	if s.Semicolon.IsValid() {
		return s.Semicolon
	}
	return s.End()
}

// stmtText is the simple command with its redirections (heredoc bodies left
// out).
func stmtText(src string, st *syntax.Stmt, ce *syntax.CallExpr) string {
	var start, end syntax.Pos
	set := func(a, b syntax.Pos) {
		if !start.IsValid() || a.Offset() < start.Offset() {
			start = a
		}
		if !end.IsValid() || b.Offset() > end.Offset() {
			end = b
		}
	}
	if ce != nil && (len(ce.Args) > 0 || len(ce.Assigns) > 0) {
		set(ce.Pos(), ce.End())
	}
	for _, r := range st.Redirs {
		if r.Word != nil {
			set(r.Pos(), r.Word.End())
		}
	}
	if !start.IsValid() {
		return ""
	}
	return text(src, start, end)
}

func (cl *classifier) cfg(sc *scope) *expand.Config {
	pe := cl.pe
	return &expand.Config{
		Env: expand.FuncEnviron(func(name string) string {
			if cl.changed[name] {
				return "" // the line sets it itself: its value is not known
			}
			switch name {
			case "HOME":
				return pe.home
			case "TMPDIR":
				return os.TempDir()
			case "KYRO_TMP": // set by Kyro itself for every command
				return pe.scratch
			case "PWD":
				if sc.known {
					return sc.cwd
				}
				return ""
			}
			if v, ok := cl.loop[name]; ok {
				return v
			}
			if d, ok := cl.defs[name]; ok && cl.pos > d.after && cl.pos < d.until {
				return d.value
			}
			return ""
		}),
		NoUnset:   true,
		ProcSubst: func(*syntax.ProcSubst) (string, error) { return "", errNotLiteral },
	}
}

func fields(cfg *expand.Config, w *syntax.Word) (fs []string, ok bool) {
	defer func() {
		if recover() != nil {
			fs, ok = nil, false
		}
	}()
	fs, err := expand.Fields(cfg, w)
	return fs, err == nil
}

// argv expands words into arguments the way bash would (brace and tilde
// expansion, quote removal), without running anything or globbing.
func argv(cfg *expand.Config, words []*syntax.Word) []arg {
	var out []arg
	for _, w := range words {
		fs, ok := fields(cfg, w)
		if !ok {
			out = append(out, arg{word: w})
			continue
		}
		for _, f := range fs {
			out = append(out, arg{val: f, known: true, word: w})
		}
	}
	return out
}

// wordArg expands a single word (a redirection target, say).
func wordArg(cfg *expand.Config, w *syntax.Word) arg {
	if w == nil {
		return arg{}
	}
	fs, ok := fields(cfg, w)
	if !ok || len(fs) != 1 {
		return arg{word: w}
	}
	return arg{val: fs[0], known: true, word: w}
}

func document(cfg *expand.Config, w *syntax.Word) (s string, ok bool) {
	defer func() {
		if recover() != nil {
			s, ok = "", false
		}
	}()
	if w == nil {
		return "", true
	}
	s, err := expand.Document(cfg, w)
	return s, err == nil
}

// call judges one simple command (or a statement made of redirections only).
func (cl *classifier) call(src string, st *syntax.Stmt, ce *syntax.CallExpr, sc *scope, piped bool) {
	// Substitutions run first, in a copy of the shell state.
	if ce != nil {
		for _, a := range ce.Assigns {
			cl.subsNode(src, a, sc)
		}
		for _, w := range ce.Args {
			cl.subsWord(src, w, sc)
		}
	}
	for _, r := range st.Redirs {
		cl.subsWord(src, r.Word, sc)
		cl.subsWord(src, r.Hdoc, sc)
	}
	f := Finding{Detail: stmtText(src, st, ce), cwd: knownCwd(sc)}
	hits := cl.configHits
	defer func() {
		if cl.configHits > hits && len(cl.out) > 0 {
			if last := &cl.out[len(cl.out)-1]; last.Category == CatSystem && last.Detail == f.Detail {
				last.Reason = reasonConfig
			}
		}
	}()
	if ce != nil && (len(ce.Args) > 0 || len(ce.Assigns) > 0) {
		f.cmdText = text(src, ce.Pos(), ce.End())
	}
	redirCat, writes := cl.redirects(st.Redirs, sc)
	f.redirCat = redirCat

	if ce == nil || len(ce.Args) == 0 {
		// Plain assignments and bare redirections.
		f.Category = stricter(CatShell, redirCat)
		f.readOnly = !writes && f.Category == CatShell && harmlessAssigns(ce)
		cl.add(f)
		return
	}
	cx := &cmdCtx{src: src, st: st, sc: sc, piped: piped}
	if in, ok := cl.stdin[st]; ok && piped {
		cx.in = &in
	}
	if in, ok := cl.redirInput(st, sc); ok {
		cx.in = &in
	}
	av := argv(cl.cfg(sc), ce.Args)
	res := cl.command(av, cx)
	if len(av) > 0 && av[0].known {
		cl.callFunc(av[0].val, st, sc, piped)
		if code, ok := cl.aliases[av[0].val]; ok && !cl.calling["alias "+av[0].val] {
			// An alias defined earlier in the line runs its text in this
			// shell, in place of the command.
			if cl.calling == nil {
				cl.calling = map[string]bool{}
			}
			cl.calling["alias "+av[0].val] = true
			cl.parse(code, sc)
			delete(cl.calling, "alias "+av[0].val)
		}
	}
	if res.eff != nil {
		f.effText = text(src, res.eff.Pos(), ce.End())
	}
	if res.cat == "" {
		res.cat = CatShell
	}
	f.Category = stricter(res.cat, redirCat)
	if cl.keyVar(st, ce) {
		f.Category = stricter(f.Category, CatSecrets)
	}
	f.words = cl.ruleWords(av, res.argv)
	f.unknownCmd = len(av) > 0 && !av[0].known || len(res.argv) > 0 && !res.argv[0].known
	f.hdoc = hasHdoc(st)
	f.readOnly = res.ro && !writes && len(ce.Assigns) == 0 && f.Category == CatShell
	f.inside = res.inside && f.Category == CatDelete
	cl.add(f)
}

// hasHdoc reports a statement that reads a heredoc.
func hasHdoc(st *syntax.Stmt) bool {
	if st == nil {
		return false
	}
	for _, r := range st.Redirs {
		if r.Op == hdocOp || r.Op == dashHdocOp {
			return true
		}
	}
	return false
}

// ruleWords are the spellings of a command saved rules are matched with
// (see Finding.words): the expanded command as written, the expanded real
// command, then for deny and ask rules each with the program's base name
// and without the options before its subcommand.
func (cl *classifier) ruleWords(av, eff []arg) []string {
	join := func(as []arg, base bool) string {
		parts := make([]string, 0, len(as))
		for i, a := range as {
			v := a.val
			switch {
			case !a.known && a.word != nil:
				v = text(cl.src, a.word.Pos(), a.word.End())
			case !a.known:
				v = "?"
			case i == 0 && base:
				v = path.Base(v)
			case v == "" || strings.ContainsAny(v, " \t\n"):
				v = shellQuote(v)
			}
			parts = append(parts, v)
		}
		return strings.Join(parts, " ")
	}
	if len(av) == 0 {
		return nil
	}
	out := []string{join(av, false)}
	if len(eff) == 0 {
		eff = av
	}
	out = append(out, join(eff, false), join(eff, true), strings.ToLower(join(eff[:1], true))+strings.TrimPrefix(join(eff, true), join(eff[:1], true)))
	// The subcommand after the options before it: docker --context x run
	// is matched as docker run too. A word after an option may be its value.
	for k := 2; k < len(eff) && k <= 8; k++ {
		ok := true
		for j := 1; j < k && ok; j++ {
			opt := eff[j].known && strings.HasPrefix(eff[j].val, "-")
			value := j > 1 && eff[j-1].known && strings.HasPrefix(eff[j-1].val, "-") && !strings.Contains(eff[j-1].val, "=")
			ok = opt || value
		}
		if !ok {
			break
		}
		if a := eff[k]; a.known && !strings.HasPrefix(a.val, "-") {
			out = append(out, join(append([]arg{eff[0]}, eff[k:]...), true))
		}
	}
	return out
}

// keyNames are fragments of variable names that hold keys, tokens,
// secrets or passwords.
var keyNames = []string{"KEY", "TOKEN", "SECRET", "PASSWORD", "PASSWD", "PASSPHRASE", "CREDENTIAL", "PRIVATE", "AUTH"}

func keyName(name string) bool {
	u := strings.ToUpper(name)
	if u == "SSH_AUTH_SOCK" || strings.Contains(u, "AUTHOR") {
		return false
	}
	if u == "PASS" || strings.HasSuffix(u, "_PASS") || strings.HasSuffix(u, "_PW") || strings.HasSuffix(u, "_PWD") && u != "OLDPWD" {
		return true
	}
	for _, k := range keyNames {
		if strings.Contains(u, k) {
			return true
		}
	}
	return false
}

// keyVar reports a statement that expands a variable named like a key,
// token, secret or password ("$GITHUB_TOKEN") that the line does not set
// itself, or a variable named at run time (${!name}): its value is shown or
// sent wherever the command puts it. A test of whether it is set (${X:+x},
// ${#X}) shows nothing. Command substitutions are judged on their own.
func (cl *classifier) keyVar(st *syntax.Stmt, ce *syntax.CallExpr) bool {
	found := false
	visit := func(n syntax.Node) {
		if n == nil || found {
			return
		}
		syntax.Walk(n, func(x syntax.Node) bool {
			switch p := x.(type) {
			case *syntax.CmdSubst, *syntax.ProcSubst:
				return false
			case *syntax.ParamExp:
				if p.Param == nil || p.Length || p.Exp != nil && (p.Exp.Op == syntax.AlternateUnset || p.Exp.Op == syntax.AlternateUnsetOrNull) {
					return true
				}
				if p.Excl && p.Index == nil && p.Names == 0 {
					found = true
				} else if !p.Excl && keyName(p.Param.Value) && cl.sets[p.Param.Value] == 0 {
					found = true
				}
			}
			return !found
		})
	}
	if ce != nil {
		for _, a := range ce.Assigns {
			visit(a)
		}
		for _, w := range ce.Args {
			visit(w)
		}
	}
	if st != nil {
		for _, r := range st.Redirs {
			if r.Word != nil {
				visit(r.Word)
			}
			if r.Hdoc != nil {
				visit(r.Hdoc)
			}
		}
	}
	return found
}

// Variables whose value changes what later commands run.
var riskyVars = map[string]bool{
	"PATH": true, "LD_PRELOAD": true, "LD_LIBRARY_PATH": true, "DYLD_INSERT_LIBRARIES": true,
	"DYLD_LIBRARY_PATH": true, "BASH_ENV": true, "ENV": true, "IFS": true, "PROMPT_COMMAND": true,
	"PS4": true, "SHELLOPTS": true, "BASHOPTS": true, "CDPATH": true, "GIT_SSH_COMMAND": true,
	"GIT_PAGER": true, "PAGER": true, "EDITOR": true, "VISUAL": true,
}

func harmlessAssigns(ce *syntax.CallExpr) bool {
	if ce == nil {
		return true
	}
	for _, a := range ce.Assigns {
		if a.Name == nil || riskyVars[a.Name.Value] {
			return false
		}
	}
	return true
}

// decl judges export, declare, local, readonly and typeset.
func (cl *classifier) decl(src string, st *syntax.Stmt, d *syntax.DeclClause, sc *scope) {
	for _, a := range d.Args {
		cl.subsNode(src, a, sc)
	}
	for _, r := range st.Redirs {
		cl.subsWord(src, r.Word, sc)
		cl.subsWord(src, r.Hdoc, sc)
	}
	names, dumpFlag, flags := 0, false, 0
	for _, a := range d.Args {
		if a.Name != nil {
			names++
			continue
		}
		lit := ""
		if a.Value != nil {
			lit = a.Value.Lit()
		}
		if strings.HasPrefix(lit, "-") || strings.HasPrefix(lit, "+") {
			flags++
			if strings.ContainsAny(lit, "px") {
				dumpFlag = true
			}
		} else {
			names++
		}
	}
	cat := CatShell
	switch d.Variant.Value {
	case "export":
		if names == 0 {
			cat = CatSecrets // prints every exported variable
		}
	case "declare", "typeset":
		if names == 0 && (flags == 0 || dumpFlag) {
			cat = CatSecrets
		}
	}
	redirCat, _ := cl.redirects(st.Redirs, sc)
	for _, a := range d.Args {
		if cl.keyVar(st, &syntax.CallExpr{Assigns: []*syntax.Assign{a}}) {
			cat = stricter(cat, CatSecrets)
		}
	}
	t := text(src, st.Pos(), stmtEnd(st))
	cl.add(Finding{
		Category: stricter(cat, redirCat),
		Detail:   t,
		cmdText:  text(src, d.Pos(), d.End()),
		redirCat: redirCat,
		cwd:      knownCwd(sc),
	})
}

// output is what a pipeline's left side prints, when the line shows it:
// echo or printf of known words, or the paths find, git ls-files, grep -l
// or rg -l / --files list under known folders.
func (cl *classifier) output(st *syntax.Stmt, sc *scope) (input, bool) {
	if st == nil || len(st.Redirs) > 0 || st.Negated || st.Background {
		return input{}, false
	}
	ce, ok := st.Cmd.(*syntax.CallExpr)
	if !ok || len(ce.Args) == 0 || len(ce.Assigns) > 0 {
		return input{}, false
	}
	av := argv(cl.cfg(sc), ce.Args)
	for _, a := range av {
		if !a.known {
			return input{}, false
		}
	}
	args := vals(av[1:])
	dirs := func(starts []string) (input, bool) {
		if len(starts) == 0 {
			starts = []string{"."}
		}
		var under []string
		for _, s := range starts {
			abs, ok := cl.resolve(arg{val: s, known: true}, sc)
			if !ok {
				return input{}, false
			}
			under = append(under, abs)
		}
		return input{under: under}, true
	}
	switch baseName(av[0].val) {
	case "echo":
		i := 0
		for i < len(args) && (args[i] == "-n" || args[i] == "-e" || args[i] == "-E" || args[i] == "-ne" || args[i] == "-en") {
			i++
		}
		return input{text: strings.Join(args[i:], " ") + "\n", known: true}, true
	case "printf":
		if len(args) == 0 || strings.HasPrefix(args[0], "-") {
			return input{}, false
		}
		if strings.Contains(args[0], "%") {
			return input{text: strings.Join(args[1:], "\n") + "\n", known: true}, true
		}
		return input{text: strings.NewReplacer(`\n`, "\n", `\t`, "\t").Replace(args[0]), known: true}, true
	case "find":
		var starts []string
		for _, a := range args {
			if a == "-L" || a == "-H" || a == "-follow" {
				return input{}, false
			}
			if strings.HasPrefix(a, "-") || a == "(" || a == "!" {
				break
			}
			starts = append(starts, a)
		}
		for _, a := range args {
			if a == "-follow" || a == "-L" || a == "-H" {
				return input{}, false
			}
		}
		return dirs(starts)
	case "git":
		if len(args) > 0 && args[0] == "ls-files" {
			return dirs(nil)
		}
	case "grep", "egrep", "fgrep", "rg":
		list, recursive := false, baseName(av[0].val) == "rg"
		var pos []string
		for _, a := range args {
			switch {
			case a == "-l" || a == "--files-with-matches" || a == "-L" || a == "--files-without-match" || a == "--files":
				list = true
			case a == "-r" || a == "-R" || a == "--recursive":
				recursive = true
			case strings.HasPrefix(a, "--"):
			case strings.HasPrefix(a, "-"):
				if strings.ContainsAny(a[1:], "lL") {
					list = true
				}
				if strings.ContainsAny(a[1:], "rR") {
					recursive = true
				}
				if strings.ContainsAny(a[1:], "efm") {
					return input{}, false // a value Kyro would have to skip
				}
			default:
				pos = append(pos, a)
			}
		}
		if !list || !recursive {
			return input{}, false
		}
		if baseName(av[0].val) != "rg" || !contains(args, "--files") {
			if len(pos) == 0 {
				return input{}, false
			}
			pos = pos[1:] // the pattern
		}
		return dirs(pos)
	}
	return input{}, false
}

// redirInput is what a statement's own redirections give it to read: a
// here-string or a heredoc.
func (cl *classifier) redirInput(st *syntax.Stmt, sc *scope) (input, bool) {
	cfg := cl.cfg(sc)
	for _, r := range st.Redirs {
		switch r.Op {
		case wordHdocOp:
			if a := wordArg(cfg, r.Word); a.known {
				return input{text: a.val + "\n", known: true}, true
			}
			return input{}, true
		case hdocOp, dashHdocOp:
			if body, ok := document(cfg, r.Hdoc); ok {
				return input{text: body, known: true}, true
			}
			return input{}, true
		case rdrInOp:
			return input{}, true
		}
	}
	return input{}, false
}

// redirects judges a statement's redirections: what they write, what they
// read and whether they touch real files.
func (cl *classifier) redirects(rs []*syntax.Redirect, sc *scope) (cat Category, writes bool) {
	if len(rs) == 0 {
		return "", false
	}
	cfg := cl.cfg(sc)
	for _, r := range rs {
		switch r.Op {
		case syntax.RdrOut, syntax.AppOut, syntax.RdrClob, syntax.AppClob,
			syntax.RdrAll, syntax.AppAll, syntax.RdrAllClob, syntax.AppAllClob, syntax.RdrInOut:
			a := wordArg(cfg, r.Word)
			if !a.known {
				writes = true
				cat = stricter(cat, cl.writeUnknown(a, sc))
				continue
			}
			if abs, ok := cl.resolve(a, sc); ok && devSink(abs) {
				continue
			}
			writes = true
			cat = stricter(cat, cl.writeCat(a, sc))
			if r.Op == syntax.RdrInOut && cl.secretArg(a, sc) {
				cat = stricter(cat, CatSecrets)
			}
		case syntax.DplOut:
			a := wordArg(cfg, r.Word)
			if a.known && (a.val == "-" || isDigits(a.val)) {
				continue
			}
			writes = true
			cat = stricter(cat, cl.writeCat(a, sc))
		case syntax.RdrIn:
			a := wordArg(cfg, r.Word)
			if !a.known {
				continue
			}
			if abs, ok := cl.resolve(a, sc); ok && netDev(abs) {
				cat = stricter(cat, CatLeave)
			}
			if cl.secretArg(a, sc) {
				cat = stricter(cat, CatSecrets)
			}
		}
	}
	return cat, writes
}

func isDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// resolve turns an argument into an absolute path, if it can be known.
func (cl *classifier) resolve(a arg, sc *scope) (string, bool) {
	if !a.known || a.val == "" || cl.xargsRepl != "" && strings.Contains(a.val, cl.xargsRepl) {
		return "", false
	}
	v := a.val
	if !sc.known && !isAbsPath(v) && !strings.HasPrefix(v, "~") {
		return "", false
	}
	return cl.pe.abs(v, sc.cwd), true
}

// writeCat judges writing to the path an argument names.
func (cl *classifier) writeCat(a arg, sc *scope) Category {
	abs, ok := cl.resolve(a, sc)
	if !ok {
		return cl.writeUnknown(a, sc)
	}
	switch {
	case blockDevice(abs):
		return CatDisaster
	case netDev(abs):
		return CatLeave
	case devSink(abs):
		return CatShell
	case cl.pe.kyroFile(abs):
		return CatKyro
	case cl.pe.outsideWrite(abs):
		return CatSystem
	case cl.pe.configFile(abs):
		cl.configHits++
		return CatSystem
	}
	return CatShell
}

// writeUnknown judges a write to a path Kyro cannot read: a $(...) or a
// variable it does not know, or a relative path from a folder it does not
// know. That could be anywhere, so it is unclear; except a throwaway
// variable (see tempVars) and what follows it: "$d", "$d.out", "$d/x". The
// variable holds a throwaway path or nothing, and when it holds nothing the
// rest is judged as the path it then is ("$d/x" is /x).
func (cl *classifier) writeUnknown(a arg, sc *scope) Category {
	if a.word == nil {
		return CatUnclear
	}
	rest, ok := cl.withoutTemp(a.word)
	if !ok {
		return CatUnclear
	}
	v := wordArg(cl.cfg(sc), rest)
	switch {
	case !v.known:
		return CatUnclear
	case v.val == "":
		return CatShell
	case strings.HasPrefix(v.val, "/") && !strings.Contains(v.val[1:], "/") && !strings.ContainsAny(v.val, "*?["):
		// A new name at the top of the file system: refused to a user, a
		// stray file at most. One that exists is judged as written.
		if _, err := lstatPath(v.val); err != nil {
			return CatShell
		}
	}
	return cl.writeCat(v, sc)
}

// withoutTemp is a word that starts with a throwaway variable ("$d/x",
// "$d".out, "${d}") with that variable taken out, and whether it was one.
func (cl *classifier) withoutTemp(w *syntax.Word) (*syntax.Word, bool) {
	if w == nil || cl.temps == nil || len(w.Parts) == 0 {
		return nil, false
	}
	isTemp := func(part syntax.WordPart, quoted bool) bool {
		pe, ok := part.(*syntax.ParamExp)
		if !ok || pe.Param == nil || pe.Flags != nil || pe.Excl || pe.Length || pe.Width || pe.IsSet || pe.NestedParam != nil ||
			pe.Index != nil || len(pe.Modifiers) > 0 || pe.Slice != nil || pe.Repl != nil || pe.Names != 0 || pe.Exp != nil {
			return false
		}
		unquoted, found := cl.temps[pe.Param.Value]
		return found && (quoted || unquoted)
	}
	switch first := w.Parts[0].(type) {
	case *syntax.DblQuoted:
		if len(first.Parts) == 0 || !isTemp(first.Parts[0], true) {
			return nil, false
		}
		dq := &syntax.DblQuoted{Left: first.Left, Right: first.Right, Parts: first.Parts[1:]}
		return &syntax.Word{Parts: append([]syntax.WordPart{dq}, w.Parts[1:]...)}, true
	default:
		if !isTemp(first, false) {
			return nil, false
		}
		return &syntax.Word{Parts: w.Parts[1:]}, true
	}
}

// remoteSpec reports host:path style arguments (scp, rsync).
func remoteSpec(v string) bool {
	if v == "" || strings.HasPrefix(v, "/") || strings.HasPrefix(v, ".") || strings.HasPrefix(v, "~") {
		return false
	}
	if len(v) >= 2 && v[1] == ':' && isDriveLetter(v[0]) && (len(v) == 2 || v[2] == '\\' || v[2] == '/') {
		return false // a Windows drive: C:\x
	}
	i := strings.IndexByte(v, ':')
	if i <= 0 {
		return false
	}
	slash := strings.IndexByte(v, '/')
	return slash < 0 || i < slash
}

// secretCandidates lists the file names hidden in an argument: as is,
// after curl's @, after --opt= and after dd's key=.
func secretCandidates(v string) []string {
	out := []string{v}
	if s, ok := strings.CutPrefix(v, "@"); ok {
		out = append(out, s)
	}
	if i := strings.Index(v, "=@"); i >= 0 {
		out = append(out, v[i+2:])
	}
	if strings.HasPrefix(v, "--") {
		if _, after, ok := strings.Cut(v, "="); ok {
			out = append(out, after)
		}
	} else if k, after, ok := strings.Cut(v, "="); ok && k != "" && isWord(k) {
		out = append(out, after)
	}
	if s, ok := strings.CutPrefix(v, "file://"); ok {
		out = append(out, s)
	}
	return out
}

func isWord(s string) bool {
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' || r == '-') {
			return false
		}
	}
	return true
}

// secretArg reports whether an argument names a secret file.
func (cl *classifier) secretArg(a arg, sc *scope) bool {
	if !a.known {
		return a.word != nil && rawSecretHint(text(cl.src, a.word.Pos(), a.word.End()))
	}
	for _, c := range secretCandidates(a.val) {
		if c == "" || strings.HasPrefix(c, "-") || strings.Contains(c, "://") || remoteSpec(c) {
			continue
		}
		if sc.known || isAbsPath(c) || strings.HasPrefix(c, "~") {
			if cl.pe.secret(cl.pe.abs(c, sc.cwd)) {
				return true
			}
		} else if secretBase(path.Base(c)) {
			return true
		}
	}
	return false
}

// Options whose value is a key or file the command uses rather than shows.
var secretSkipOpts = map[string][]string{
	"scp":    {"-i", "-F"},
	"sftp":   {"-i", "-F"},
	"rsync":  {"-e", "--rsh"},
	"curl":   {"--key", "--cert", "-E", "--cacert", "--capath", "--proxy-key", "--proxy-cert"},
	"wget":   {"--private-key", "--certificate", "--ca-certificate"},
	"docker": {"--env-file"},
	"podman": {"--env-file"},
}

// anySecret reports whether a command that reads its arguments is given a
// secret file.
func (cl *classifier) anySecret(base string, args []arg, sc *scope) bool {
	skip := secretSkipOpts[base]
	deep := recursiveRead(base, args)
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a.known {
			name, _, eq := strings.Cut(a.val, "=")
			if name == "--env-file" || contains(skip, name) {
				if !eq {
					i++
				}
				continue
			}
		}
		if cl.secretArg(a, sc) || deep && cl.holdsSecretArg(a, sc) {
			return true
		}
	}
	return false
}

// holdsSecretArg reports an argument naming a folder that holds secret
// folders or files (home, ~/.config...): reading all of it reads them.
func (cl *classifier) holdsSecretArg(a arg, sc *scope) bool {
	abs, ok := cl.resolve(a, sc)
	return ok && cl.pe.holdsSecret(abs)
}

// recursiveRead reports a command that reads whole folders it is given.
func recursiveRead(base string, args []arg) bool {
	switch base {
	case "grep", "egrep", "fgrep", "zgrep":
		return anyFlag(args, "rR", "--recursive", "--dereference-recursive") || anyArg(args, "--directories=recurse") ||
			contains(vals(args), "recurse") && anyArg(args, "-d")
	case "rg", "ag", "ack", "ugrep", "tar", "bsdtar", "gtar", "7z", "7za", "7zr":
		return true
	case "zip":
		return anyFlag(args, "rR", "--recurse-paths")
	case "cp", "rsync":
		return anyFlag(args, "rRa", "--recursive", "--archive")
	case "scp", "sftp":
		return anyFlag(args, "r")
	}
	return false
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func set(xs ...string) map[string]bool {
	m := make(map[string]bool, len(xs))
	for _, x := range xs {
		m[x] = true
	}
	return m
}

// forkBomb reports a function that calls itself in a pipeline or in the
// background, such as :(){ :|:& };:
func forkBomb(fd *syntax.FuncDecl) bool {
	name := ""
	if fd.Name != nil {
		name = fd.Name.Value
	}
	if name == "" || fd.Body == nil {
		return false
	}
	bomb := false
	syntax.Walk(fd.Body, func(n syntax.Node) bool {
		st, ok := n.(*syntax.Stmt)
		if !ok || bomb {
			return !bomb
		}
		bin, isBin := st.Cmd.(*syntax.BinaryCmd)
		if st.Background || isBin && (bin.Op == syntax.Pipe || bin.Op == syntax.PipeAll) {
			if callsName(st, name) {
				bomb = true
				return false
			}
		}
		return true
	})
	return bomb
}

func callsName(n syntax.Node, name string) bool {
	found := false
	syntax.Walk(n, func(x syntax.Node) bool {
		if ce, ok := x.(*syntax.CallExpr); ok && len(ce.Args) > 0 && ce.Args[0].Lit() == name {
			found = true
		}
		return !found
	})
	return found
}

// cd follows the working directory so later relative paths resolve right.
// pushd keeps the folder it leaves for popd to come back to.
func (cl *classifier) cd(args []arg, sc *scope, verb string) {
	if verb == "popd" {
		i := strings.LastIndexByte(sc.stack, 0)
		if len(args) > 0 || i < 0 {
			sc.known = false
			return
		}
		top := sc.stack[i+1:]
		sc.stack = sc.stack[:i]
		sc.cwd, sc.known = top, top != "\x01"
		return
	}
	var target *arg
	for i := range args {
		a := args[i]
		if a.known && (a.val == "-L" || a.val == "-P" || a.val == "-e" || a.val == "-@" || a.val == "--" || verb == "pushd" && a.val == "-n") {
			continue
		}
		target = &args[i]
		break
	}
	if verb == "pushd" {
		if target == nil {
			sc.known = false // swaps the top two folders
			return
		}
		prev := "\x01"
		if sc.known {
			prev = sc.cwd
		}
		sc.stack += "\x00" + prev
	}
	if target == nil {
		if cl.pe.home != "" {
			sc.cwd, sc.known = cl.pe.home, true
		} else {
			sc.known = false
		}
		return
	}
	if !target.known && (cl.tempUse(target.word) || cl.quotedMktemp(target.word)) {
		// A throwaway folder, or nothing (cd "" stays put): whatever is
		// then written relative lands there or where the shell already is,
		// so paths go on resolving from here.
		return
	}
	if !target.known || target.val == "-" || strings.HasPrefix(target.val, "+") || target.val == "" {
		sc.known = false
		return
	}
	if cl.cdpath && !strings.HasPrefix(target.val, "/") && !strings.HasPrefix(target.val, ".") && !strings.HasPrefix(target.val, "~") {
		sc.known = false // CDPATH may send it elsewhere
		return
	}
	abs, ok := cl.resolve(*target, sc)
	if !ok {
		sc.known = false
		return
	}
	sc.cwd, sc.known = abs, true
}

// quotedMktemp reports a word that is exactly "$(mktemp …)": a new folder,
// or nothing when mktemp fails (cd "" stays put). Not when the line could
// make mktemp something else.
func (cl *classifier) quotedMktemp(w *syntax.Word) bool {
	if w == nil || len(w.Parts) != 1 || cl.scan == nil || cl.scan.poisoned || cl.scan.sets["PATH"] > 0 {
		return false
	}
	if _, ok := w.Parts[0].(*syntax.DblQuoted); !ok {
		return false
	}
	ok, _ := cl.mktempSubst(w)
	return ok
}

// baseName is the command name used for matching: the last path element,
// lower-cased (macOS file systems ignore case).
func baseName(name string) string {
	return strings.ToLower(path.Base(name))
}
