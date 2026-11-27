package permission

import "strings"

var (
	setarchOpts = wrapSpec{flags: "hVv3BFILRSTXZ",
		long: longs("help version verbose 3gb 4gb uname-2.6 addr-no-randomize fdpic-funcptrs mmap-page-zero addr-compat-layout read-implies-exec 32bit short-inode whole-seconds sticky-timeouts list show", "")}
	inhibitOpts    = wrapSpec{flags: "h", long: longs("help version no-pager no-legend list no-ask-password", "what who why mode")}
	journalCatOpts = wrapSpec{flags: "h", valued: "tp", long: longs("help version", "identifier priority stderr-priority level-prefix namespace")}
	sshAgentOpts   = wrapSpec{flags: "cDdksT", valued: "aEOPt"}
	perfStatOpts   = wrapSpec{flags: "aABcdgijnqSTv", valued: "CDeGIMoprtx",
		long: longs("all-cpus no-aggr big-num scale detailed group no-inherit json-output null quiet sync transaction verbose append per-socket per-die per-core per-thread per-node metric-only metric-no-group metric-no-merge topdown smi-cost no-merge interval-clear summary no-csv-summary all-kernel all-user",
			"cpu delay event cgroup interval-print metrics output pid repeat tid field-separator filter interval-count timeout td-level log-fd for-each-cgroup")}
	perfRecordOpts = wrapSpec{flags: "abBdginNPqRsTvW", valued: "cCDeFGjkmoprtu", optional: "ISz",
		long: longs("all-cpus branch-any no-buildid data no-inherit no-samples no-buildid-cache period quiet raw-samples stat timestamp verbose weight phys-data sample-cpu no-bpf-event kernel-callchains user-callchains overwrite all-kernel all-user timestamp-filename timestamp-boundary switch-events strict-freq intr-regs snapshot compression-level",
			"count cpu delay event freq cgroup branch-filter clockid mmap-pages output pid realtime tid uid call-graph filter user-regs max-size affinity mmap-flush")}
	perfTraceOpts = wrapSpec{flags: "afsSTv", valued: "CeDFGimoptu",
		long: longs("all-cpus force summary with-summary time verbose no-inherit sched failure comm syscalls no-syscalls kernel-syscall-graph print-sample errno-summary",
			"cpu event expr delay pf cgroup input mmap-pages output pid tid uid duration call-graph max-stack min-stack max-events filter proc-map-timeout")}
	chpstOpts     = wrapSpec{flags: "vP012", valued: "uUbe/nlLmdofpcrt"}
	softlimitOpts = wrapSpec{valued: "madslfcoptr"}
	cgexecOpts    = wrapSpec{flags: "h", valued: "g", long: longs("sticky", "")}
	setlockOpts   = wrapSpec{flags: "nNxX"}
	rrRecordOpts  = wrapSpec{flags: "nhsbuwM", valued: "ciop", long: longs("no-syscall-buffer chaos always-switch force-syscall-buffer cpu-unbound wait mark-stdio asan tsan", "num-cpu-ticks ignore-signal output-trace-dir print-trace-dir bind-to-cpu")}
	heaptrackOpts = wrapSpec{flags: "rqhv", valued: "o", long: longs("record-only raw quiet help version", "output")}
	uftraceOpts   = wrapSpec{flags: "aek", valued: "FNDtdPTAR", long: longs("auto-args estimate-return kernel force no-libcall nest-libcall", "filter notrace depth time-filter data patch trigger argument retval")}
	sandboxOpts   = wrapSpec{valued: "fnpD"}
	entrOpts      = wrapSpec{flags: "acdnprsxz"}
	nqOpts        = wrapSpec{flags: "cq"}
	tspOpts       = wrapSpec{flags: "nEgfmdB", valued: "LDWN"}
	semOpts       = wrapSpec{flags: "u", valued: "j", long: longs("fg bg wait ungroup line-buffer", "id jobs semaphoretimeout st timeout")}
	watchexecOpts = wrapSpec{flags: "rcpqNnv", valued: "ewWifdso",
		long: longs("restart clear postpone quiet notify no-vcs-ignore no-project-ignore no-global-ignore no-default-ignore no-discover-ignore no-meta poll bell timings no-process-group stdin-quit",
			"exts watch watch-non-recursive ignore filter debounce delay-run signal stop-signal stop-timeout on-busy-update project-origin shell color ignore-file filter-file fs-events")}
)

