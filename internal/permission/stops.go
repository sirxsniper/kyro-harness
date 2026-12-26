package permission

import (
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/sirxsniper/kyro-harness/internal/product"

	"mvdan.cc/sh/v3/syntax"
)

// Stopping a program Kyro did not start. A stop command whose target is
// written out, a PID or a program's name, is checked against the processes
// that run (Checker.Procs) when the call is judged: a target that is
// another program's makes the call asked in every mode, Bypass too, with
// what it would stop, and refused where no one can be asked. A name that
// matches only Kyro's own processes, a PID that does not run, and a
// target Kyro cannot read ($pid, $!, $(...), a pipe from netstat) are left
// to the mode. So are services (Stop-Service, sc stop): stopping one
// changes the system.

// Proc is a process that runs, as the stop check sees it.
type Proc struct {
	PID  int
	Name string // its program's name, as the system lists it (php.exe, php)
	Cmd  string // its command line, where the system gives it ("" elsewhere)
	Own  bool   // this Kyro started it (see Checker.Procs)
}

// stopTarget is one target a stop command writes out.
type stopTarget struct {
	pid  int             // the PID it names
	all  bool            // every process it can reach (kill -1, pkill -v)
	name func(Proc) bool // the processes a name or a pattern names
}

func (t stopTarget) hits(p Proc) bool {
	switch {
	case t.all:
		return true
	case t.name != nil:
		return t.name(p)
	}
	return t.pid > 0 && p.PID == t.pid
}

func pidTarget(s string) (stopTarget, bool) {
	if !isDigits(s) {
		return stopTarget{}, false
	}
	n, err := strconv.Atoi(s)
	if err != nil || n <= 0 {
		return stopTarget{}, false
	}
	return stopTarget{pid: n}, true
}

// literalRaw reports a Windows argument written out: no variable, no
// expression, no splatting.
func literalRaw(s string) bool {
	return strings.TrimSpace(s) != "" && !strings.ContainsAny(s, "$%`(){}@")
}

// noExe is a program's name without .exe, in lower case.
func noExe(s string) string { return strings.TrimSuffix(strings.ToLower(s), ".exe") }

// imageNamed matches a program's name as taskkill /IM, tskill and
// Stop-Process -Name take it: any case, with or without .exe, * for any
// characters.
func imageNamed(pat string) stopTarget {
	pat = noExe(pat)
	return stopTarget{name: func(p Proc) bool { return globMatch(pat, noExe(p.Name)) }}
}

// exactNamed matches as killall's names: the whole name, with or without
// .exe, in any case with fold. Linux keeps 15 characters of a name.
func exactNamed(name string, fold bool) stopTarget {
	return stopTarget{name: func(p Proc) bool {
		for _, n := range []string{p.Name, strings.TrimSuffix(p.Name, ".exe")} {
			if n == name || fold && strings.EqualFold(n, name) || len(name) > 15 && len(n) == 15 && strings.HasPrefix(name, n) {
				return true
			}
		}
		return false
	}}
}

// patternNamed matches as pkill's pattern and killall -r's: an extended
// regular expression found in the program's name (all of it with exact),
// or with full in its command line. A process whose command line the
// system does not give (another user's on macOS) is not one Kyro can
// match with full. A pattern Go cannot read is looked for as plain text.
func patternNamed(pat string, exact, fold, full bool) stopTarget {
	expr := pat
	if exact {
		expr = "^(?:" + pat + ")$"
	}
	if fold {
		expr = "(?i)" + expr
	}
	re, err := regexp.Compile(expr)
	match := func(s string) bool {
		if err != nil {
			return strings.Contains(s, pat) || fold && strings.Contains(strings.ToLower(s), strings.ToLower(pat))
		}
		return re.MatchString(s)
	}
	return stopTarget{name: func(p Proc) bool {
		if full {
			return p.Cmd != "" && match(p.Cmd)
		}
		return match(p.Name) || match(strings.TrimSuffix(p.Name, ".exe"))
	}}
}

// signalWord reports kill's, pkill's and killall's signal as their first
// argument: -9, -KILL, -SIGTERM.
func signalWord(v string) bool {
	if len(v) < 2 || v[0] != '-' {
		return false
	}
	s := v[1:]
	return isDigits(s) || len(s) >= 2 && strings.Trim(s, "ABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789+") == ""
}

