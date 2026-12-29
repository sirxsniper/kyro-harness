package permission

import (
	"errors"
	"maps"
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
	kinds    kindSet  // every risky kind met on the way, the stricter ones and the rest (Verdict.Flags)
	cwd      string   // the folder it runs in ("" when not known)
	// words are the command as it runs, its words expanded: rules match
	// these as well as the text, so "docker" run and /usr/bin/docker run
	// are docker run. The first is the line as run, then the real command
	// (after sudo, env...), then forms with the program's base name and
	// without the options before its subcommand, for deny and ask rules.
	words      []string
	unknownCmd bool // the command word cannot be read: no allow rule covers it
	hdoc       bool // it reads a heredoc, whose body is not in Detail
	projWrite  bool // it writes a file in the project (a redirection, cp, sed -i, git stash...)
	otherWrite bool // one of those is not a plan file (see planFile)
	// stops are the targets it stops that it writes out (see stopTarget),
	// and only what it does that only the user can allow (a run as another
	// user, a change to an account, keys pressed on the desktop):
	// Checker.judgeOthers settles them. ask and noOne are then the
	// question put to the user and what the model is told where no one can
	// be asked.
	stops      []stopTarget
	only       []userOnly
	ask, noOne string
	// skills are the writes into skill folders that made it a change to
	// Kyro's own files (see skillWrite); ownKyro is set when one of Kyro's
	// own files did too, or nothing else made it one (kyro update).
	skills  []skillHit
	ownKyro bool
}

// Classify parses a shell line and judges every simple command in it,
// including those inside pipelines, lists, subshells, command and process
// substitutions, compound commands, functions and `bash -c` strings. A line
// that cannot be parsed yields a single unclear finding.
func Classify(command string, root, home string) []Finding {
	return classifyWith(command, newPathEnv(root, home, ""))
}

const maxDepth = 8

// A line is walked in at most maxSteps steps, maxNest of them nested in
// one another, and parsed only up to maxSource bytes; past any of these it
// is judged unclear (see enter). A line can hold its own input as its
// script, functions and aliases that call each other, shells inside
// shells and loops inside loops: none may exhaust the stack, which Go
// cannot recover from, or keep Kyro busy.
const (
	maxSteps  = 20000
	maxNest   = 1000
	maxSource = 64 << 10
)

var (
	errNotLiteral = errors.New("not a literal")
	errTooDeep    = errors.New("too deep to judge")
)

// parseShell parses src as bash, refusing a source too long to parse
// safely (see maxSource): the parser nests as deep as the brackets do.
func parseShell(src string) (*syntax.File, error) {
	if len(src) > maxSource {
		return nil, errTooDeep
	}
	return syntax.NewParser(syntax.Variant(syntax.LangBash)).Parse(strings.NewReader(src), "")
}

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
	// literals are the values this source gives each variable, as
	// written (see heldWords).
	literals map[string][]heldValue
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
	// links are the links the line makes whose place is known: link ->
	// target.
	links map[string]string
	// copies are the copies the line makes that keep links (see
	// keepLinks): each destination and the real paths it mirrors, "" for
	// one that may hold a link to anywhere.
	copies map[string][]string
	// archived are what the archives the line makes hold (see tar).
	archived []archived
	// distrust is set when the line makes a link anywhere: it is judged a
	// second time from the start, trusting no path checked now to stay
	// where it is.
	distrust bool
	cdpath   bool                  // CDPATH is set: cd to a plain name may go elsewhere
	slashed  bool                  // judging a line again with / for \ (see parse)
	ps       bool                  // judging a PowerShell or cmd script
	cmd      bool                  // that script is cmd's (cmd /c): start is cmd's own, not Start-Process
	funcs    map[string]funcDef    // functions the line defines
	aliases  map[string]string     // aliases the line defines, and the text each stands for
	top      map[*syntax.Stmt]bool // the outer line's own statements
	calling  map[string]bool       // functions being judged at a call, against recursion
	// configHits counts writes to Kyro's or git's settings (see configFile),
	// so the finding can say so.
	configHits int
	// projWrites counts writes Kyro can see to paths in the project (see
	// writeCat), so the finding can say it changes the project.
	projWrites writeCount
	// planWrite says how the writes judged now count toward the plan files
	// (see countProjWrite): planDir while mkdir makes its folders,
	// planNever while a copy that may keep links writes its destinations.
	planWrite int
	// inherit names the throwaway variables a sh, bash or dash the outer
	// line runs itself is given by its own prefix (see directShell), while
	// its string is handed to parse.
	inherit map[string]bool
	// startup is set while a shell string is handed to parse whose shell
	// first runs start-up code the line names (see startupCode): that code
	// may redefine mktemp or set any variable, so the string's own
	// throwaway variables are not trusted.
	startup bool
	// unseenIn is above zero while the commands judged may get standard
	// input the line does not show them: a redirection or pipe on the
	// compound command, function call or shell around them, or exec with
	// only redirections earlier in the line (which lasts to its end).
	unseenIn int
	// steps and nest count the walk's steps, and those not yet left (see
	// enter).
	steps, nest int
	// launching is set while the words of a program Kyro has no model for
	// are judged as a command (see launched).
	launching bool
	// procPipe is what processes a statement reads from a pipe, when the
	// line names them written out (Get-Process php | Stop-Process).
	procPipe map[*syntax.Stmt][]stopTarget
	// groups are the ( ) and { } groups of a PowerShell or cmd script
	// judged in pieces, by the word that stands in each one's place (see
	// psPieces): its raw word is the group.
	groups map[string]string
	// skillHits are the writes into skill folders met since the last
	// change to Kyro's own files was added, and ownHits the writes to its
	// other files (see classifier.add).
	skillHits []skillHit
	ownHits   int
	// moving is set while what a move takes away is judged (moved out of
	// a skill folder it is gone from there, as a delete is, not written),
	// or a write that leaves the files as they are (git fetch): neither
	// puts anything in a skill folder.
	moving bool
	// inAside is set while aside walks, whose steps asideSteps counts.
	inAside    bool
	asideSteps int
	// scripts are the script files read for what they stop (see
	// scriptOthers), by real path, true while one is judged.
	scripts map[string]bool
}

// enter counts a step of the walk until leave: a statement, a command, a
// source parsed or a script run. Past maxSteps steps, or maxNest nested,
// it stops the walk, and classifyWith judges the line unclear.
func (cl *classifier) enter() {
	cl.nest++
	cl.spend(1)
	if cl.nest > maxNest {
		panic(errTooDeep)
	}
}

// spend counts n steps of work, one for each word a command judges again
// (see launched), as enter does.
func (cl *classifier) spend(n int) {
	if cl.steps += n; cl.steps > maxSteps {
		panic(errTooDeep)
	}
}

func (cl *classifier) leave() { cl.nest-- }

// aside walks what fn walks for what it stops and what only the user can
// allow (see userOnly): the rest it finds, and the state it changes, are
// taken back. Its steps are counted apart from the line's, all asides of a
// line together: past maxSteps one ends with what it found so far, and the
// line's own walk goes on as before.
func (cl *classifier) aside(fn func()) (stops []stopTarget, only []userOnly) {
	restore, n := cl.saveState(), len(cl.out)
	outer, steps := !cl.inAside, cl.steps
	if outer {
		cl.inAside, cl.steps = true, cl.asideSteps
	}
	defer func() {
		if outer {
			if e := recover(); e != nil && e != errTooDeep {
				panic(e)
			}
		}
		for _, f := range cl.out[n:] {
			stops, only = append(stops, f.stops...), append(only, f.only...)
		}
		restore()
		if outer {
			cl.inAside, cl.asideSteps, cl.steps = false, cl.steps, steps
		}
	}()
	fn()
	return stops, only
}

// saveState returns what puts back the state judging a command may change
// for the rest of the line: its findings and the counts kept with them,
// the variables it sets, the links it makes, the files it downloads and
// the functions and aliases it defines. The steps it took stay counted.
func (cl *classifier) saveState() func() {
	saved := *cl
	changed, links, copies, downloads := maps.Clone(cl.changed), maps.Clone(cl.links), maps.Clone(cl.copies), maps.Clone(cl.downloads)
	funcs, aliases := maps.Clone(cl.funcs), maps.Clone(cl.aliases)
	kyroRead := cl.pe.kyroRead
	return func() {
		steps := cl.steps
		*cl = saved
		cl.changed, cl.links, cl.copies, cl.downloads, cl.funcs, cl.aliases = changed, links, copies, downloads, funcs, aliases
		cl.steps = steps
		cl.pe.kyroRead = kyroRead // a trial taken back read nothing
	}
}

// funcDef is a function the line defines: its body runs, in the shell that
// calls it, wherever its name is called.
type funcDef struct {
	src  string
	body *syntax.Stmt
	pos  int // where it is defined
	// top: defined by a plain statement of the outer line itself, which
	// always runs in this shell (not piped or in the background, which
	// define it in a subshell)
	top bool
}