// archWrappers are setarch under the name of the personality it sets.
var archWrappers = set("linux32", "linux64", "i386", "i486", "i586", "i686", "x86_64", "uname26", "ppc", "ppc32", "ppc64",
	"ppc64le", "s390", "s390x", "sparc", "sparc32", "sparc64", "mips", "mips32", "mips64", "parisc", "parisc32", "parisc64",
	"aarch64", "armv7l", "armv8l", "ia64")

// launchers judges more programs that run the command they are given (see
// runners): personality and session wrappers, profilers, daemontools'
// helpers, compiler wrappers, file watchers, job queues, the run and exec
// commands of project tools, and those that run shell strings of their
// own. Those whose command runs somewhere else (another sandbox, the host,
// a container) or that read commands Kyro cannot follow are unclear.
func (cl *classifier) launchers(base string, args []arg, cx *cmdCtx) (result, bool) {
	unclear := result{cat: CatUnclear}
	run := func(rest []arg) result {
		r, _ := cl.inner(rest, 0, cx, true)
		return r
	}
	with := func(s wrapSpec) ([]opt, []arg, bool) { return cl.wrapOptions(args, s) }
	if archWrappers[base] || base == "setarch" {
		unknown := false
		if base == "setarch" && len(args) > 0 {
			switch a := args[0]; {
			case !a.known:
				// The personality ("$(uname -m)"), or else one of setarch's
				// options, none of which takes a value: only "--" would
				// make the next word the command.
				unknown, args = true, args[1:]
			case !strings.HasPrefix(a.val, "-"):
				args = args[1:] // the personality
			}
		}
		opts, rest, ok := with(setarchOpts)
		switch {
		case !ok:
			return unclear, true
		case optHas(opts, "-h", "--help", "-V", "--version", "--list", "--show"):
			return result{cat: CatShell, ro: true}, true
		case len(rest) == 0:
			return cl.stdinCode(cx, true), true // a new shell, reading standard input
		case unknown:
			return stricterReading(run(rest), run(args)), true
		}
		return run(rest), true
	}
	switch base {
	case "systemd-inhibit", "systemd-cat":
		spec := inhibitOpts
		if base == "systemd-cat" {
			spec = journalCatOpts
		}
		_, rest, ok := with(spec)
		if !ok {
			return unclear, true
		}
		return run(rest), true
	case "ssh-agent":
		opts, rest, ok := with(sshAgentOpts)
		if !ok {
			return unclear, true
		}
		risk := CatShell
		if optHas(opts, "-k") {
			risk = CatStop // kills the running agent
		}
		for _, a := range optVals(opts, "-a") {
			risk = stricter(risk, cl.writeCat(a, cx.sc)) // its socket
		}
		r, _ := cl.inner(rest, 0, cx, false)
		r.cat = stricter(r.cat, risk)
		return r, true
	case "dbus-launch":
		return cl.dbusLaunch(args, cx), true
	case "perf":
		return cl.perf(args, cx), true
	case "chpst":
		opts, rest, ok := with(chpstOpts)
		if !ok || optHas(opts, "-/") {
			return unclear, true // another root, where paths are not these
		}
		risk := CatShell
		if optHas(opts, "-u") {
			risk = CatSystem // another user
		}
		for _, l := range optVals(opts, "-l", "-L") {
			risk = stricter(risk, cl.writeCat(l, cx.sc)) // a lock file, made when missing
		}
		judge := func() result { return run(rest) }
		var r result
		if optHas(opts, "-e") {
			r = cl.freshEnv(judge) // variables from the files in a folder
		} else {
			r = judge()
		}
		r.cat, r.ro = stricter(r.cat, risk), r.ro && risk == CatShell
		return r, true
	case "setuidgid", "envuidgid", "envdir", "setlock":
		// setuidgid account child, envuidgid account child, envdir dir
		// child, setlock [-nNxX] file child.
		rest := args
		if base == "setlock" {
			var ok bool
			if _, rest, ok = with(setlockOpts); !ok {
				return unclear, true
			}
		}
		if len(rest) == 0 || !rest[0].known || strings.HasPrefix(rest[0].val, "-") {
			return unclear, true
		}
		var r result
		switch base {
		case "envdir":
			r = cl.freshEnv(func() result { return run(rest[1:]) })
		default:
			r = run(rest[1:])
		}
		switch base {
		case "setuidgid":
			r.cat, r.ro = stricter(r.cat, CatSystem), false
		case "setlock":
			r.cat, r.ro = stricter(r.cat, cl.writeCat(rest[0], cx.sc)), false
		}
		return r, true
	case "softlimit", "cgexec", "sandbox-exec":
		spec := softlimitOpts
		switch base {
		case "cgexec":
			spec = cgexecOpts
		case "sandbox-exec":
			spec = sandboxOpts
		}
		_, rest, ok := with(spec)
		if !ok {
			return unclear, true
		}
		return run(rest), true
	case "rr":
		return cl.rr(args, cx), true
	case "heaptrack":
		opts, rest, ok := with(heaptrackOpts)
		switch {
		case !ok || optHas(opts, "-p", "--pid", "-d", "--debug"):
			return unclear, true // attaching to a process, or under gdb
		case optHas(opts, "-h", "--help", "-v", "--version") || len(rest) == 0:
			return result{cat: CatShell}, true
		}
		out := optVals(opts, "-o", "--output")
		if len(out) == 0 {
			out = []arg{{val: "heaptrack.out", known: true}} // heaptrack.<program>.<pid>.zst here
		}
		r, _ := cl.inner(rest, 0, cx, false)
		for _, o := range out {
			r.cat = stricter(r.cat, cl.writeCat(o, cx.sc))
		}
		return r, true
	case "uftrace":
		rest, record := args, false
		if len(rest) > 0 && rest[0].known && (rest[0].val == "record" || rest[0].val == "live") {
			record, rest = rest[0].val == "record", rest[1:]
		}
		opts, cmd, ok := cl.wrapOptions(rest, uftraceOpts)
		if !ok {
			return unclear, true
		}
		out := optVals(opts, "-d", "--data")
		if record && len(out) == 0 {
			out = []arg{{val: "uftrace.data", known: true}}
		}
		r, _ := cl.inner(cmd, 0, cx, false)
		for _, o := range out {
			r.cat = stricter(r.cat, cl.writeCat(o, cx.sc))
		}
		return r, true
	case "ccache", "sccache", "distcc", "icecc":
		// The compiler they run; distcc and icecc may send it to other
		// machines.
		if len(args) == 0 || args[0].known && strings.HasPrefix(args[0].val, "-") {
			return result{cat: CatShell}, true // their own settings and statistics
		}
		r, _ := cl.inner(args, 0, cx, false)
		if base == "distcc" || base == "icecc" {
			r.cat = stricter(r.cat, CatLeave)
		}
		return r, true
	case "arch":
		return cl.arch(args, cx), true
	case "entr":
		opts, rest, ok := with(entrOpts)
		if !ok {
			return unclear, true
		}
		if len(rest) == 0 {
			return result{cat: CatShell}, true
		}
		if optHas(opts, "-s") {
			// The first word is shell code, run by $SHELL.
			if !rest[0].known {
				return unclear, true
			}
			cl.shellIn(rest[0].val, cx)
			return result{cat: CatShell}, true
		}
		// /_ is the file that changed.
		words := append([]arg(nil), rest...)
		for i, a := range words {
			if a.known && a.val == "/_" {
				words[i] = arg{word: a.word}
			}
		}
		return run(words), true
	case "watchexec":
		// The command words are run through a shell, by default joined
		// with spaces. -c and --poll take a value only when it follows
		// in the same word or the next word is not an option.
		opts, rest, ok := with(watchexecOpts)
		if !ok || !plainWords(rest) {
			return unclear, true
		}
		for i, a := range args[:len(args)-len(rest)] {
			v := a.val
			if (v == "--clear" || v == "--poll" || len(v) > 1 && v[0] == '-' && v[1] != '-' && v[len(v)-1] == 'c') &&
				i+1 < len(args) && !strings.HasPrefix(args[i+1].val, "-") {
				return unclear, true
			}
		}
		for _, s := range optVals(opts, "--shell") {
			if !s.known || s.val != "none" && s.val != "sh" && s.val != "bash" {
				return unclear, true
			}
		}
		r, _ := cl.inner(rest, 0, cx, false)
		return r, true
	case "nq":
		_, rest, ok := with(nqOpts)
		if !ok {
			if len(args) > 0 && anyArg(args[:1], "-w", "-t") {
				return result{cat: CatShell}, true // waits for, or shows, earlier jobs
			}
			return unclear, true
		}
		r, _ := cl.inner(rest, 0, cx, false)
		return r, true
	case "tsp":
		_, rest, ok := with(tspOpts)
		if ok {
			r, _ := cl.inner(rest, 0, cx, false)
			return r, true
		}
		// Managing the queue: list it, show, wait for or remove a job, or
		// kill a job or the server (-k, -K, -T), which stops processes.
		if a := args[0]; len(args) <= 2 && a.known && len(a.val) == 2 && a.val[0] == '-' && strings.IndexByte("lStcopisrwuCKkTVh", a.val[1]) >= 0 &&
			(len(args) == 1 || args[1].known && isDigits(args[1].val)) {
			if strings.IndexByte("kKT", a.val[1]) >= 0 {
				return result{cat: CatStop}, true
			}
			return result{cat: CatShell}, true
		}
		return unclear, true
	case "sem":
		// GNU parallel's semaphore: runs its words as a shell line.
		_, rest, ok := with(semOpts)
		if !ok {
			return unclear, true
		}
		if len(rest) == 0 {
			return result{cat: CatShell}, true
		}
		var parts []string
		for _, a := range rest {
			if !a.known {
				return unclear, true
			}
			parts = append(parts, a.val)
		}
		cl.shellIn(strings.Join(parts, " "), cx)
		return result{cat: CatShell}, true
	case "pee":
		// Each word is a shell command reading what pee reads.
		c := *cx
		c.piped = true
		for _, a := range args {
			switch {
			case !a.known:
				return unclear, true
			case strings.HasPrefix(a.val, "--"):
				if !contains([]string{"--ignore-sigpipe", "--no-ignore-sigpipe", "--ignore-write-errors", "--no-ignore-write-errors"}, a.val) {
					return unclear, true
				}
			default:
				cl.shellIn(a.val, &c)
			}
		}
		return result{cat: CatShell}, true
	case "mispipe":
		// mispipe "a" "b": a | b, both shell commands.
		if len(args) != 2 || !allKnown(args) {
			return unclear, true
		}
		cl.shellIn(args[0].val, cx)
		c := *cx
		c.piped, c.in = true, nil
		cl.shellIn(args[1].val, &c)
		return result{cat: CatShell}, true
	case "hyperfine":
		return cl.hyperfine(args, cx), true
	case "nix-shell":
		return cl.nixShell(args, cx), true
	case "xcrun":
		return cl.xcrun(args, cx), true
	case "fd", "fdfind":
		return cl.fdExec(args, cx)
	case "at", "batch":
		// A job for later, read from standard input (or -f's file), run
		// by atd in this folder.
		if anyArg(args, "-l", "-r", "-d", "-c", "-V") {
			return result{cat: CatShell}, true
		}
		if anyArg(args, "-f") {
			return unclear, true
		}
		r := cl.stdinCode(cx, true)
		r.cat = stricter(r.cat, CatSystem)
		return r, true
	case "nodemon":
		return cl.nodemon(args, cx), true
	case "concurrently":
		return cl.concurrently(args, cx), true
	case "env-cmd":
		return cl.envCmd(args, cx), true
	case "capsh", "start-stop-daemon":
		// capsh runs bash with the words after -- under capabilities of
		// its own choosing; start-stop-daemon starts daemons as root.
		if base == "capsh" && !anyArg(args, "--", "==") {
			return result{cat: CatShell}, true
		}
		return unclear, true
	case "expect", "flatpak-spawn", "distrobox", "distrobox-enter", "toolbox":
		// expect runs what its script spawns; the others run the command
		// on the host or in a container, where paths are not these.
		if len(args) == 1 && anyArg(args, "--version", "--help", "-h", "-v", "-V", "list", "ls") {
			return result{cat: CatShell, ro: true}, true
		}
		return unclear, true
	}
	return cl.toolRun(base, args, cx)
}