// killStops reads kill's targets: PIDs, -1 for every process, -PGID for a
// process group (judged by its leader), and with util-linux's kill a
// program's name. A job (%1) is the shell's own; -p only prints PIDs. In
// Git Bash (msys) kill takes the shell's own PIDs, which are not Windows'
// and name none Kyro can check, but with -f or -W, which take Windows'.
func killStops(args []arg, msys bool) []stopTarget {
	if msys && !anyWinPID(args) {
		return nil
	}
	var out []stopTarget
	opts, sig := true, false
	for i := 0; i < len(args); i++ {
		a := args[i]
		if !a.known {
			continue
		}
		v := a.val
		if opts && len(v) > 1 && v[0] == '-' {
			switch {
			case v == "--":
				opts = false
				continue
			case sig && isDigits(v[1:]):
				// after the signal, a process group or every process
			case v == "-s" || v == "-n" || v == "--signal" || v == "-q" || v == "--queue":
				i++
				sig = true
				continue
			case v == "--timeout":
				i += 2
				continue
			case strings.HasPrefix(v, "--signal=") || strings.HasPrefix(v, "--queue="):
				sig = true
				continue
			case v == "-p" || v == "--pid":
				return nil
			case winPIDWord(v) || v == "-a" || v == "--all" || v == "--verbose" || v == "-r" || v == "--require-handler":
				continue // Cygwin's -f and -W take Windows PIDs
			default:
				sig = true // -9, -KILL, -term
				continue
			}
		}
		opts = false
		switch {
		case strings.HasPrefix(v, "%"):
		case v == "-1":
			out = append(out, stopTarget{all: true})
		case strings.HasPrefix(v, "-"):
			if t, ok := pidTarget(v[1:]); ok {
				out = append(out, t)
			}
		case isDigits(v):
			if t, ok := pidTarget(v); ok {
				out = append(out, t)
			}
		default:
			out = append(out, exactNamed(v, false))
		}
	}
	return out
}

// winPIDWord reports Git Bash kill's -f (--force) or -W (--winpid), which
// take Windows' PIDs: alone, in a group (-fW) or a long name cut short
// (--forc), as its options are read.
func winPIDWord(v string) bool {
	if len(v) > 1 && v[0] == '-' && v[1] != '-' {
		return strings.Trim(v[1:], "fW") == ""
	}
	return len(v) >= 3 && strings.HasPrefix(v, "--") && (strings.HasPrefix("--force", v) || strings.HasPrefix("--winpid", v))
}

func anyWinPID(args []arg) bool {
	for _, a := range args {
		if a.known && winPIDWord(a.val) {
			return true
		}
	}
	return false
}

// pkillStops reads pkill's: its pattern; with none, the processes its
// user or group options pick, taken as every process; with -v every
// process the pattern does not name. A parent's children (-P), a process
// group (-g) or a session (-s) are judged by the PID that leads them, with
// a pattern or without: written out, as their leader is Kyro's own or not;
// 0, pkill's own, or not written out ($$, a variable), as Kyro's own. A
// PID file names nothing written out.
func pkillStops(args []arg) []stopTarget {
	var pattern *arg
	var leaders []arg
	exact, fold, full, inverse, users, unknown := false, false, false, false, false, false
	for i := 0; i < len(args); i++ {
		a := args[i]
		if !a.known {
			if pattern == nil {
				unknown = true
			}
			continue
		}
		v := a.val
		long, val, eq := strings.Cut(v, "=")
		value := func() arg {
			if eq {
				return arg{val: val, known: true}
			}
			if i+1 < len(args) {
				i++
				return args[i]
			}
			return arg{val: "", known: true}
		}
		switch {
		case v == "--":
			if i+1 < len(args) && pattern == nil {
				pattern = &args[i+1]
			}
			i = len(args)
		case i == 0 && signalWord(v):
		case strings.HasPrefix(v, "--"):
			switch long {
			case "--full":
				full = true
			case "--exact":
				exact = true
			case "--ignore-case":
				fold = true
			case "--inverse":
				inverse = true
			case "--pidfile":
				return nil
			case "--parent", "--pgroup", "--session":
				leaders = append(leaders, value())
			case "--group", "--euid", "--uid":
				users = true
				value()
			case "--terminal", "--signal", "--delimiter", "--runstates", "--queue", "--ns", "--nslist", "--cgroup", "--env":
				value()
			}
		case len(v) > 1 && v[0] == '-':
			for j := 1; j < len(v); j++ {
				c := v[j]
				switch c {
				case 'f':
					full = true
				case 'x':
					exact = true
				case 'i':
					fold = true
				case 'v':
					inverse = true
				case 'F':
					return nil
				case 'g', 'G', 'P', 's', 't', 'u', 'U', 'd', 'r', 'q':
					var w arg
					if j < len(v)-1 {
						w = arg{val: v[j+1:], known: true}
					} else if i+1 < len(args) {
						i++
						w = args[i]
					}
					switch c {
					case 'P', 'g', 's':
						leaders = append(leaders, w)
					case 'G', 'u', 'U':
						users = true
					}
					j = len(v)
				}
			}
		default:
			if pattern == nil {
				pattern = &args[i]
			}
		}
	}
	if len(leaders) > 0 {
		var out []stopTarget
		for _, l := range leaders {
			if !l.known {
				return nil // $$, a variable: the line's own, or what Kyro cannot read
			}
			for _, p := range strings.Split(l.val, ",") {
				if t, ok := pidTarget(p); ok {
					out = append(out, t)
				}
			}
		}
		return out
	}
	switch {
	case pattern != nil && !pattern.known, unknown && pattern == nil:
		return nil
	case pattern != nil && inverse:
		return []stopTarget{{all: true}}
	case pattern != nil:
		return []stopTarget{patternNamed(pattern.val, exact, fold, full)}
	case users:
		return []stopTarget{{all: true}}
	}
	return nil
}