// callFunc judges a call of a function the line defines: its body runs
// here, in this folder, and a cd in it moves this shell. A function defined
// by a statement of the line before the call is the one that runs; one
// defined elsewhere (in a branch, later) may or may not be, so a folder it
// changes to is not known after it.
func (cl *classifier) callFunc(name string, st *syntax.Stmt, sc *scope, piped bool) {
	def, ok := cl.funcs[name]
	if !ok || cl.calling[name] {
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

// funcRuns reports a function the line defines by a statement of its own
// before st, which bash runs in place of any program of that name; not
// when the line also unsets or sets that name (unset -f srun, or unset
// srun with no such variable, removes the function).
func (cl *classifier) funcRuns(name string, st *syntax.Stmt) bool {
	def, ok := cl.funcs[name]
	return ok && def.src == cl.src && def.top && def.pos < int(st.Pos().Offset()) &&
		cl.scan != nil && cl.scan.sets[name]+cl.scan.unsets[name] == 0
}

// funcCall reports a command word that calls a function the line surely
// defines (see funcRuns): the statement's own first word, which bash
// looks up among the functions, never a word that command, env or another
// wrapper runs as a program.
func (cl *classifier) funcCall(a0 arg, cx *cmdCtx) bool {
	if cx.st == nil {
		return false
	}
	ce, ok := cx.st.Cmd.(*syntax.CallExpr)
	return ok && len(ce.Args) > 0 && ce.Args[0] == a0.word && cl.funcRuns(a0.val, cx.st)
}

// modelled reports a command name whose meaning Kyro reads into a line: a
// function or alias of that name changes what the line does.
func modelled(name string) bool {
	b := programName(strings.ToLower(name))
	if modelledNames[b] || archWrappers[b] || roUtils[b] || nonReading[b] || leaveAny[b] || systemAny[b] || taskRunners[b] || shellNames[b] || dataWords[b] || pkgVerbs[b] != nil {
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
	"ln", "dd", "sort", "uniq", "tar", "bsdtar", "gtar", "unzip", "zip", "7z", "7za", "7zr", "unrar", "cpio", "jar", "ar",
	"gzip", "gunzip", "bzip2", "bunzip2", "xz", "unxz", "zstd", "unzstd", "lz4", "uncompress", "sed", "mkdosfs",
	"mkntfs", "mkexfatfs", "diskutil", "chmod", "chown", "chgrp", "git", "curl", "wget", "scp", "rsync", "http",
	"https", "xh", "xhs", "httpie", "gh", "docker", "podman", "nerdctl", "docker-compose", "podman-compose", "kubectl",
	"oc", "helm", "terraform", "tofu", "terragrunt", "npm", "pnpm", "yarn", "bun", "npx", "bunx", "pip", "pip3", "uv",
	"cargo", "twine", "flit", "hatch", "poetry", "gem", "dotnet", "go", "brew", "pacman", "yay", "paru", "pamac",
	"dpkg", "rpm", "nix-env", "nix-channel", "nix-collect-garbage", "nix", "softwareupdate", "pipx", "crontab", "kyro",
	"defaults", "sysctl", "security", "printenv", "set", "kill", "pkill", "killall", "xkill", "skill", "fuser",
	"shutdown", "reboot", "halt", "poweroff", "init", "telinit", "systemctl", "service", "launchctl", "pm2",
	"supervisorctl", "tmux", "screen", "psql", "mysql", "mariadb", "sqlite3", "sqlite", "duckdb", "redis-cli",
	"mongosh", "mongo", "sudo", "gsudo", "doas", "pkexec", "run0", "su", "runuser", "env", "nice", "nohup", "time", "timeout",
	"stdbuf", "ionice", "command", "builtin", "busybox", "setsid", "chronic", "unbuffer", "exec", "caffeinate",
	"xargs", "export", "declare", "typeset", "local", "readonly", "unset", "read", "mapfile", "readarray", "alias",
	"ed", "red", "ex", "vi", "vim", "nvim", "view", "rvim", "vimdiff", "split", "gsplit", "csplit", "gcsplit", "awk",
	"gawk", "mawk", "nawk",
	"taskset", "flock", "chrt", "prlimit", "numactl", "cpulimit", "limitcpu", "faketime", "xvfb-run", "dbus-run-session",
	"catchsegv", "eatmydata", "torify", "tsocks", "torsocks", "run-one", "run-this-one", "proxychains", "proxychains4",
	"unshare", "setpriv", "systemd-run", "sg", "newgrp", "firejail", "strace", "ltrace", "valgrind", "gdb", "fakeroot",
	"nocache", "ifne", "lckdo", "bwrap", "proot", "nsjail", "minijail0", "toybox", "run-one-constantly",
	"keep-one-running", "run-one-until-success", "run-one-until-failure", "pgrphack", "fghack", "setarch", "systemd-inhibit",
	"systemd-cat", "ssh-agent", "dbus-launch", "perf", "chpst", "setuidgid", "envuidgid", "envdir", "setlock", "softlimit",
	"cgexec", "sandbox-exec", "rr", "heaptrack", "uftrace", "ccache", "distcc", "icecc", "arch", "entr", "watchexec", "nq",
	"tsp", "sem", "pee", "mispipe", "hyperfine", "nix-shell", "pipenv", "pdm", "conda", "bundle", "rbenv", "pyenv", "nodenv",
	"goenv", "jenv", "plenv", "asdf", "mise", "rtx", "direnv", "dotenv",
	"unalias", "shopt", "hash", "enable", "exit", "return", "wait", "true", "false", "printf", "echo", "test", "[",
)

// launchNames are programs that command and its wrapper, runner,
// launcher and tool switches have a model for but modelled leaves out, so
// that a function of that name (expect() { ...; }) is the line's own:
// among another program's words each is still a command (see
// knownProgram).
var launchNames = set("clickhouse", "clickhouse-client", "cockroach", "litecli", "mycli", "pgcli", "sqlcmd", "usql",
	"valkey-cli", "microk8s.kubectl", "at", "batch", "capsh", "concurrently", "distrobox", "distrobox-enter", "env-cmd",
	"expect", "fd", "fdfind", "flatpak-spawn", "nodemon", "sccache", "start-stop-daemon", "toolbox", "xcrun", "aws-vault",
	"daemonize", "doppler", "dtach", "dumb-init", "gosu", "hwloc-bind", "lockrun", "op", "rlwrap", "schedtool", "su-exec",
	"timelimit", "tini", "trickle")

// knownProgram reports a name Kyro has a model for (see modelled and
// launchNames).
func knownProgram(name string) bool {
	return modelled(name) || launchNames[programName(strings.ToLower(name))]
}

type input struct {
	text    string   // the text itself, when known
	known   bool     // text is all of it
	under   []string // otherwise: the folders whose paths it lists, if known
	noLinks bool     // and none of those paths is a link (see findTyped)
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
	// shellInit is set when env gives the command start-up code for a
	// shell it starts (see startupVar: BASH_ENV, PATH, an exported
	// function...) or npm settings (npm_config_*); and for a shell that
	// reads start-up files of its own (bash -i, -l, --rcfile, exec -l).
	shellInit bool
}

// result is the judgement on one command before redirections.
type result struct {
	cat     Category
	kinds   kindSet // every risky kind met on the way (see meet and merge)
	ro      bool
	eff     *syntax.Word // the real command word, after wrappers
	secrets bool         // the handler already checked its arguments for secrets
	inside  bool         // a delete whose every target is inside the project
	argv    []arg        // the real command and its arguments, after wrappers
	stops   []stopTarget // what it stops, written out (see Finding.stops)
	only    []userOnly   // what only the user can allow (see Finding.only)
}

// meet makes c part of what r found: its category is the stricter of the
// two, and c is kept among the kinds it met, which the call's danger flags
// name whichever was stricter. So is the category c takes the place of,
// which would otherwise be lost.
func (r *result) meet(c Category) {
	if rank(c) > rank(r.cat) {
		r.kinds = r.kinds.add(r.cat)
	}
	r.kinds = r.kinds.add(c)
	r.cat = stricter(r.cat, c)
}

// others makes what a script r runs stops, and does that only the user
// can allow, part of r (see scriptOthers): the latter is asked about.
func (r *result) others(stops []stopTarget, only []userOnly) {
	r.stops, r.only = append(r.stops, stops...), append(r.only, only...)
	for _, o := range only {
		r.meet(o.cat)
	}
}

// merge makes what an inner result found part of r, as meet does, with
// every kind the inner result met on its way.
func (r *result) merge(x result) {
	r.kinds |= x.kinds
	r.meet(x.cat)
	r.stops = append(r.stops, x.stops...)
	r.only = append(r.only, x.only...)
}

// arg is one argument after expansion. known is false when its value depends
// on something we cannot see (a variable, a command substitution, ...).
type arg struct {
	val   string
	known bool
	word  *syntax.Word
	list  bool // one of the words "$@", "${a[@]}" and the like make (see listParams)
}

func classifyWith(command string, pe *pathEnv) (out []Finding) {
	defer func() {
		if recover() != nil {
			out = []Finding{unclearFinding(command)}
		}
	}()
	pe.reals = map[string]string{}
	defer func() { pe.steps, pe.reals, pe.kyroRead = nil, nil, false }()
	run := func(distrust bool) *classifier {
		pe.kyroRead = false
		cl := &classifier{pe: pe, downloads: map[string]bool{}, distrust: distrust, linked: distrust, ps: pe.ps}
		pe.steps = cl.spend
		sc := &scope{cwd: pe.root, known: pe.root != ""}
		cl.parse(command, sc)
		if pe.ps {
			cl.psText(command, &scope{cwd: pe.root, known: pe.root != ""}) // the line is PowerShell's
		}
		return cl
	}
	cl := run(false)
	if cl.linked {
		// The line makes a link: what a path leads to may change while it
		// runs, so the line is judged again trusting no path to stay where
		// it is now.
		cl = run(true)
	}
	if readsCredStore(command, cl.out) {
		cl.add(Finding{Category: CatKyroSecret, Detail: strings.TrimSpace(command), cmdText: strings.TrimSpace(command)})
	}
	return cl.out
}

func unclearFinding(detail string) Finding {
	d := strings.TrimSpace(detail)
	return Finding{Category: CatUnclear, Reason: reasonUnclear, Detail: d, cmdText: d}
}

func (cl *classifier) add(f Finding) {
	if cl.pe.kyroRead {
		// What it reads holds Kyro's own sign-ins or keys: asked every
		// time, in every mode.
		if f.Category == CatSecrets {
			f.Category, f.Reason = CatKyroSecret, reasonKyroRead
		}
		cl.pe.kyroRead = false
	}
	if f.Reason == "" {
		f.Reason = reasonFor(f.Category)
	}
	if f.Category == CatKyro {
		// The writes met for it: into skill folders, or Kyro's other files.
		f.skills, f.ownKyro = cl.skillHits, cl.ownHits > 0 || len(cl.skillHits) == 0
		cl.skillHits, cl.ownHits = nil, 0
	}
	cl.out = append(cl.out, f)
}

// parse parses src as a bash script and walks it.
func (cl *classifier) parse(src string, sc *scope) {
	cl.enter()
	defer cl.leave()
	// What the shell running src was given (see startup and inherit): for
	// src itself, not for the shells it starts.
	startup, inherit, launching := cl.startup, cl.inherit, cl.launching
	cl.startup, cl.inherit, cl.launching = false, nil, false
	defer func() { cl.launching = launching }()
	if strings.TrimSpace(src) == "" {
		return
	}
	if cl.depth >= maxDepth {
		cl.add(unclearFinding(src))
		return
	}
	f, err := parseShell(src)
	if err != nil {
		u := unclearFinding(src)
		if cl.ps {
			// PowerShell's or cmd's own syntax: what it stops, and does
			// that only the user can allow, is still judged, in pieces (see
			// psPieces).
			u.stops, u.only = cl.psPieces(src, sc)
			if o, ok := pickOnly(u.only); ok {
				u.Category, u.Reason = o.cat, reasonFor(o.cat)
			}
		}
		cl.add(u)
		if !cl.slashed && strings.Contains(src, `\`) && looksWindows(src) {
			// Written for cmd or PowerShell, where \ escapes nothing (cmd /c
			// "rd /s /q C:\"): judged once more with / for \, so what it
			// would destroy is still seen.
			cl.slashed = true
			cl.startup, cl.inherit = startup, inherit
			cl.parse(strings.ReplaceAll(src, `\`, "/"), sc)
			cl.slashed = false
		}
		return
	}
	// Offsets belong to one source: the outer line's temp variables mean
	// nothing inside a nested `bash -c` string.
	savedTemps, savedDefs, savedPos, savedScan, savedLoop := cl.temps, cl.defs, cl.pos, cl.scan, cl.loop
	savedSrc, savedSets, savedLiterals := cl.src, cl.sets, cl.literals
	cl.temps, cl.defs, cl.scan, cl.loop = nil, nil, nil, nil
	cl.src = src
	if cl.changed == nil {
		cl.changed = map[string]bool{}
	}
	{
		sc := scanSets(f, cl.depth == 0)
		// Once IFS is set (other than for what read splits), an unquoted
		// $KYRO_TMP splits wherever IFS says.
		ifs := sc.sets["IFS"]-sc.ifsRead > 0
		for _, name := range knownVars {
			// KYRO_TMP="$KYRO_TMP" gives it the value it has; unset empties it.
			if sc.poisoned || ifs || sc.sets[name]+sc.unsets[name]-sc.same[name] > 0 {
				cl.changed[name] = true
			}
		}
		cl.sets = map[string]int{}
		for k, v := range sc.sets {
			cl.sets[k] = v - sc.kept[k]
		}
		cl.literals = literalValues(f)
		if sc.sets["CDPATH"] > 0 || sc.poisoned || os.Getenv("CDPATH") != "" {
			cl.cdpath = true
		}
	}
	if cl.depth == 0 {
		cl.top = map[*syntax.Stmt]bool{}
		for _, s := range f.Stmts {
			cl.top[s] = true
		}
		sc := scanSets(f, true)
		defs := cl.definiteVars(f, sc)
		cl.defs = defs // a throwaway value may be built from a certain one
		cl.temps = cl.tempVars(sc)
		cl.scan = &sc
	} else if cl.depth == 1 && savedScan != nil && !savedScan.poisoned && !startup && !startupEnv(savedScan) {
		// A `sh -c` string run by the line: its own throwaway variables, but
		// only names the outer line never sets (it could export one into
		// the new shell, where a branch not taken would leave its value).
		// Not when the new shell first runs start-up code (BASH_ENV), which
		// may make mktemp print anything.
		sc := scanSets(f, false)
		add := func(name string, plain bool) {
			if cl.temps == nil {
				cl.temps = map[string]bool{}
			}
			cl.temps[name] = plain
		}
		for name, plain := range cl.tempVars(sc) {
			if savedSets[name] > 0 {
				continue
			}
			add(name, plain)
		}
		// A throwaway variable the shell's own prefix gives it
		// (F=$(mktemp -u) sh -c '...') holds the same there, as long as
		// the string never sets it.
		if !sc.poisoned {
			for name, plain := range savedTemps {
				if inherit[name] && sc.sets[name]+sc.unsets[name] == 0 {
					add(name, plain && sc.sets["IFS"] == 0)
				}
			}
		}
	}
	cl.depth++
	defer func() {
		cl.depth--
		cl.temps, cl.defs, cl.pos, cl.scan, cl.loop = savedTemps, savedDefs, savedPos, savedScan, savedLoop
		cl.src, cl.sets, cl.literals = savedSrc, savedSets, savedLiterals
	}()
	cl.codeParams(f, src, sc)
	cl.stmts(src, f.Stmts, sc, false)
}

// codeParams judges the values a line gives a variable that runs code (see
// varCode) other than by an assignment: ${NAME:=value} and ${NAME=value},
// and each word a for or select loop over the name takes.
func (cl *classifier) codeParams(f *syntax.File, src string, sc *scope) {
	cx := &cmdCtx{src: src, sc: sc}
	judge := func(n syntax.Node, name string, val arg) {
		if cat := cl.varCode(name, val, cx); cat != CatShell {
			d := text(src, n.Pos(), n.End())
			cl.add(Finding{Category: cat, Detail: d, cmdText: d, cwd: knownCwd(sc)})
		}
	}
	syntax.Walk(f, func(n syntax.Node) bool {
		switch x := n.(type) {
		case *syntax.ParamExp:
			if x.Param == nil || x.Exp == nil || x.Exp.Op != syntax.AssignUnset && x.Exp.Op != syntax.AssignUnsetOrNull || !codeVar(x.Param.Value) {
				break
			}
			val := arg{val: "", known: true}
			if x.Exp.Word != nil {
				val = cl.wordArg(cl.cfg(sc), x.Exp.Word)
			}
			judge(x, x.Param.Value, val)
		case *syntax.ForClause:
			l, ok := x.Loop.(*syntax.WordIter)
			if !ok || l.Name == nil || !codeVar(l.Name.Value) {
				break
			}
			if !l.InPos.IsValid() {
				judge(x, l.Name.Value, arg{}) // the script's arguments
			}
			for _, w := range l.Items {
				judge(w, l.Name.Value, cl.wordArg(cl.cfg(sc), w))
			}
		}
		return true
	})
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
	cl.enter()
	defer cl.leave()
	cl.pos = int(s.Pos().Offset())
	switch s.Cmd.(type) {
	case nil, *syntax.CallExpr, *syntax.DeclClause:
	default:
		// Standard input given to a compound command ({ }, ( ), if,
		// while, a function's body) reaches every command in it.
		if givesIn(s.Redirs) {
			cl.unseenIn++
			defer func() { cl.unseenIn-- }()
		}
	}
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
			if in, ok := cl.output(x.X, &l, x.Op == syntax.Pipe); ok {
				if cl.stdin == nil {
					cl.stdin = map[*syntax.Stmt]input{}
				}
				cl.stdin[x.Y] = in
			}
			if ts, ok := cl.procsOut(x.X, &l); ok {
				if cl.procPipe == nil {
					cl.procPipe = map[*syntax.Stmt][]stopTarget{}
				}
				cl.procPipe[x.Y] = ts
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
			// The parser takes a pipe or list after the body as part of
			// it (f() { :; } | cat), where bash may define f in a
			// subshell: such a definition is not sure to hold.
			_, list := x.Body.Cmd.(*syntax.BinaryCmd)
			plain := cl.top[s] && !s.Background && !s.Coprocess && !list
			cl.funcs[name] = funcDef{src: src, body: x.Body, pos: int(s.Pos().Offset()), top: plain}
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
		defer cl.markProjWrite(cl.projWrites)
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
		// A value may hold spaces ("python3 -m unittest -q"): used
		// unquoted, it splits as bash splits it (the line never sets IFS),
		// and each word is judged as written. Never a wildcard, which
		// unquoted would match files when it runs.
		if !ok || v == "" || strings.ContainsAny(v, "*?[\n{}~$`\\") {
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
	if cl.linked || cl.distrust || cl.pe.remote || !sc.known && !isAbsPath(pat) {
		return nil, false
	}
	abs := cl.pe.canon(pat)
	if !isAbsPath(pat) {
		abs = sc.cwd + "/" + abs
	}
	if _, err := pathMatch(abs, ""); err != nil {
		return nil, false
	}
	matches := cl.globPaths(abs)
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

// cfg gives the variables Kyro knows the value of, none longer than
// maxValue: a longer one is not known (see wordSize).
func (cl *classifier) cfg(sc *scope) *expand.Config {
	pe := cl.pe
	value := func(name string) string {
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
		case "KYRO_HOME":
			// Kyro's own folder, when the user set KYRO_HOME and the
			// command runs on this machine: commands inherit it.
			if os.Getenv("KYRO_HOME") != "" && !pe.remote {
				return pe.kyroHome
			}
			return ""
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
	}
	return &expand.Config{
		Env: expand.FuncEnviron(func(name string) string {
			if v := value(name); len(v) <= maxValue {
				return v
			}
			return ""
		}),
		NoUnset:   true,
		ProcSubst: func(*syntax.ProcSubst) (string, error) { return "", errNotLiteral },
	}
}

// maxBraces is the most braces a word may hold outside quotes to be
// expanded: each brace splits the word again, and a few thousand would
// keep Kyro busy for minutes. A word with more is one Kyro does not know.
const maxBraces = 32

// A word is expanded only when it surely makes at most maxWord bytes, and
// each of the words its braces make (up to 16Ki of them) at most
// maxBrace; no variable is given a value longer than maxValue. A pattern
// replacement whose replacement holds the variable again makes the word as
// many times longer as the variable is long, at every level: a short word
// would take all the memory there is, which Go cannot recover from. A word
// that may be longer is one Kyro does not know, and the bytes it may make
// count toward the steps a line may take.
const (
	maxWord  = 2 * maxSource
	maxBrace = 4 << 10
	maxValue = 4 << 10
)

// fields expands w into the words bash makes of it (see argv).
func (cl *classifier) fields(cfg *expand.Config, w *syntax.Word) (fs []string, ok bool) {
	if listParams(w) > 0 {
		return nil, false
	}
	braces := 0
	for _, p := range w.Parts {
		if l, ok := p.(*syntax.Lit); ok {
			braces += strings.Count(l.Value, "{")
		}
	}
	limit := maxWord
	if braces > 0 {
		limit = maxBrace
	}
	if braces > maxBraces || !cl.sized(cfg, w, limit) {
		return nil, false
	}
	defer func() {
		if recover() != nil {
			fs, ok = nil, false
		}
	}()
	fs, err := expand.Fields(cfg, w)
	return fs, err == nil
}

// sized reports a word that makes at most limit bytes (see wordSize),
// counting a step for every KiB it may make.
func (cl *classifier) sized(cfg *expand.Config, w *syntax.Word, limit int) bool {
	n := wordSize(cfg, w)
	cl.spend(n >> 10)
	return n <= limit
}

// wordSize is at most how many bytes w expands to, with the values cfg
// gives its variables; anything past maxWord is maxWord+1. Each brace's
// words are no longer than the word as written.
func wordSize(cfg *expand.Config, w *syntax.Word) int {
	if w == nil {
		return 0
	}
	n := 0
	for _, p := range w.Parts {
		n = sizeAdd(n, partSize(cfg, p))
	}
	return n
}

func sizeAdd(a, b int) int { return min(a+b, maxWord+1) }

func sizeMul(a, b int) int {
	if a > 0 && b > (maxWord+1)/a {
		return maxWord + 1
	}
	return min(a*b, maxWord+1)
}

func partSize(cfg *expand.Config, p syntax.WordPart) int {
	switch x := p.(type) {
	case *syntax.Lit:
		return sizeAdd(0, len(x.Value))
	case *syntax.SglQuoted:
		return sizeAdd(0, len(x.Value))
	case *syntax.DblQuoted:
		n := 0
		for _, q := range x.Parts {
			n = sizeAdd(n, partSize(cfg, q))
		}
		return n
	case *syntax.ParamExp:
		v := maxValue // ${!name}, ${!prefix*}: the value of any variable, or their names
		if x.Param != nil && !x.Excl && x.Names == 0 && x.NestedParam == nil {
			v = len(cfg.Env.Get(x.Param.Value).String())
		}
		// ${x@Q} and the like quote each byte in at most 4.
		n := sizeAdd(sizeMul(v, 4), 64)
		if x.Exp != nil {
			n = sizeAdd(n, wordSize(cfg, x.Exp.Word))
		}
		if x.Repl != nil {
			// Each byte, and the empty text before each, may be replaced.
			n = sizeAdd(sizeMul(sizeAdd(v, 1), sizeAdd(wordSize(cfg, x.Repl.With), 1)), wordSize(cfg, x.Repl.Orig))
		}
		nodes := []syntax.Node{x.Index, x.NestedParam}
		if x.Slice != nil {
			nodes = append(nodes, x.Slice.Offset, x.Slice.Length)
		}
		return sizeAdd(n, nestedSize(cfg, nodes...))
	}
	// An arithmetic, command or process substitution or a pattern: the
	// words in it are expanded first.
	return sizeAdd(64, nestedSize(cfg, p))
}

// nestedSize is at most how many bytes the words inside nodes expand to.
func nestedSize(cfg *expand.Config, nodes ...syntax.Node) int {
	n := 0
	for _, node := range nodes {
		if node == nil {
			continue
		}
		syntax.Walk(node, func(c syntax.Node) bool {
			if w, ok := c.(*syntax.Word); ok {
				n = sizeAdd(n, wordSize(cfg, w))
				return false
			}
			return true
		})
	}
	return n
}

// argv expands words into arguments the way bash would (brace and tilde
// expansion, quote removal), without running anything or globbing. Each
// word it makes counts as a step (see spend): one brace makes thousands.
func (cl *classifier) argv(cfg *expand.Config, words []*syntax.Word) []arg {
	var out []arg
	for _, w := range words {
		if n := listParams(w); n > 0 {
			// "$@", $*, "${a[@]}": as many words as the call or the array
			// holds, which Kyro does not follow. Two unknown words for a
			// list, so no command takes it for one (cp "$@" has a target).
			for i := 0; i < n; i++ {
				out = append(out, arg{word: w, list: true})
			}
			continue
		}
		fs, ok := cl.fields(cfg, w)
		if !ok {
			out = append(out, arg{word: w})
			continue
		}
		cl.spend(len(fs))
		for _, f := range fs {
			out = append(out, arg{val: f, known: true, word: w})
		}
	}
	return out
}

// wordArg expands a single word (a redirection target, say), counting
// the words it makes as argv does.
func (cl *classifier) wordArg(cfg *expand.Config, w *syntax.Word) arg {
	if w == nil {
		return arg{}
	}
	fs, ok := cl.fields(cfg, w)
	cl.spend(len(fs))
	if !ok || len(fs) != 1 {
		return arg{word: w}
	}
	return arg{val: fs[0], known: true, word: w}
}

// document expands a heredoc's text, as fields does a word.
func (cl *classifier) document(cfg *expand.Config, w *syntax.Word) (s string, ok bool) {
	defer func() {
		if recover() != nil {
			s, ok = "", false
		}
	}()
	if w == nil {
		return "", true
	}
	if listParams(w) > 0 || !cl.sized(cfg, w, maxWord) {
		return "", false
	}
	s, err := expand.Document(cfg, w)
	return s, err == nil
}

// mayBeOption reports an argument whose value Kyro does not know and that
// may start with "-", so a command may take it for an option: any word made
// by a list ("$@"), and any other that does not start with text written out
// whose first character is not "-", or with a throwaway variable, which
// holds a path or nothing. Arguments xargs adds from input nobody can see
// are left to its own judgement.
func (cl *classifier) mayBeOption(a arg) bool {
	if a.known {
		return false
	}
	if a.list {
		return true
	}
	w := a.word
	if w == nil || len(w.Parts) == 0 {
		return false
	}
	switch x := w.Parts[0].(type) {
	case *syntax.Lit:
		return !formatLead(x.Value, false)
	case *syntax.SglQuoted:
		return x.Dollar || x.Value == "" || x.Value[0] == '-'
	case *syntax.DblQuoted:
		if len(x.Parts) == 0 {
			return true
		}
		if formatParts(x.Parts) || cl.tempStart(x.Parts, true) {
			return false
		}
		return true
	case *syntax.ParamExp:
		return !cl.tempStart(w.Parts, false)
	}
	return true
}

// tempStart reports parts that start with a throwaway variable followed by
// nothing or by text that is not "-": a path, or that text alone.
func (cl *classifier) tempStart(parts []syntax.WordPart, quoted bool) bool {
	pe, ok := parts[0].(*syntax.ParamExp)
	if !ok || pe.Param == nil || pe.Flags != nil || pe.Excl || pe.Length || pe.Width || pe.IsSet || pe.NestedParam != nil ||
		pe.Index != nil || len(pe.Modifiers) > 0 || pe.Slice != nil || pe.Repl != nil || pe.Names != 0 || pe.Exp != nil {
		return false
	}
	if _, found := cl.temps[pe.Param.Value]; !found {
		return false
	}
	if len(parts) == 1 {
		return true
	}
	l, ok := parts[1].(*syntax.Lit)
	return ok && formatLead(l.Value, quoted)
}

// optionLike reports an argument (not an option's value) that may be an
// option Kyro cannot see (see mayBeOption), for a command that reads its
// options anywhere before "--". valShort and valLong are the options that
// take the next word as their value.
func (cl *classifier) optionLike(args []arg, valShort string, valLong ...string) bool {
	for i := 0; i < len(args); i++ {
		a := args[i]
		if !a.known {
			if cl.mayBeOption(a) {
				return true
			}
			continue
		}
		v := a.val
		switch {
		case v == "--":
			return false
		case v == "-" || !strings.HasPrefix(v, "-"):
		case strings.HasPrefix(v, "--"):
			if !strings.Contains(v, "=") && contains(valLong, v) {
				i++
			}
		default:
			for j := 1; j < len(v); j++ {
				if strings.IndexByte(valShort, v[j]) >= 0 {
					if j+1 == len(v) {
						i++
					}
					break
				}
			}
		}
	}
	return false
}

// listParams reports a word that expands a list Kyro does not follow: the
// positional parameters ($@, $*, ${@:2}), which a function or a sh -c
// string gets from its caller, an array ("${a[@]}") or the names
// ${!prefix@}, also as an operator's word (${u:-$@}). It is 1 for a quoted
// * form, which joins into one word, and 2 for the rest, which make any
// number of words. Command substitutions are judged on their own.
func listParams(w *syntax.Word) int {
	if w == nil {
		return 0
	}
	n := listParts(w.Parts, false)
	// The word of an operator expands too: ${u:-$@} is "$@" when u is empty.
	syntax.Walk(w, func(nd syntax.Node) bool {
		switch x := nd.(type) {
		case *syntax.CmdSubst, *syntax.ProcSubst:
			return false
		case *syntax.ParamExp:
			for _, sub := range []*syntax.Word{expWord(x), replWord(x, true), replWord(x, false)} {
				if sub != nil && listParts(sub.Parts, false) > 0 {
					n = 2
				}
			}
		}
		return true
	})
	return n
}

// listParts is listParams for the parts of a word, but for the words of
// their operators, which the walk in listParams reaches at every depth.
func listParts(parts []syntax.WordPart, quoted bool) int {
	n := 0
	for _, p := range parts {
		switch x := p.(type) {
		case *syntax.DblQuoted:
			n = max(n, listParts(x.Parts, true))
		case *syntax.ParamExp:
			if x.Param == nil || x.Length {
				continue
			}
			star := false
			switch idx := indexLit(x.Index); {
			case x.Param.Value == "@" || x.Param.Value == "*":
				star = x.Param.Value == "*"
			case idx == "@" || idx == "*":
				star = idx == "*"
			case x.Excl && x.Names != 0:
				star = x.Names == syntax.NamesPrefix
			default:
				continue
			}
			if quoted && star {
				n = max(n, 1)
			} else {
				n = 2
			}
		}
	}
	return n
}

// indexLit is an index written as a plain word (@, *, 0), or "".
func indexLit(e syntax.ArithmExpr) string {
	if w, ok := e.(*syntax.Word); ok {
		return w.Lit()
	}
	return ""
}

// expWord is the word of an expansion's operator (${u:-word}), or nil.
func expWord(x *syntax.ParamExp) *syntax.Word {
	if x.Exp == nil {
		return nil
	}
	return x.Exp.Word
}

// replWord is the pattern (orig) or the replacement of ${u/orig/with}, or nil.
func replWord(x *syntax.ParamExp, orig bool) *syntax.Word {
	if x.Repl == nil {
		return nil
	}
	if orig {
		return x.Repl.Orig
	}
	return x.Repl.With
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
	defer cl.markProjWrite(cl.projWrites)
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
	codeCat := CatShell
	if ce != nil {
		codeCat = cl.assignsCode(ce.Assigns, len(ce.Args) > 0, &cmdCtx{src: src, st: st, sc: sc})
	}

	if ce == nil || len(ce.Args) == 0 {
		// Plain assignments and bare redirections.
		f.Category = stricter(codeCat, redirCat)
		f.kinds = f.kinds.add(codeCat)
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
	av := cl.argv(cl.cfg(sc), ce.Args)
	res := cl.command(av, cx)
	if res.cat == CatUnclear && len(av) > 0 && av[0].known && !modelled(av[0].val) && cl.funcRuns(av[0].val, st) {
		// The line's own function of that name runs (judged below), not
		// a program Kyro cannot follow (expect).
		res = result{cat: CatShell, eff: av[0].word, argv: av}
	}
	if runtimeBuiltin(av) || setsCode(ce) {
		res.meet(CatUnclear)
	}
	if len(av) == 1 && av[0].known && av[0].val == "exec" && givesIn(st.Redirs) {
		// exec with only redirections gives this shell that standard
		// input, for every command after it.
		cl.unseenIn++
	}
	if len(av) > 0 && av[0].known {
		_, given, _ := cl.stdinText(cx)
		cl.withUnseenIn(given, func() {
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
		})
	}
	if res.eff != nil {
		f.effText = text(src, res.eff.Pos(), ce.End())
	}
	if res.cat == "" {
		res.cat = CatShell
	}
	f.Category = stricter(stricter(res.cat, redirCat), codeCat)
	f.kinds = res.kinds.add(res.cat).add(codeCat)
	if cl.keyVar(st, ce) {
		f.Category = stricter(f.Category, CatSecrets)
		f.kinds = f.kinds.add(CatSecrets)
	}
	f.words = cl.ruleWords(av, res.argv)
	f.unknownCmd = len(av) > 0 && !av[0].known || len(res.argv) > 0 && !res.argv[0].known
	f.hdoc = hasHdoc(st)
	f.readOnly = res.ro && !writes && len(ce.Assigns) == 0 && f.Category == CatShell
	f.inside = res.inside && f.Category == CatDelete
	f.stops, f.only = res.stops, res.only
	cl.add(f)
}

// stateBuiltins are the builtins that set variables, change the folder or
// the shell's options, or run code in this shell.
var stateBuiltins = set("read", "mapfile", "readarray", "printf", "declare", "typeset", "export", "local", "readonly",
	"let", "getopts", "unset", "cd", "pushd", "popd", "set", "shopt", "source", ".", "eval", "alias", "unalias", "trap",
	"enable", "hash", "command", "builtin", "exec", "wait", "shift", "umask")

// runtimeBuiltin reports a command whose name is not written out plainly
// ($c, a loop's value, a quoted or escaped name), also after command or
// builtin, and is a builtin that changes this shell: the line's variable
// checks read only names written out, so what it sets is not known.
func runtimeBuiltin(av []arg) bool {
	afterCommand := false
	for _, a := range av {
		if a.known && a.word != nil && a.word.Lit() == a.val {
			switch {
			case a.val == "command" || a.val == "builtin":
				afterCommand = true
				continue
			case afterCommand && (a.val == "-p" || a.val == "--"):
				continue
			}
			return false
		}
		return a.known && stateBuiltins[a.val]
	}
	return false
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

// codeVars hold shell code that a program runs: git's editor, pager, ssh
// and diff commands, the pager of man and others, and bash's
// PROMPT_COMMAND.
var codeVars = set("GIT_SSH_COMMAND", "GIT_EDITOR", "GIT_SEQUENCE_EDITOR", "EDITOR", "VISUAL", "GIT_PAGER", "PAGER",
	"MANPAGER", "GIT_EXTERNAL_DIFF", "PROMPT_COMMAND")

// hookVars load code into the programs started (LD_PRELOAD; VIMINIT and
// EXINIT, run as vi's and vim's commands, VIMRUNTIME, where vim finds its
// own), or turn on shell options: xtrace runs PS4's command substitutions.
var hookVars = set("LD_PRELOAD", "DYLD_INSERT_LIBRARIES", "SHELLOPTS", "BASHOPTS", "VIMINIT", "EXINIT", "VIMRUNTIME")

// gitConfigVar reports a variable that gives git settings, as git -c does
// (GIT_CONFIG_COUNT with GIT_CONFIG_KEY_n and GIT_CONFIG_VALUE_n,
// GIT_CONFIG_PARAMETERS) or from another file: core.editor,
// core.sshCommand and others run code. GIT_ALLOW_PROTOCOL can allow ext::
// addresses, which run a command.
func gitConfigVar(name string) bool {
	switch name {
	case "GIT_CONFIG_PARAMETERS", "GIT_CONFIG_COUNT", "GIT_CONFIG_GLOBAL", "GIT_CONFIG_SYSTEM", "GIT_CONFIG", "GIT_ALLOW_PROTOCOL":
		return true
	}
	return strings.HasPrefix(name, "GIT_CONFIG_KEY_") || strings.HasPrefix(name, "GIT_CONFIG_VALUE_")
}

// codeVar reports a variable whose value runs as code or loads it (see
// varCode).
func codeVar(name string) bool {
	return codeVars[name] || hookVars[name] || name == "PS4" || gitConfigVar(name)
}

// varCode judges a value given to a variable that runs code: the code is
// judged as a string a new shell runs, in a folder Kyro does not know (the
// program runs it later, where it chooses: git -C, the work tree's top);
// an exported function (BASH_FUNC_name%%) as its body, which runs wherever
// the shell calls that name; a value that cannot be read so is unclear.
// GIT_SSH_COMMAND set to ssh with options that only say how to connect is
// what git fetch runs anyway (see sshOnly). Any other variable's value is
// judged as a command it may run (see valueRuns).
func (cl *classifier) varCode(name string, val arg, cx *cmdCtx) Category {
	elsewhere := func(code string) {
		c, s := *cx, *cx.sc
		s.known = false
		c.sc = &s
		cl.shellIn(code, &c)
	}
	switch {
	case codeVars[name]:
		if !val.known {
			return CatUnclear
		}
		if name == "GIT_SSH_COMMAND" && cl.sshOnly(val.val, cx.sc) {
			return CatShell
		}
		elsewhere(val.val)
	case strings.HasPrefix(name, "BASH_FUNC_"):
		if !val.known {
			return CatUnclear
		}
		// bash imports only a value that starts "() {".
		if body, ok := strings.CutPrefix(val.val, "() {"); ok {
			elsewhere("{" + body)
		}
	case hookVars[name]:
		if !val.known || val.val != "" {
			return CatUnclear
		}
	case gitConfigVar(name):
		// No settings, or no file, is harmless.
		none := val.val == "" || name == "GIT_CONFIG_COUNT" && val.val == "0" ||
			val.val == "/dev/null" && (name == "GIT_CONFIG_GLOBAL" || name == "GIT_CONFIG_SYSTEM")
		if !val.known || !none {
			return CatUnclear
		}
	case name == "PS4":
		// Expanded each time the shell traces a command.
		if !val.known || strings.ContainsAny(val.val, "$`") {
			return CatUnclear
		}
	case val.known:
		return cl.valueRuns(val.val, cx)
	}
	return CatShell
}

// valueRuns judges the value of any other variable a command is given,
// which it may run as a command (LESSOPEN='|lesspipe %s', BAT_PAGER,
// FZF_DEFAULT_COMMAND): after a leading | or ||, a shell line with a
// command of a program Kyro has a model for in it (see launchWord), or one
// whose name starts with one (rm${IFS}-rf), is judged as that line, in the
// command's folder, and counts when it is more than ordinary (see
// launchCounts).
func (cl *classifier) valueRuns(v string, cx *cmdCtx) Category {
	v = strings.TrimPrefix(strings.TrimPrefix(v, "|"), "|")
	f, err := parseShell(v)
	if err != nil {
		return CatShell
	}
	cfg, runs := cl.cfg(cx.sc), false
	syntax.Walk(f, func(n syntax.Node) bool {
		ce, ok := n.(*syntax.CallExpr)
		if !ok || len(ce.Args) == 0 {
			return !runs
		}
		switch av := cl.argv(cfg, ce.Args); {
		case len(av) > 0 && av[0].known:
			runs = cl.launchWord(av, false, true, onlyNames(av), false, cx)
		case len(ce.Args[0].Parts) > 0:
			l, ok := ce.Args[0].Parts[0].(*syntax.Lit)
			runs = ok && knownProgram(programName(baseName(l.Value)))
		}
		return !runs
	})
	if !runs {
		return CatShell
	}
	return cl.trial(fieldArgs(v), cx, func(c *cmdCtx) Category { cl.shellIn(v, c); return CatShell }, launchCounts)
}

// sshFlags are ssh's options that take no value and change nothing but how
// it connects; sshValued those that take one: the identity file, user,
// port, ciphers, a jump host, an option (-o, see sshOption) or a config
// (-F, only none or /dev/null).
const (
	sshFlags  = "46aCkKnqTtvx"
	sshValued = "bBcFiJlmop"
)

// sshOptions are the ssh -o settings that only say how to connect (in
// lower case). Those that run a command (ProxyCommand, LocalCommand,
// KnownHostsCommand), load a library, forward anything, send variables or
// write a file other than ssh's own are not among them.
var sshOptions = set("batchmode", "stricthostkeychecking", "connecttimeout", "connectionattempts", "serveraliveinterval",
	"serveralivecountmax", "tcpkeepalive", "identitiesonly", "identityfile", "certificatefile", "port", "user", "loglevel",
	"passwordauthentication", "pubkeyauthentication", "kbdinteractiveauthentication", "preferredauthentications",
	"hostkeyalgorithms", "pubkeyacceptedkeytypes", "pubkeyacceptedalgorithms", "kexalgorithms", "ciphers", "macs",
	"compression", "addressfamily", "checkhostip", "verifyhostkeydns", "numberofpasswordprompts", "ipqos", "hashknownhosts",
	"updatehostkeys", "hostkeyalias", "hostname", "proxyjump", "gssapiauthentication", "rekeylimit", "requesttty",
	"clearallforwardings", "exitonforwardfailure", "userknownhostsfile", "globalknownhostsfile", "forwardagent", "forwardx11")

// sshOption reports an ssh -o setting from sshOptions; the known-hosts files
// only /dev/null or under ~/.ssh, and forwarding only turned off.
func (cl *classifier) sshOption(v string) bool {
	v = strings.TrimSpace(v)
	i := strings.IndexAny(v, "= \t")
	if i < 0 {
		return false
	}
	key, val := strings.ToLower(v[:i]), strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(v[i:]), "="))
	switch key {
	case "userknownhostsfile", "globalknownhostsfile":
		// ssh adds host keys there; it fills in %x and ${NAME} itself.
		for _, f := range strings.Fields(val) {
			if f == "/dev/null" {
				continue
			}
			c := path.Clean(f)
			inSSH := strings.HasPrefix(c, "~/.ssh/") || cl.pe.home != "" && strings.HasPrefix(c, cl.pe.home+"/.ssh/")
			if !inSSH || strings.Contains(f, "..") || strings.ContainsAny(f, "$%") {
				return false
			}
		}
	case "forwardagent", "forwardx11":
		return strings.EqualFold(val, "no")
	}
	return sshOptions[key]
}

// sshOnly reports a GIT_SSH_COMMAND that is ssh and options that only say
// how to connect (ssh -o BatchMode=yes, ssh -i ~/.ssh/key): git adds the
// host and its own command, as plain git fetch does with ssh.
func (cl *classifier) sshOnly(code string, sc *scope) bool {
	f, err := parseShell(code)
	if err != nil || len(f.Stmts) != 1 {
		return false
	}
	st := f.Stmts[0]
	ce, ok := st.Cmd.(*syntax.CallExpr)
	if !ok || st.Negated || st.Background || st.Coprocess || len(st.Redirs) > 0 || len(ce.Assigns) > 0 || len(ce.Args) == 0 {
		return false
	}
	subst := false
	syntax.Walk(ce, func(n syntax.Node) bool {
		switch n.(type) {
		case *syntax.CmdSubst, *syntax.ProcSubst, *syntax.ArithmExp:
			subst = true
		}
		return !subst
	})
	av := cl.argv(cl.cfg(sc), ce.Args)
	if subst || !allKnown(av) || baseName(av[0].val) != "ssh" {
		return false
	}
	for i := 1; i < len(av); i++ {
		v := av[i].val
		if len(v) < 2 || v[0] != '-' || v == "--" {
			return false // a host or a command of its own
		}
	letters:
		for j := 1; j < len(v); j++ {
			c := v[j]
			switch {
			case strings.IndexByte(sshFlags, c) >= 0:
			case strings.IndexByte(sshValued, c) >= 0:
				val := v[j+1:]
				if val == "" {
					if i+1 == len(av) {
						return false
					}
					i++
					val = av[i].val
				}
				if c == 'o' && !cl.sshOption(val) || c == 'F' && val != "none" && val != "/dev/null" {
					return false
				}
				break letters
			default:
				return false
			}
		}
	}
	return true
}

// assignsCode judges the assignments among as that give code to run (see
// varCode), whether they stand alone, come before a command or are
// exported; with given, those of any other variable too, which a command
// is given (see valueRuns), as is one the environment already exports.
func (cl *classifier) assignsCode(as []*syntax.Assign, given bool, cx *cmdCtx) Category {
	cat := CatShell
	for _, a := range as {
		if a == nil || a.Name == nil || a.Naked {
			continue
		}
		name := a.Name.Value
		if _, inEnv := os.LookupEnv(name); !codeVar(name) && !given && !inEnv {
			continue
		}
		val := arg{known: true}
		switch {
		case a.Append || a.Index != nil || a.Array != nil:
			val = arg{}
		case a.Value != nil:
			val = cl.wordArg(cl.cfg(cx.sc), a.Value)
		}
		cat = stricter(cat, cl.varCode(name, val, cx))
	}
	return cat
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
	defer cl.markProjWrite(cl.projWrites)
	for _, a := range d.Args {
		cl.subsNode(src, a, sc)
	}
	for _, r := range st.Redirs {
		cl.subsWord(src, r.Word, sc)
		cl.subsWord(src, r.Hdoc, sc)
	}
	names, dumpFlag, flags, exported := 0, false, 0, d.Variant.Value == "export"
	// A nameref makes later assignments set the variable it names, which
	// may be any name, one that holds code (EDITOR) too; export -n only
	// stops exporting.
	nameref := d.Variant.Value == "nameref"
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
			exported = exported || lit[0] == '-' && strings.ContainsRune(lit, 'x')
			if lit[0] == '-' && strings.ContainsRune(lit, 'n') && d.Variant.Value != "export" && d.Variant.Value != "readonly" {
				nameref = true
			}
		} else {
			names++
		}
	}
	cat := cl.assignsCode(d.Args, exported, &cmdCtx{src: src, st: st, sc: sc})
	if nameref {
		cat = stricter(cat, CatUnclear)
	}
	switch d.Variant.Value {
	case "export":
		if names == 0 {
			cat = stricter(cat, CatSecrets) // prints every exported variable
		}
	case "declare", "typeset":
		if names == 0 && (flags == 0 || dumpFlag) {
			cat = stricter(cat, CatSecrets)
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
// or rg -l / --files list under known folders. plainPipe is set for |,
// which takes standard output only (|& takes errors too).
func (cl *classifier) output(st *syntax.Stmt, sc *scope, plainPipe bool) (input, bool) {
	if st == nil || st.Negated || st.Background {
		return input{}, false
	}
	for _, r := range st.Redirs {
		// 2>/dev/null before | drops only error messages; any other
		// redirection (2>&1 too) may change what the pipe gets.
		if plainPipe && r.N != nil && r.N.Value == "2" && (r.Op == syntax.RdrOut || r.Op == syntax.AppOut) && r.Word != nil && r.Word.Lit() == "/dev/null" {
			continue
		}
		return input{}, false
	}
	ce, ok := st.Cmd.(*syntax.CallExpr)
	if !ok || len(ce.Args) == 0 || len(ce.Assigns) > 0 {
		return input{}, false
	}
	av := cl.argv(cl.cfg(sc), ce.Args)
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
		// Escapes are read with -e, and always by sh's echo: only words
		// without a backslash, after -n alone, print as written.
		i := 0
		for i < len(args) && len(args[i]) > 1 && args[i][0] == '-' && strings.Trim(args[i][1:], "neE") == "" {
			if strings.ContainsAny(args[i], "eE") {
				return input{}, false
			}
			i++
		}
		for _, a := range args[i:] {
			if strings.Contains(a, `\`) {
				return input{}, false
			}
		}
		return input{text: strings.Join(args[i:], " ") + "\n", known: true}, true
	case "printf":
		// '%s\n' prints each word on a line of its own; a format with no
		// % prints itself. Any other format, or another escape, prints
		// what Kyro does not work out.
		if len(args) == 0 || strings.HasPrefix(args[0], "-") {
			return input{}, false
		}
		if args[0] == `%s\n` {
			return input{text: strings.Join(args[1:], "\n") + "\n", known: true}, true
		}
		if strings.Contains(args[0], "%") || !plainEscapes(args[0]) {
			return input{}, false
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
		in, ok := dirs(starts)
		// What it prints: what passes the tests up to its first action
		// that prints, or all of them.
		expr := av[1+len(starts):]
		for i, a := range expr {
			if a.val == "-print" || a.val == "-print0" || a.val == "-printf" || a.val == "-ls" {
				expr = expr[:i]
				break
			}
		}
		in.noLinks = findTyped(expr)
		return in, ok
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
		if list && !recursive && baseName(av[0].val) != "rg" {
			return cl.grepNamed(args, sc)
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

// plainEscapes reports a printf format whose only escapes are \n and \t.
func plainEscapes(f string) bool {
	for i := 0; i < len(f); i++ {
		if f[i] != '\\' {
			continue
		}
		if i+1 == len(f) || f[i+1] != 'n' && f[i+1] != 't' {
			return false
		}
		i++
	}
	return true
}

// grepNamed is what grep -l (or -L) without -r prints: names of the files
// it is given. Given only plain names in a known folder (options that take
// no value, no standard input, no "/" or leading ~ in any word), every name
// it prints is a file in that folder. Not "." or "..", which -L prints as
// given (a folder holds no match), nor a wildcard that could match them
// (.*, [.]*), nor a name xargs splits or unquotes again (a space, a quote).
func (cl *classifier) grepNamed(args []string, sc *scope) (input, bool) {
	if !sc.known {
		return input{}, false
	}
	var pos []string
	for _, a := range args {
		switch {
		case a == "--files-with-matches" || a == "--files-without-match":
		case strings.HasPrefix(a, "--") || a == "-":
			return input{}, false
		case strings.HasPrefix(a, "-"):
			if strings.Trim(a[1:], "lLiFwxvsIEGHh") != "" {
				return input{}, false
			}
		default:
			pos = append(pos, a)
		}
	}
	if len(pos) < 2 {
		return input{}, false
	}
	for i, p := range pos {
		if strings.ContainsAny(p, "/\\") || strings.HasPrefix(p, "~") {
			return input{}, false
		}
		// The first is the pattern, which grep does not print.
		if i > 0 && (p == "." || p == ".." || strings.ContainsAny(p, "'\" \t\n") || hasGlob(p) && (p[0] == '.' || p[0] == '[')) {
			return input{}, false
		}
	}
	return input{under: []string{sc.cwd}}, true
}

// redirInput is what a statement's own redirections give it to read: a
// here-string or a heredoc.
func (cl *classifier) redirInput(st *syntax.Stmt, sc *scope) (input, bool) {
	r := stdinRedir(st.Redirs)
	if r == nil {
		return input{}, false
	}
	cfg := cl.cfg(sc)
	switch r.Op {
	case wordHdocOp:
		if a := cl.wordArg(cfg, r.Word); a.known {
			return input{text: a.val + "\n", known: true}, true
		}
	case hdocOp, dashHdocOp:
		if body, ok := cl.hdocText(cfg, r); ok {
			return input{text: body, known: true}, true
		}
	}
	return input{}, true
}

// hdocText is a heredoc's text; for <<- without the tabs bash strips from
// the start of each line it reads. With a quoted delimiter (<<'EOF') the
// lines are taken as they are: no expansion, and a backslash is itself.
func (cl *classifier) hdocText(cfg *expand.Config, r *syntax.Redirect) (string, bool) {
	w := r.Hdoc
	if r.Op == dashHdocOp && w != nil {
		w = stripTabs(w)
	}
	if quotedDelim(r.Word) {
		if w == nil {
			return "", true
		}
		var b strings.Builder
		for _, p := range w.Parts {
			lit, ok := p.(*syntax.Lit)
			if !ok {
				return cl.document(cfg, w)
			}
			b.WriteString(lit.Value)
		}
		return b.String(), true
	}
	return cl.document(cfg, w)
}

// quotedDelim reports a heredoc delimiter with any part quoted or escaped.
func quotedDelim(w *syntax.Word) bool {
	if w == nil {
		return false
	}
	for _, p := range w.Parts {
		switch x := p.(type) {
		case *syntax.SglQuoted, *syntax.DblQuoted:
			return true
		case *syntax.Lit:
			if strings.Contains(x.Value, `\`) {
				return true
			}
		}
	}
	return false
}

// stripTabs is a heredoc word without the tabs that start its lines (the
// parser keeps them in the text). A line that starts with an expansion
// keeps the tabs that expansion gives, as in bash.
func stripTabs(w *syntax.Word) *syntax.Word {
	c := *w
	c.Parts = make([]syntax.WordPart, len(w.Parts))
	start := true
	for i, p := range w.Parts {
		lit, ok := p.(*syntax.Lit)
		if !ok {
			c.Parts[i], start = p, false
			continue
		}
		var b strings.Builder
		for j := 0; j < len(lit.Value); j++ {
			ch := lit.Value[j]
			if start && ch == '\t' {
				continue
			}
			start = ch == '\n'
			b.WriteByte(ch)
		}
		l := *lit
		l.Value = b.String()
		c.Parts[i] = &l
	}
	return &c
}

// fdIs reports a redirection's file number n written as fd: bash reads
// 00< as 0<.
func fdIs(n *syntax.Lit, fd string) bool {
	return n != nil && isDigits(n.Value) && strings.TrimLeft(n.Value, "0") == strings.TrimLeft(fd, "0")
}

// stdinRedir is the redirection standard input comes from: the last one
// on file 0, as bash applies them left to right (ed <<< q < cmds reads
// cmds); nil for none.
func stdinRedir(rs []*syntax.Redirect) *syntax.Redirect {
	var in *syntax.Redirect
	for _, r := range rs {
		switch {
		case r.N != nil:
			if fdIs(r.N, "0") {
				in = r
			}
		case r.Op == rdrInOp || r.Op == syntax.RdrInOut || r.Op == syntax.DplIn || r.Op == hdocOp || r.Op == dashHdocOp || r.Op == wordHdocOp:
			in = r
		}
	}
	return in
}

// nullIn reports standard input from /dev/null, which holds nothing.
func nullIn(r *syntax.Redirect) bool {
	return r != nil && r.Op == rdrInOp && r.Word != nil && r.Word.Lit() == "/dev/null"
}

// givesIn reports redirections that give standard input other than
// /dev/null.
func givesIn(rs []*syntax.Redirect) bool {
	r := stdinRedir(rs)
	return r != nil && !nullIn(r)
}

// withUnseenIn judges f while the commands in it may get standard input
// the line does not show them (see unseenIn), when given is set.
func (cl *classifier) withUnseenIn(given bool, f func()) {
	if given {
		cl.unseenIn++
		defer func() { cl.unseenIn-- }()
	}
	f()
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
			a := cl.wordArg(cfg, r.Word)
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
			a := cl.wordArg(cfg, r.Word)
			if a.known && (a.val == "-" || isDigits(a.val)) {
				continue
			}
			writes = true
			cat = stricter(cat, cl.writeCat(a, sc))
		case syntax.RdrIn:
			a := cl.wordArg(cfg, r.Word)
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
	return cl.abs(v, sc.cwd), true
}

// maxParts is the most parts a path may have: each part of a path is
// looked up on disk, for every check made of it, and no program needs a
// path this deep.
const maxParts = 256

// abs is p made absolute against cwd (see pathEnv.abs), its parts counted
// as steps (see spend). A path of more than maxParts parts stops the walk,
// as too many steps do.
func (cl *classifier) abs(p, cwd string) string {
	n := strings.Count(p, "/") + strings.Count(p, `\`) + strings.Count(cwd, "/")
	if n > maxParts {
		panic(errTooDeep)
	}
	cl.spend(n)
	return cl.pe.abs(p, cwd)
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
	}
	if !cl.moving && cl.skillAt(abs, a.val) {
		return CatKyro
	}
	if cl.planWrite == planDir && cl.pe.projectKyroDir(abs) && !cl.linked {
		// mkdir -p .kyro makes an empty folder (or nothing, when it is
		// there): no file Kyro reads (kd-014: asked every time in Bypass).
		cl.countProjWrite(abs)
		return CatShell
	}
	if cl.ownAt(abs) {
		cl.ownHits++
		return CatKyro
	}
	if c := cl.reachCat(abs); c != "" {
		return c
	}
	cl.countProjWrite(abs)
	return CatShell
}

// reachCat judges what a change to abs (a write, its mode or owner)
// reaches beyond the project and the temp folders: through a link a copy
// the line makes keeps, it may be anywhere (see throughCopy); outside
// them, or in a settings file that runs code, it changes the system. ""
// for neither.
func (cl *classifier) reachCat(abs string) Category {
	switch {
	case cl.throughCopy(abs, true):
		return CatUnclear
	case cl.pe.outsideWrite(abs):
		return CatSystem
	case cl.pe.configFile(abs):
		cl.configHits++
		return CatSystem
	}
	return ""
}

// writeCount counts writes to paths in the project: all of them, and the
// plan files among them, which the review phases may still write.
type writeCount struct{ all, plans int }

// How a write counts toward the plan files (see planWrite).
const (
	planAsFile = iota
	planDir
	planNever
)

// countProjWrite counts a write to a path in the project; never one in
// Kyro's scratch folder (inside the project when that is the home folder).
// A write counts as a plan file's only while the line makes no link and
// the write itself copies none: a link there may lead to any file.
func (cl *classifier) countProjWrite(abs string) {
	if cl.pe.inside(abs) && !cl.pe.inScratch(abs) {
		cl.projWrites.all++
		if !cl.linked && cl.planWrite != planNever && cl.pe.planFile(abs, cl.planWrite == planDir) {
			cl.projWrites.plans++
		}
	}
}

// writesAs judges the writes f makes with planWrite set to how.
func (cl *classifier) writesAs(how int, f func()) {
	saved := cl.planWrite
	cl.planWrite = how
	defer func() { cl.planWrite = saved }()
	f()
}

// markProjWrite marks the last finding as a write to the project when the
// writes counted since were (deferred by the statement that made it).
func (cl *classifier) markProjWrite(before writeCount) {
	n := cl.projWrites
	if n.all > before.all && len(cl.out) > 0 {
		f := &cl.out[len(cl.out)-1]
		f.projWrite = true
		f.otherWrite = f.otherWrite || n.all-before.all > n.plans-before.plans
	}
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
	v := cl.wordArg(cl.cfg(sc), rest)
	switch {
	case !v.known:
		return CatUnclear
	case v.val == "":
		return CatShell
	case strings.HasPrefix(v.val, "/") && !strings.Contains(v.val[1:], "/") && !strings.ContainsAny(v.val, "*?["):
		// A new name at the top of the file system: refused to a user, a
		// stray file at most. One that exists, or may on a host, is judged
		// as written.
		if _, err := lstatPath(v.val); err != nil && !cl.pe.remote {
			return CatShell
		}
	}
	// The path it is when the variable is empty: judged, but not a certain
	// write to the project.
	pw := cl.projWrites
	c := cl.writeCat(v, sc)
	cl.projWrites = pw
	return c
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
			abs := cl.abs(c, sc.cwd)
			if cl.pe.secret(abs) {
				return true
			}
			if cl.pe.kyroSecretGlob(abs) {
				// The shell expands the wildcard: it can read Kyro's own
				// sign-ins or keys.
				cl.pe.kyroRead = true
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
// secret file. Every argument is looked at, so one of Kyro's own sign-ins
// after another secret is still seen (pathEnv.kyroRead).
func (cl *classifier) anySecret(base string, args []arg, sc *scope) bool {
	skip := secretSkipOpts[base]
	deep := recursiveRead(base, args)
	found := false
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
			found = true
		}
	}
	return found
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
// after a / or, on Windows, a \, lower-cased (macOS file systems ignore
// case).
func baseName(name string) string {
	if hostOS == "windows" {
		name = strings.ReplaceAll(name, `\`, "/") // C:\Windows\System32\taskkill.exe
	}
	return strings.ToLower(path.Base(name))
}