// plainWords reports known words that hold nothing a shell reads
// specially, so joined with spaces and run through a shell they run as
// they are; the first is not an assignment.
func plainWords(args []arg) bool {
	for i, a := range args {
		if !a.known || a.val == "" || strings.ContainsAny(a.val, " \t\n'\"\\$`;&|<>()*?[]{}~#!") || i == 0 && strings.Contains(a.val, "=") {
			return false
		}
	}
	return true
}

// dbusLaunch judges dbus-launch [options] [program [args]]: it reads its
// options by their full names, and the first other word is the program.
// A configuration of its own makes a bus that may run anything.
func (cl *classifier) dbusLaunch(args []arg, cx *cmdCtx) result {
	for i := 0; i < len(args); i++ {
		a := args[i]
		if !a.known {
			return result{cat: CatUnclear}
		}
		switch v := a.val; {
		case v == "--version" || v == "--help":
			return result{cat: CatShell, ro: true}
		case v == "-s" || v == "-c" || v == "--sh-syntax" || v == "--csh-syntax" || v == "--auto-syntax" || v == "--binary-syntax" ||
			v == "--close-stderr" || v == "--exit-with-session" || v == "--exit-with-x11" || strings.HasPrefix(v, "--autolaunch="):
		case v == "--autolaunch":
			i++
		case strings.HasPrefix(v, "-"):
			return result{cat: CatUnclear}
		default:
			r, _ := cl.inner(args, i, cx, false)
			return r
		}
	}
	return result{cat: CatShell}
}