// killallStops reads killall's names (Linux's psmisc and macOS's): each
// name whole, or with -r (macOS: -m) as a pattern; with no name, the
// processes its options pick (-u), taken as every process. -l lists
// signals, and macOS's -s and -d only show what would be stopped.
func killallStops(args []arg) []stopTarget {
	var names []string
	regex, fold, picked := false, false, false
	for i := 0; i < len(args); i++ {
		a := args[i]
		if !a.known {
			continue
		}
		v := a.val
		long, _, eq := strings.Cut(v, "=")
		switch {
		case v == "--":
			for _, b := range args[i+1:] {
				if b.known {
					names = append(names, b.val)
				}
			}
			i = len(args)
		case i == 0 && signalWord(v):
		case strings.HasPrefix(v, "--"):
			switch long {
			case "--regexp":
				regex = true
			case "--ignore-case":
				fold = true
			case "--list", "--version":
				return nil
			case "--user":
				picked = true
				if !eq {
					i++
				}
			case "--signal", "--younger-than", "--older-than", "--ns", "--context":
				if !eq {
					i++
				}
			}
		case len(v) > 1 && v[0] == '-':
			for j := 1; j < len(v); j++ {
				c := v[j]
				switch {
				case c == 'r' || c == 'm':
					regex = true
				case c == 'I':
					fold = true
				case c == 'l' || c == 'V' || c == 'd' || c == 's' && hostOS == "darwin":
					return nil
				case c == 'u' || c == 'c' || c == 't' || c == 's' || c == 'y' || c == 'o' || c == 'n' || c == 'Z':
					picked = picked || c == 'u' || c == 'c' || c == 't'
					if j == len(v)-1 {
						i++
					}
					j = len(v)
				}
			}
		default:
			names = append(names, v)
		}
	}
	var out []stopTarget
	for _, n := range names {
		if regex {
			out = append(out, patternNamed(n, false, fold, false))
		} else {
			out = append(out, exactNamed(n, fold))
		}
	}
	if len(names) == 0 && picked {
		out = append(out, stopTarget{all: true})
	}
	return out
}

// winStops reads the targets of Windows' stop commands: taskkill's /PID,
// /IM and /FI "IMAGENAME eq" or "PID eq", tskill's, and Stop-Process's.
// Services, the computer and the sign-in are not processes Kyro checks.
func (cl *classifier) winStops(base string, raws []string, cx *cmdCtx) []stopTarget {
	switch base {
	case "taskkill":
		return taskkillStops(raws)
	case "tskill":
		for _, r := range raws {
			lr := strings.ToLower(r)
			switch {
			case strings.HasPrefix(lr, "/server:"):
				if !localHost(r[len("/server:"):]) {
					return nil // another computer's
				}
			case strings.HasPrefix(r, "/"):
			case !literalRaw(r):
				return nil
			default:
				if t, ok := pidTarget(r); ok {
					return []stopTarget{t}
				}
				return []stopTarget{imageNamed(r)}
			}
		}
	case "stop-process", "spps":
		return cl.psStops(raws, cx)
	}
	return nil
}