// perf judges perf stat, record and trace: the command they run and
// measure, and the file they write (record's perf.data here by default).
// Attaching to running processes, and the commands (--pre, --post) or
// control files of options Kyro does not read, are unclear; so are the
// other subcommands that run a command (ftrace, sched record, script
// record, stat record, trace record and the like).
func (cl *classifier) perf(args []arg, cx *cmdCtx) result {
	unclear := result{cat: CatUnclear}
	i := 0
	for i < len(args) && args[i].known && contains([]string{"-P", "--no-pager", "-p", "--paginate"}, args[i].val) {
		i++
	}
	if i == len(args) {
		return result{cat: CatShell}
	}
	if !args[i].known {
		return unclear
	}
	sub, rest := args[i].val, args[i+1:]
	var spec wrapSpec
	switch sub {
	case "stat":
		spec = perfStatOpts
	case "record":
		spec = perfRecordOpts
	case "trace":
		spec = perfTraceOpts
	case "ftrace":
		return unclear
	case "sched", "mem", "c2c", "kmem", "lock", "kwork", "kvm", "timechart", "script":
		if anyArg(rest, "record", "-s", "--script", "-g", "--gen-script") {
			return unclear
		}
		return result{cat: CatShell}
	case "--version", "--help", "-v", "-h", "version", "help":
		return result{cat: CatShell, ro: true}
	default:
		if strings.HasPrefix(sub, "-") {
			return unclear
		}
		return result{cat: CatShell}
	}
	opts, cmd, ok := cl.wrapOptions(rest, spec)
	if !ok || optHas(opts, "-p", "--pid", "-t", "--tid") {
		return unclear
	}
	if sub != "record" && len(cmd) > 0 && cmd[0].known && (cmd[0].val == "record" || cmd[0].val == "report") {
		return unclear // perf stat record and perf trace record, with options of their own
	}
	risk := CatShell
	out := optVals(opts, "-o", "--output")
	if sub == "record" && len(out) == 0 {
		out = []arg{{val: "perf.data", known: true}}
	}
	for _, o := range out {
		risk = stricter(risk, cl.writeCat(o, cx.sc))
	}
	r, _ := cl.inner(cmd, 0, cx, false)
	r.cat = stricter(r.cat, risk)
	return r
}

// rr judges rr record (also rr with a program, which records it): the
// program it runs, and the trace folder -o names. Replaying runs a
// debugger reading commands; --setuid-sudo and -v (variables) are not
// read.
func (cl *classifier) rr(args []arg, cx *cmdCtx) result {
	if len(args) == 0 || !args[0].known {
		return result{cat: CatUnclear}
	}
	rest := args
	switch v := args[0].val; v {
	case "record":
		rest = args[1:]
	case "replay", "rerun":
		return result{cat: CatUnclear}
	case "dump", "ps", "sources", "pack", "buildid", "cpufeatures", "traceinfo", "help", "--help", "-h", "--version":
		return result{cat: CatShell}
	default:
		if strings.HasPrefix(v, "-") {
			return result{cat: CatUnclear}
		}
	}
	opts, cmd, ok := cl.wrapOptions(rest, rrRecordOpts)
	if !ok {
		return result{cat: CatUnclear}
	}
	r, _ := cl.inner(cmd, 0, cx, false)
	for _, o := range optVals(opts, "-o", "--output-trace-dir") {
		r.cat = stricter(r.cat, cl.writeCat(o, cx.sc))
	}
	return r
}

// arch judges macOS arch [-arch_name | -arch name]... [-c] [-d name]
// [-e name=value] program: the program it runs; options that change its
// variables are not read. With no words it prints the machine's type.
func (cl *classifier) arch(args []arg, cx *cmdCtx) result {
	if len(args) == 0 {
		return result{cat: CatShell, ro: true}
	}
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case !a.known:
			return result{cat: CatUnclear}
		case a.val == "-arch":
			i++
		case a.val == "-c" || a.val == "-d" || a.val == "-e":
			return result{cat: CatUnclear}
		case a.val == "-h" || a.val == "--help":
			return result{cat: CatShell, ro: true}
		case strings.HasPrefix(a.val, "-"):
			// an architecture: -x86_64, -arm64, -32, -64
		default:
			r, _ := cl.inner(args, i, cx, true)
			return r
		}
	}
	return result{cat: CatShell}
}