// localHost reports a computer name that is this one.
func localHost(name string) bool {
	switch strings.ToLower(strings.Trim(name, `\`)) {
	case "", ".", "localhost", "127.0.0.1", "::1":
		return true
	}
	return false
}

var reTaskFilter = regexp.MustCompile(`(?i)^\s*(\S+)\s+(eq|ne|gt|lt|ge|le)\s+(.*?)\s*$`)

// taskkillStops reads taskkill's targets: the processes /PID and /IM name,
// or every process without them, as far as each /FI filter lets through:
// PID compared to a number, IMAGENAME equal to a name or not. A filter on
// what the list does not show (USERNAME, SESSION, WINDOWTITLE...) may let
// any process through, and one Kyro cannot read ($pid, %USERNAME%) leaves
// the stop to the mode.
func taskkillStops(raws []string) []stopTarget {
	var picks []stopTarget
	var conds []func(Proc) bool
	unread, filtered := false, false
	for i := 0; i < len(raws); i++ {
		key := strings.ToLower(raws[i])
		val, hasVal := "", false
		if len(key) > 1 && (key[0] == '/' || key[0] == '-') {
			if k, v, ok := strings.Cut(raws[i], ":"); ok {
				key, val, hasVal = strings.ToLower(k), v, true
			}
		}
		next := func() string {
			if hasVal {
				return val
			}
			if i+1 < len(raws) {
				i++
				return raws[i]
			}
			return ""
		}
		switch strings.TrimLeft(key, "/-") {
		case "pid":
			if v := next(); !literalRaw(v) {
				unread = true
			} else if t, ok := pidTarget(v); ok {
				picks = append(picks, t)
			}
		case "im":
			if v := next(); !literalRaw(v) {
				unread = true
			} else {
				picks = append(picks, imageNamed(v))
			}
		case "fi":
			filtered = true
			m := reTaskFilter.FindStringSubmatch(next())
			if m == nil {
				continue
			}
			if !literalRaw(m[3]) {
				return nil
			}
			if c := taskFilter(strings.ToLower(m[1]), strings.ToLower(m[2]), m[3]); c != nil {
				conds = append(conds, c)
			}
		case "s":
			if !localHost(next()) {
				return nil // another computer's
			}
		case "u", "p":
			next()
		}
	}
	switch {
	case len(picks) == 0 && (unread || !filtered):
		return nil
	case len(conds) == 0 && len(picks) > 0:
		return picks
	}
	return []stopTarget{{name: func(p Proc) bool {
		if len(picks) > 0 && !hitsAny(picks, p) {
			return false
		}
		for _, c := range conds {
			if !c(p) {
				return false
			}
		}
		return true
	}}}
}

// taskFilter is what one taskkill /FI filter lets through: nil for a field
// the process list does not show, which may let any process through.
func taskFilter(field, op, val string) func(Proc) bool {
	switch field {
	case "pid":
		n, err := strconv.Atoi(val)
		if err != nil {
			return nil
		}
		return func(p Proc) bool {
			switch op {
			case "eq":
				return p.PID == n
			case "ne":
				return p.PID != n
			case "gt":
				return p.PID > n
			case "lt":
				return p.PID < n
			case "ge":
				return p.PID >= n
			}
			return p.PID <= n
		}
	case "imagename":
		named := imageNamed(val)
		switch op {
		case "eq":
			return named.name
		case "ne":
			return func(p Proc) bool { return !named.name(p) }
		}
	}
	return nil
}

// psStops reads Stop-Process's targets (and its aliases spps and kill):
// -Id and its place, -Name, or what Get-Process pipes to it with names or
// IDs written out. -WhatIf (but -WhatIf:$false) stops nothing.
func (cl *classifier) psStops(raws []string, cx *cmdCtx) []stopTarget {
	if whatIf(raws) {
		return nil
	}
	raws = slices.Clone(raws)
	for i, r := range raws {
		raws[i] = psList(r)
	}
	pos, named, _ := psArgs(raws, "id", "name", "processname", "inputobject")
	ids, names := append(named["id"], pos...), append(named["name"], named["processname"]...)
	if len(ids)+len(names)+len(named["inputobject"]) == 0 && cx.piped && cx.st != nil {
		return cl.procPipe[cx.st]
	}
	var out []stopTarget
	for _, v := range append(named["inputobject"], ids...) {
		if in, ok := strings.CutPrefix(v, "("); ok && strings.HasSuffix(in, ")") {
			out = append(out, cl.procsOfText(in[:len(in)-1], cx.sc)...) // (Get-Process -Id 812)
		}
	}
	return append(out, processTargets(ids, names)...)
}

// procsOfText is what processes a PowerShell expression written in the
// line gives, as procsOut reads it: (Get-Process -Id 812).
func (cl *classifier) procsOfText(src string, sc *scope) []stopTarget {
	f, err := parseShell(src)
	if err != nil || len(f.Stmts) != 1 {
		return nil
	}
	saved := cl.src
	cl.src = src
	defer func() { cl.src = saved }()
	ts, _ := cl.procsOut(f.Stmts[0], sc)
	return ts
}

// whatIf reports a PowerShell -WhatIf, which only shows what would be
// done: alone or :$true, not :$false.
func whatIf(raws []string) bool {
	for _, r := range raws {
		if !psParam(r, "whatif") {
			continue
		}
		_, v, ok := strings.Cut(r, ":")
		if !ok || strings.EqualFold(strings.TrimSpace(v), "$true") {
			return true
		}
	}
	return false
}

// psList is what a list written out in @( ) or ( ) holds (@(812, 4100)),
// for PowerShell reads it as the list.
func psList(r string) string {
	in, ok := strings.CutPrefix(r, "@(")
	if !ok {
		in, ok = strings.CutPrefix(r, "(")
	}
	in, closed := strings.CutSuffix(in, ")")
	if !ok || !closed || !literalRaw(in) {
		return r
	}
	for _, w := range strings.Split(in, ",") {
		if strings.ContainsAny(strings.TrimSpace(w), " \t") {
			return r // an expression, not a list
		}
	}
	return in
}

// psPID reads a PID as PowerShell reads a number: 812, 0x32C, 812.0.
func psPID(v string) (stopTarget, bool) {
	v = strings.TrimSpace(v)
	base := 10
	if len(v) > 2 && v[0] == '0' && strings.IndexByte("xXbB", v[1]) >= 0 {
		base = 0
	}
	if n, err := strconv.ParseInt(v, base, 32); err == nil && n > 0 {
		return stopTarget{pid: int(n)}, true
	}
	if f, err := strconv.ParseFloat(v, 64); err == nil && f > 0 && f <= math.MaxInt32 && f == math.Trunc(f) {
		return stopTarget{pid: int(f)}, true
	}
	return stopTarget{}, false
}

// processTargets are the processes IDs and names written out name.
func processTargets(ids, names []string) []stopTarget {
	var out []stopTarget
	for _, v := range ids {
		if t, ok := psPID(v); ok && literalRaw(v) {
			out = append(out, t)
		} else if literalRaw(v) && !isDigitsOrDot(v) {
			out = append(out, imageNamed(v))
		}
	}
	for _, v := range names {
		if literalRaw(v) {
			out = append(out, imageNamed(v))
		}
	}
	return out
}

// passThrough are PowerShell's commands that pass on what they get through
// a pipe, or some of it.
var passThrough = set("where-object", "where", "?", "select-object", "select", "sort-object", "sort")

// procsOut is what processes st writes to a pipe when the line names them
// written out: Get-Process (gps; ps in PowerShell) with names or IDs, or
// with none every process, and what a filter after it passes on. A filter
// (Where-Object) on an Id or name written out passes on those; every
// process through any other filter is what Kyro cannot read.
func (cl *classifier) procsOut(st *syntax.Stmt, sc *scope) ([]stopTarget, bool) {
	if st == nil || st.Negated || st.Background {
		return nil, false
	}
	switch x := st.Cmd.(type) {
	case *syntax.BinaryCmd:
		if x.Op != syntax.Pipe {
			return nil, false
		}
		in, ok := cl.procsOut(x.X, sc)
		ce, call := x.Y.Cmd.(*syntax.CallExpr)
		if !ok || !call || len(ce.Args) == 0 || !passThrough[strings.ToLower(ce.Args[0].Lit())] {
			return nil, false
		}
		every := len(in) == 1 && in[0].all
		if w, ok := cl.whereNamed(ce); ok {
			if every {
				return []stopTarget{w}, true
			}
			return []stopTarget{{name: func(p Proc) bool { return w.hits(p) && hitsAny(in, p) }}}, true
		}
		return in, !every
	case *syntax.CallExpr:
		if len(x.Args) == 0 {
			return nil, false
		}
		name := strings.ToLower(x.Args[0].Lit())
		var raws []string
		for _, w := range x.Args[1:] {
			raws = append(raws, cl.rawWord(arg{word: w}))
		}
		switch name {
		case "get-ciminstance", "gcim", "get-wmiobject", "gwmi":
			pos, named, _ := psArgs(raws, wmiArgs...)
			return wmiProcs(named, pos)
		}
		if name != "get-process" && name != "gps" && !(name == "ps" && cl.ps) {
			return nil, false
		}
		pos, named, _ := psArgs(raws, "name", "id", "processname", "computername", "inputobject", "module", "fileversioninfo", "includeusername")
		if len(named["computername"]) > 0 || len(named["inputobject"]) > 0 {
			return nil, false
		}
		names := append(append(pos, named["name"]...), named["processname"]...)
		for _, v := range append(names, named["id"]...) {
			if !literalRaw(v) {
				return nil, false
			}
		}
		if len(names)+len(named["id"]) == 0 {
			return []stopTarget{{all: true}}, true
		}
		ts := processTargets(named["id"], names)
		return ts, len(ts) > 0
	}
	return nil, false
}

var (
	reWhereNamed = regexp.MustCompile(`(?i)^\{?\s*(?:\$_\.|\$psitem\.)?(id|name|processname)\s+-[ic]?(eq|like)\s+\\?['"]?([^'"\s{}\\]+)\\?['"]?\s*\}?$`)
	reWhereWords = regexp.MustCompile(`(?i)-(property|value)\s+`)
)

// whereNamed is the process a Where-Object (where, ?) after Get-Process
// lets through when it compares its Id or name to one written out:
// Where-Object Id -eq 812, { $_.Name -like 'php*' }.
func (cl *classifier) whereNamed(ce *syntax.CallExpr) (stopTarget, bool) {
	if n := strings.ToLower(ce.Args[0].Lit()); n != "where-object" && n != "where" && n != "?" {
		return stopTarget{}, false
	}
	var raws []string
	for _, w := range ce.Args[1:] {
		raws = append(raws, cl.rawWord(arg{word: w}))
	}
	m := reWhereNamed.FindStringSubmatch(reWhereWords.ReplaceAllString(strings.Join(raws, " "), ""))
	if m == nil || !literalRaw(m[3]) {
		return stopTarget{}, false
	}
	if strings.EqualFold(m[1], "id") {
		return psPID(m[3])
	}
	return imageNamed(m[3]), true
}

func hitsAny(ts []stopTarget, p Proc) bool {
	return slices.ContainsFunc(ts, func(t stopTarget) bool { return t.hits(p) })
}

var (
	reWmicName = regexp.MustCompile(`(?i)\bname\s*=\s*\\?['"]?([^'"\s)\\]+)`)
	reWmicLike = regexp.MustCompile(`(?i)\bname\s+like\s+\\?['"]([^'"\\]+)\\?['"]`)
	reWmicPID  = regexp.MustCompile(`(?i)\b(?:processid|handle)\s*=\s*['"]?(\d+)`)
)

// wmicStops reads the processes wmic process ... delete (or call
// terminate) names in its where clause: by name, a name like a pattern, or
// ID. On another computer (/node) none is checked.
func wmicStops(raws []string) []stopTarget {
	alias := ""
	for i, r := range raws {
		lr := strings.ToLower(r)
		if strings.HasPrefix(lr, "/node:") && !localHost(strings.Trim(r[len("/node:"):], `"'`)) {
			return nil
		}
		if !strings.HasPrefix(r, "/") && alias == "" {
			alias = lr
			if lr == "path" && i+1 < len(raws) && strings.EqualFold(raws[i+1], "win32_process") {
				alias = "process" // the class the alias stands for
			}
		}
	}
	line := strings.ToLower(strings.Join(raws, " "))
	if alias != "process" || !strings.Contains(" "+line+" ", " delete ") && !strings.Contains(line, "call terminate") {
		return nil
	}
	return wmiWhere(line)
}

// wmiWhere is what processes a WMI where clause (wmic's, a WQL query, a
// -Filter) names: by name, a name like a pattern, or ID; with no where
// clause, every process. nil when it names none Kyro can read.
func wmiWhere(line string) []stopTarget {
	line = strings.ToLower(line)
	if strings.ContainsAny(line, "$`") {
		return nil
	}
	if !strings.Contains(" "+line, " where ") && !strings.HasPrefix(line, "where ") {
		return []stopTarget{{all: true}}
	}
	var out []stopTarget
	for _, m := range reWmicLike.FindAllStringSubmatch(line, -1) {
		out = append(out, imageNamed(strings.NewReplacer("%", "*", "_", "*").Replace(m[1])))
	}
	if len(out) == 0 {
		for _, m := range reWmicName.FindAllStringSubmatch(line, -1) {
			if literalRaw(m[1]) {
				out = append(out, imageNamed(m[1]))
			}
		}
	}
	for _, m := range reWmicPID.FindAllStringSubmatch(line, -1) {
		if t, ok := pidTarget(m[1]); ok {
			out = append(out, t)
		}
	}
	return out
}

// wmiProcs is what processes a CIM or WMI query names, as Get-CimInstance
// and Get-WmiObject (and the -Query of the commands that act on what they
// find) take it: Win32_Process's, with a -Filter or a WQL query's where
// clause, or every one without. ok is false for another class, another
// computer or a filter Kyro cannot read.
func wmiProcs(named map[string][]string, pos []string) ([]stopTarget, bool) {
	for _, h := range append(named["computername"], named["cimsession"]...) {
		if !localHost(h) {
			return nil, false
		}
	}
	text := strings.Join(named["query"], ", ")
	if text == "" {
		class := append(append(named["classname"], named["class"]...), pos...)
		if len(class) == 0 || !strings.EqualFold(class[0], "win32_process") {
			return nil, false
		}
		if f := strings.Join(named["filter"], ", "); f != "" {
			text = "where " + f
		}
	} else if !strings.Contains(strings.ToLower(text), "win32_process") {
		return nil, false
	}
	ts := wmiWhere(text)
	return ts, len(ts) > 0
}

// wmiArgs are the parameters of the CIM and WMI commands that take a value.
var wmiArgs = []string{"classname", "class", "filter", "query", "namespace", "computername", "cimsession", "property",
	"methodname", "name", "arguments", "argumentlist", "inputobject", "path", "resourceuri", "querydialect",
	"operationtimeoutsec", "credential", "authentication", "impersonation", "locale", "throttlelimit"}

// wmiStop judges the CIM and WMI commands that end a process: the
// Terminate method (Invoke-CimMethod, Invoke-WmiMethod) or the removal of
// a Win32_Process instance (Remove-CimInstance, Remove-WmiObject), of the
// processes its query or path names or a Get-CimInstance before it pipes.
// Win32_Process's Create runs a command line Kyro does not read. ok is
// false for another method, which is left as before.
func (cl *classifier) wmiStop(base string, raws []string, cx *cmdCtx) (result, bool) {
	pos, named, _ := psArgs(raws, wmiArgs...)
	method := ""
	if base == "invoke-cimmethod" || base == "icim" || base == "invoke-wmimethod" || base == "iwmi" {
		for _, v := range append(append(named["methodname"], named["name"]...), pos...) {
			if lv := strings.ToLower(v); lv == "terminate" || lv == "create" {
				method = lv
			}
		}
		switch method {
		case "create":
			if line, ok := cimCreate(raws); ok {
				cl.programLine(line, cx) // the process it starts runs this command line
			}
			return result{cat: CatUnclear}, true
		case "":
			return result{}, false
		}
	}
	text := strings.ToLower(strings.Join(append(append(named["query"], named["path"]...), named["classname"]...), " ") + " " + strings.Join(named["class"], " "))
	piped := cx.piped && cx.st != nil && cl.procPipe[cx.st] != nil
	if method == "" && !piped && !strings.Contains(text, "win32_process") && !strings.Contains(strings.ToLower(cx.src), "win32_process") {
		return result{cat: CatSystem}, true // removes another kind of instance
	}
	r := result{cat: CatStop}
	switch {
	case len(named["query"]) > 0:
		r.stops, _ = wmiProcs(named, nil)
	case len(named["path"]) > 0:
		r.stops = wmiWhere("where " + strings.Join(named["path"], " "))
	case len(named["classname"])+len(named["class"]) > 0:
		r.stops, _ = wmiProcs(named, nil)
	case piped:
		r.stops = cl.procPipe[cx.st]
	}
	return r, true
}

// judgeOthers settles what a line's findings stop and do that only the
// user can allow: a stop whose target written out is another program's
// process (Procs), a run as another user or with more rights, a change to
// a user account and keys pressed or clicks on the desktop are asked about
// in every mode, with what they would do, and refused where no one can be
// asked.
func (c *Checker) judgeOthers(fs []Finding) {
	var table []Proc
	looked := false
	for i := range fs {
		f := &fs[i]
		if f.Category == CatDisaster || f.Category == CatKyroDelete {
			continue
		}
		if o, ok := pickOnly(f.only); ok && isUserOnly(f.Category) {
			f.Category, f.Reason, f.ask, f.noOne = o.cat, reasonFor(o.cat), o.ask, o.refusal
		}
		if len(f.stops) == 0 || c.Procs == nil || c.remote {
			continue
		}
		if !looked {
			looked = true
			if t, err := c.Procs(); err == nil {
				table = t
			}
		}
		others := otherProcs(f.stops, table)
		if len(others) == 0 {
			continue
		}
		f.kinds = f.kinds.add(CatStop)
		// What it stops is the question, also of a stop run as another
		// user (gsudo taskkill): it says what to leave alone.
		if rank(f.Category) < rank(CatOtherStop) || isUserOnly(f.Category) {
			f.Category, f.Reason, f.ask, f.noOne = CatOtherStop, reasonOtherStop, stopAsk(others), stopRefusal(others)
		}
	}
}

// otherProcs are the processes ts name that Kyro did not start.
func otherProcs(ts []stopTarget, table []Proc) []Proc {
	var out []Proc
	seen := map[int]bool{}
	for _, t := range ts {
		for _, p := range table {
			if !p.Own && !seen[p.PID] && t.hits(p) {
				seen[p.PID] = true
				out = append(out, p)
			}
		}
	}
	return out
}

// procList names processes: "ssh.exe (PID 812)", at most four, then how
// many more.
func procList(ps []Proc) string {
	var parts []string
	for i, p := range ps {
		if i == 4 {
			parts = append(parts, fmt.Sprintf("%d more", len(ps)-4))
			break
		}
		name := p.Name
		if name == "" {
			name = "a program"
		}
		parts = append(parts, fmt.Sprintf("%s (PID %d)", name, p.PID))
	}
	if len(parts) == 1 {
		return parts[0]
	}
	return strings.Join(parts[:len(parts)-1], ", ") + " and " + parts[len(parts)-1]
}

// stopAsk is the question for a stop of processes Kyro did not start.
// Kyro Desktop's card says why it asks on the line above it ("stops a
// program Kyro did not start"), so its line names what would stop.
func stopAsk(ps []Proc) string {
	if !product.Terminal() {
		who := "which another program started"
		if len(ps) > 1 {
			who = "which other programs started"
		}
		return fmt.Sprintf("It would stop: %s, %s.", strings.ReplaceAll(procList(ps), "(PID ", "(pid "), who)
	}
	if len(ps) == 1 {
		return fmt.Sprintf("Stop %s, which Kyro did not start? It belongs to another program.", procList(ps))
	}
	return fmt.Sprintf("Stop %s, which Kyro did not start? They belong to other programs.", procList(ps))
}

// stopRefusal is what the model is told of that stop where no one can be
// asked.
func stopRefusal(ps []Proc) string {
	if len(ps) == 1 {
		return fmt.Sprintf("Not run: %s was not started by Kyro: leave it running. A port it holds is taken: use another port.", procList(ps))
	}
	return fmt.Sprintf("Not run: %s were not started by Kyro: leave them running. A port they hold is taken: use another port.", procList(ps))
}

// onceProcs is list, called at most once.
func onceProcs(list func() ([]Proc, error)) func() ([]Proc, error) {
	var (
		once sync.Once
		ps   []Proc
		err  error
	)
	return func() ([]Proc, error) {
		once.Do(func() { ps, err = list() })
		return ps, err
	}
}

var (
	reKillCall   = regexp.MustCompile(`(?i)\.\s*(kill|terminate)\s*\(`)
	reProcByID   = regexp.MustCompile(`(?i)\bgetprocessbyid\s*\(\s*\\?['"]?(\w+)`)
	reProcByName = regexp.MustCompile(`(?i)\bgetprocessesbyname\s*\(\s*\\?['"]([^'"\\]+)`)
	reGetProcess = regexp.MustCompile(`(?i)(?:^|[\s;|({])(get-process|gps|get-wmiobject|gwmi|get-ciminstance|gcim)\b([^|;(){}\n]*)`)
)

// killedProcs are what a PowerShell script that calls .Kill() or
// .Terminate() stops: the processes it names written out, by
// GetProcessById, GetProcessesByName, Get-Process or a Win32_Process
// query. One named another way is what Kyro cannot read.
func killedProcs(src string) []stopTarget {
	var out []stopTarget
	for _, m := range reProcByID.FindAllStringSubmatch(src, -1) {
		if t, ok := psPID(m[1]); ok {
			out = append(out, t)
		}
	}
	for _, m := range reProcByName.FindAllStringSubmatch(src, -1) {
		if literalRaw(m[1]) {
			out = append(out, imageNamed(m[1]))
		}
	}
	for _, m := range reGetProcess.FindAllStringSubmatch(src, -1) {
		fields := psFields(strings.ReplaceAll(m[2], `\"`, `"`))
		if n := strings.ToLower(m[1]); n != "get-process" && n != "gps" {
			pos, named, _ := psArgs(fields, wmiArgs...)
			ts, _ := wmiProcs(named, pos)
			out = append(out, ts...)
			continue
		}
		pos, named, _ := psArgs(fields, "name", "id", "processname", "computername", "module")
		if len(named["computername"]) == 0 && literalWords(append(append(pos, named["name"]...), named["id"]...)) {
			out = append(out, processTargets(named["id"], append(append(pos, named["name"]...), named["processname"]...))...)
		}
	}
	return out
}