// hyperfine judges hyperfine: each command it times, and those of
// --prepare, --setup, --cleanup, --conclude and --reference, is a shell
// line (or, with -N, words with no shell); the files its exports and
// --output write. Parameters, which it puts into the commands itself,
// and options Kyro does not know are unclear.
func (cl *classifier) hyperfine(args []arg, cx *cmdCtx) result {
	unclear := result{cat: CatUnclear}
	risk := CatShell
	var cmds []arg
	noShell := false
	valued := set("-w", "--warmup", "-m", "--min-runs", "-M", "--max-runs", "-r", "--runs", "--style", "--sort", "-u",
		"--time-unit", "-n", "--command-name", "--min-benchmarking-time")
	code := set("-s", "--setup", "-p", "--prepare", "-c", "--cleanup", "--conclude", "--reference")
	writes := set("--export-asciidoc", "--export-csv", "--export-json", "--export-markdown", "--export-orgmode")
	end := false
	for i := 0; i < len(args); i++ {
		a := args[i]
		if !a.known {
			if !end && cl.mayBeOption(a) {
				return unclear
			}
			return unclear // a command nobody can read
		}
		v := a.val
		if end || !strings.HasPrefix(v, "-") || v == "-" {
			cmds = append(cmds, a)
			continue
		}
		name, val, eq := strings.Cut(v, "=")
		if !strings.HasPrefix(v, "--") && len(v) > 2 {
			name, val, eq = v[:2], v[2:], true // -w3
		}
		value := func() (arg, bool) {
			if eq {
				return arg{val: val, known: true, word: a.word}, true
			}
			if i+1 < len(args) {
				i++
				return args[i], true
			}
			return arg{}, false
		}
		switch {
		case v == "--":
			end = true
		case !eq && (name == "-N" || name == "-i" || name == "--ignore-failure" || name == "--show-output" || name == "-h" ||
			name == "--help" || name == "-V" || name == "--version"):
			noShell = noShell || name == "-N"
		case valued[name]:
			if _, ok := value(); !ok {
				return result{cat: CatShell}
			}
		case code[name]:
			c, ok := value()
			if !ok || !c.known {
				return unclear
			}
			cmds = append(cmds, c)
		case writes[name]:
			f, ok := value()
			if !ok {
				return result{cat: CatShell}
			}
			risk = stricter(risk, cl.writeCat(f, cx.sc))
		case name == "--output":
			f, ok := value()
			if !ok || !f.known {
				return unclear
			}
			if f.val != "null" && f.val != "pipe" && f.val != "inherit" {
				risk = stricter(risk, cl.writeCat(f, cx.sc))
			}
		case name == "-S" || name == "--shell":
			sh, ok := value()
			if !ok || !sh.known {
				return unclear
			}
			switch sh.val {
			case "none":
				noShell = true
			case "sh", "bash", "dash", "zsh", "/bin/sh", "/bin/bash":
			default:
				return unclear
			}
		default:
			// --input feeds the commands a file; -L and -P put values
			// into them.
			return unclear
		}
	}
	for _, c := range cmds {
		if noShell && strings.ContainsAny(c.val, "$`*?[~{;|&<>()\\") {
			return unclear // split into words with no expansion
		}
		cl.shellIn(c.val, cx)
	}
	return result{cat: risk}
}

// nixShell judges nix-shell: --run and --command give a shell line, run
// in bash after the shell's own set-up code, with the variables the shell
// file gives; with neither it starts that shell, reading standard input.
func (cl *classifier) nixShell(args []arg, cx *cmdCtx) result {
	var code []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if !a.known {
			if cl.mayBeOption(a) {
				return result{cat: CatUnclear}
			}
			continue
		}
		if a.val == "--run" || a.val == "--command" {
			if i+1 == len(args) || !args[i+1].known {
				return result{cat: CatUnclear}
			}
			i++
			code = append(code, args[i].val)
		}
	}
	c := *cx
	c.shellInit = true
	return cl.freshEnv(func() result {
		if len(code) == 0 {
			return cl.stdinCode(&c, true)
		}
		for _, s := range code {
			cl.shellIn(s, &c)
		}
		return result{cat: CatShell}
	})
}

// xcrun judges macOS xcrun [options] tool [args]: the tool it finds and
// runs; -f and --show-sdk-path and the like only print.
func (cl *classifier) xcrun(args []arg, cx *cmdCtx) result {
	i := 0
	for ; i < len(args) && args[i].known && strings.HasPrefix(args[i].val, "-"); i++ {
		switch v := strings.TrimLeft(args[i].val, "-"); {
		case v == "sdk" || v == "toolchain":
			i++
		case v == "l" || v == "log" || v == "n" || v == "no-cache" || v == "k" || v == "kill-cache" || v == "v" ||
			v == "verbose" || v == "r" || v == "run":
		case v == "f" || v == "find" || v == "h" || v == "help" || v == "version" || strings.HasPrefix(v, "show-"):
			return result{cat: CatShell, ro: true}
		default:
			return result{cat: CatUnclear}
		}
	}
	r, _ := cl.inner(args, i, cx, false)
	return r
}

// fdLetters are fd's short options that take a value (the rest of the
// word or the next one).
const fdLetters = "dteESjco"

// fdExec judges fd -x and -X (--exec, --exec-batch): the words up to ";"
// are a command run for the paths fd finds, in this folder (or
// --base-directory's), with each placeholder ({}, {/}, {.} and the like)
// a path, or the path after the words when none is given.
func (cl *classifier) fdExec(args []arg, cx *cmdCtx) (result, bool) {
	unclear := result{cat: CatUnclear}
	c := cx
	var cmds [][]arg
	for i := 0; i < len(args); i++ {
		a := args[i]
		if !a.known {
			continue
		}
		v := a.val
		switch {
		case v == "-x" || v == "--exec" || v == "-X" || v == "--exec-batch":
			j := i + 1
			for j < len(args) && !(args[j].known && args[j].val == ";") {
				j++
			}
			cmds = append(cmds, args[i+1:j])
			i = j
		case v == "--base-directory" && i+1 < len(args):
			i++
			c = cl.inFolder(cx, args[i])
		case strings.HasPrefix(v, "--exec") || strings.HasPrefix(v, "--base-directory="):
			return unclear, true
		case len(v) > 1 && v[0] == '-' && v[1] != '-':
			for j := 1; j < len(v); j++ {
				if v[j] == 'x' || v[j] == 'X' {
					return unclear, true // -x inside a cluster
				}
				if strings.IndexByte(fdLetters, v[j]) >= 0 {
					if j+1 == len(v) {
						i++
					}
					break
				}
			}
		}
	}
	if len(cmds) == 0 {
		return result{}, false
	}
	r := result{cat: CatShell}
	for _, cmd := range cmds {
		if len(cmd) == 0 {
			continue
		}
		words, placed := make([]arg, 0, len(cmd)+1), false
		for _, w := range cmd {
			if w.known && (strings.Contains(w.val, "{}") || strings.Contains(w.val, "{/}") || strings.Contains(w.val, "{//}") ||
				strings.Contains(w.val, "{.}") || strings.Contains(w.val, "{/.}")) {
				words, placed = append(words, arg{word: w.word}), true
				continue
			}
			words = append(words, w)
		}
		if !placed {
			words = append(words, arg{})
		}
		ir, _ := cl.inner(words, 0, c, false)
		r.cat = stricter(r.cat, ir.cat)
	}
	return r, true
}

// nodemon judges nodemon: --exec (-x) gives a shell line it runs, in the
// folder --cwd names; a configuration file Kyro does not read is unclear.
func (cl *classifier) nodemon(args []arg, cx *cmdCtx) result {
	c := cx
	var code []arg
	for i := 0; i < len(args); i++ {
		a := args[i]
		if !a.known {
			continue
		}
		name, val, eq := strings.Cut(a.val, "=")
		next := func() (arg, bool) {
			if eq {
				return arg{val: val, known: true, word: a.word}, true
			}
			if i+1 < len(args) {
				i++
				return args[i], true
			}
			return arg{}, false
		}
		switch name {
		case "--":
			i = len(args)
		case "-x", "--exec":
			v, ok := next()
			if !ok || !v.known {
				return result{cat: CatUnclear}
			}
			code = append(code, v)
		case "--cwd":
			if d, ok := next(); ok {
				c = cl.inFolder(cx, d)
			}
		case "--config":
			return result{cat: CatUnclear}
		}
	}
	for _, s := range code {
		cl.shellIn(s.val, c)
	}
	return result{cat: CatShell}
}

// concurrentlyValued are concurrently's options that take the next word.
var concurrentlyValued = set("-n", "--names", "-c", "--prefix-colors", "-p", "--prefix", "-l", "--prefix-length", "-t",
	"--timestamp-format", "--default-input-target", "-s", "--success", "--restart-tries", "--restart-after", "-m",
	"--max-processes", "--name-separator", "--kill-signal", "--hide", "--pad-prefix")

// concurrently judges concurrently [options] command...: each command is a
// shell line. Arguments passed into the commands (-P) are unclear.
func (cl *classifier) concurrently(args []arg, cx *cmdCtx) result {
	end := false
	for i := 0; i < len(args); i++ {
		a := args[i]
		if !a.known {
			return result{cat: CatUnclear}
		}
		v := a.val
		name, _, eq := strings.Cut(v, "=")
		switch {
		case end || !strings.HasPrefix(v, "-"):
			cl.shellIn(v, cx)
		case v == "--":
			end = true
		case concurrentlyValued[name]:
			if !eq {
				i++
			}
		case v == "-k" || v == "--kill-others" || v == "--kill-others-on-fail" || v == "-r" || v == "--raw" ||
			v == "--no-color" || v == "-g" || v == "--group" || v == "--timings" || v == "-i" || v == "--handle-input" ||
			v == "-h" || v == "--help" || v == "-v" || v == "-V" || v == "--version":
		default:
			return result{cat: CatUnclear}
		}
	}
	return result{cat: CatShell}
}

// envCmd judges env-cmd [options] [--] command: the command, with the
// variables its file gives it (a secret file is read); --use-shell runs
// the words through a shell, and -x puts the file's values into them.
func (cl *classifier) envCmd(args []arg, cx *cmdCtx) result {
	risk, shell := CatShell, false
	i := 0
loop:
	for ; i < len(args); i++ {
		a := args[i]
		if !a.known {
			return result{cat: CatUnclear}
		}
		switch v := a.val; {
		case v == "--":
			i++
			break loop
		case v == "-f" || v == "--file" || v == "-r" || v == "--rc-file":
			if i+1 < len(args) {
				i++
				if cl.secretArg(args[i], cx.sc) {
					risk = CatSecrets
				}
			}
		case v == "-e" || v == "--environments":
			i++
		case v == "--use-shell":
			shell = true
		case v == "--fallback" || v == "--no-override" || v == "--silent" || v == "--verbose" || v == "--recursive":
		case !strings.HasPrefix(v, "-"):
			break loop
		default:
			return result{cat: CatUnclear} // -x and options Kyro does not know
		}
	}
	cmd := args[min(i, len(args)):]
	r := cl.freshEnv(func() result {
		if shell {
			var parts []string
			for _, a := range cmd {
				if !a.known {
					return result{cat: CatUnclear}
				}
				parts = append(parts, a.val)
			}
			cl.shellIn(strings.Join(parts, " "), cx)
			return result{cat: CatShell}
		}
		r, _ := cl.inner(cmd, 0, cx, false)
		return r
	})
	r.cat = stricter(r.cat, risk)
	return r
}
