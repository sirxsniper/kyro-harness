package permission

import (
	"strings"
)

// wrapSpec is how a wrapper reads its own options before the command it
// runs (as getopt with "+": they end at the first operand). flags are the
// short letters that take no value, valued those that take one (the rest
// of the word or the next word) and optional those whose value, if any, is
// the rest of the word; long maps each long option to whether it takes the
// next word as its value when written without "=".
type wrapSpec struct {
	flags, valued, optional string
	long                    map[string]bool
}

// wrapOptions reads a wrapper's options (see wrapSpec): each by its letter
// ("-p") or its long name in full ("--pid", also when cut short), and the
// words after them. A word Kyro cannot read ends the options, as the first
// operand (timeout "$secs" ...): the command after it is still judged, and
// one that is a list ("$@") leaves the command unknown. ok is false for an
// option the wrapper does not have, a long one cut short to more than one
// name, or an option without its value.
func (cl *classifier) wrapOptions(args []arg, s wrapSpec) (opts []opt, rest []arg, ok bool) {
	for i := 0; i < len(args); i++ {
		a := args[i]
		if !a.known {
			return opts, args[i:], true
		}
		v := a.val
		switch {
		case v == "--":
			return opts, args[i+1:], true
		case v == "-" || !strings.HasPrefix(v, "-"):
			return opts, args[i:], true
		case strings.HasPrefix(v, "--"):
			name, val, eq := strings.Cut(v, "=")
			full := longOpt(name, s.long)
			if full == "" {
				return nil, nil, false
			}
			o := opt{name: full}
			switch {
			case eq:
				o.val, o.has = arg{val: val, known: true, word: a.word}, true
			case s.long[full]:
				if i+1 == len(args) {
					return nil, nil, false
				}
				i++
				o.val, o.has = args[i], true
			}
			opts = append(opts, o)
			continue
		}
	letters:
		for j := 1; j < len(v); j++ {
			c := v[j]
			o := opt{name: "-" + v[j:j+1]}
			switch {
			case strings.IndexByte(s.flags, c) >= 0:
				opts = append(opts, o)
			case strings.IndexByte(s.valued, c) >= 0:
				switch {
				case j+1 < len(v):
					o.val, o.has = arg{val: v[j+1:], known: true, word: a.word}, true
				case i+1 < len(args):
					i++
					o.val, o.has = args[i], true
				default:
					return nil, nil, false
				}
				opts = append(opts, o)
				break letters
			case strings.IndexByte(s.optional, c) >= 0:
				if j+1 < len(v) {
					o.val, o.has = arg{val: v[j+1:], known: true, word: a.word}, true
				}
				opts = append(opts, o)
				break letters
			default:
				return nil, nil, false
			}
		}
	}
	return opts, nil, true
}

// longs makes a wrapSpec's long options: those in valued take the next word
// as their value, the rest take none (or, with "=", an optional one).
func longs(plain, valued string) map[string]bool {
	m := map[string]bool{}
	for _, n := range strings.Fields(plain) {
		m["--"+n] = false
	}
	for _, n := range strings.Fields(valued) {
		m["--"+n] = true
	}
	return m
}

var (
	niceOpts    = wrapSpec{valued: "n", long: longs("help version", "adjustment")}
	timeOpts    = wrapSpec{flags: "aplqvVh", valued: "fo", long: longs("append portability quiet verbose version help", "format output")}
	timeoutOpts = wrapSpec{flags: "fpv", valued: "ks", long: longs("foreground preserve-status verbose help version", "kill-after signal")}
	stdbufOpts  = wrapSpec{valued: "ioe", long: longs("help version", "input output error")}
	ioniceOpts  = wrapSpec{flags: "thV", valued: "cnpPu", long: longs("ignore help version", "class classdata pid pgid uid")}
	tasksetOpts = wrapSpec{flags: "apchV", long: longs("all-tasks pid cpu-list help version", "")}
	flockOpts   = wrapSpec{flags: "sexnoFuhV", valued: "wE",
		long: longs("shared exclusive unlock nonblock nb close no-fork fcntl verbose help version", "timeout wait conflict-exit-code")}
	chrtOpts = wrapSpec{flags: "abdefiormRpvhV", valued: "TPD",
		long: longs("all-tasks batch deadline ext fifo idle other rr reset-on-fork max pid verbose help version", "sched-runtime sched-period sched-deadline")}
	prlimitOpts = wrapSpec{flags: "hV", valued: "op", optional: "cdefilmnqrstuvxy",
		long: longs("core data nice fsize sigpending memlock rss nofile msgqueue rtprio stack cpu nproc as locks rttime noheadings raw verbose help version", "pid output")}
	numactlOpts = wrapSpec{flags: "albsHv", valued: "ipPwcNCm",
		long: longs("all localalloc balancing show hardware", "interleave preferred preferred-many weighted-interleave cpubind cpunodebind physcpubind membind")}
	cpulimitOpts = wrapSpec{flags: "vzibqkrmh", valued: "pelcsP",
		long: longs("verbose lazy include-children background quiet kill restore monitor-forks help", "pid exe path limit cpu signal")}
	xvfbOpts = wrapSpec{flags: "adhl", valued: "efnpsw",
		long: longs("auto-servernum auto-display help listen-tcp", "error-file auth-file server-num xauth-protocol server-args wait")}
	unshareOpts = wrapSpec{flags: "fhVmuinpCTUrc", valued: "RwSG",
		long: longs("mount uts ipc net pid user cgroup time fork kill-child mount-proc mount-binfmt map-auto map-root-user map-current-user keep-caps help version",
			"map-user map-group map-users map-groups propagation setgroups root wd setuid setgid monotonic boottime load-interp")}
	setprivOpts = wrapSpec{flags: "dhV",
		long: longs("dump nnp no-new-privs keep-groups clear-groups init-groups reset-env help version",
			"inh-caps ambient-caps bounding-set groups ruid euid rgid egid reuid regid securebits pdeathsig selinux-label apparmor-profile landlock-access landlock-rule seccomp-filter ptracer")}
	systemdRunOpts = wrapSpec{flags: "hrtPqGdSWv", valued: "HMEpu",
		long: longs("user system scope slice-inherit remain-after-exit send-sighup same-dir pty pipe shell quiet verbose collect ignore-failure on-timezone-change on-clock-change no-block wait no-ask-password help version",
			"unit property description slice service-type uid gid nice working-directory setenv json background on-active on-boot on-startup on-unit-active on-unit-inactive on-calendar timer-property path-property socket-property host machine expand-environment job-mode")}
	straceOpts = wrapSpec{flags: "AcCdDfFhiknqrtTvVwxyYzZ", valued: "abeEIoOpPsSuUX",
		long: longs("absolute-timestamps relative-timestamps syscall-times timestamps summary-only summary summary-wall-clock debug daemonize quiet silence silent decode-fds decode-pids follow-forks output-separately output-append-mode seccomp-bpf kill-on-exit stack-trace stack-traces successful-only failed-only no-abbrev instruction-pointer secontext tips help version",
			"columns detach-on summary-columns summary-sort-by summary-syscall-overhead trace trace-fds signal status env output attach trace-path string-limit user verbose abbrev raw read write fault inject interruptible const-print-style")}
	ltraceOpts = wrapSpec{flags: "bcCfhiLrStTV", valued: "aADeFlnopsuwx",
		long: longs("demangle help version no-signals no-plt", "align indent library output where config")}
	fakerootOpts = wrapSpec{flags: "uvh", valued: "lisb", long: longs("unknown-is-real version help", "lib faked fd-base")}
	nocacheOpts  = wrapSpec{flags: "h", valued: "n"}
	ifneOpts     = wrapSpec{flags: "n"}
	lckdoOpts    = wrapSpec{flags: "qw", valued: "W"}
	tiniOpts     = wrapSpec{flags: "hvwgls", valued: "ep", long: longs("version", "")}
	dumbInitOpts = wrapSpec{flags: "hvVc", valued: "r", long: longs("single-child verbose version help", "rewrite")}
	trickleOpts  = wrapSpec{flags: "hvVs", valued: "dunwtl"}
	timelimOpts  = wrapSpec{flags: "pq", valued: "SsTt"}
	daemonOpts   = wrapSpec{flags: "av", valued: "ceoElpu"}
	dtachOpts    = wrapSpec{flags: "Ezq", valued: "er"}
)

// runners judges the programs that run the command they are given with a
// setting of their own: a CPU set, a lock, a time, a sandbox, a proxy, a
// tracer. The command is judged as run there; one that acts on a running
// process instead runs nothing new. Options Kyro cannot follow, and those
// that make what the command sees differ from what Kyro judges (another
// root, its own expansion of the words), are unclear.
func (cl *classifier) runners(base string, args []arg, cx *cmdCtx) (result, bool) {
	unclear := result{cat: CatUnclear}
	run := func(rest []arg) result {
		r, _ := cl.inner(rest, 0, cx, true)
		return r
	}
	with := func(s wrapSpec) ([]opt, []arg, bool) { return cl.wrapOptions(args, s) }
	switch base {
	case "taskset":
		opts, rest, ok := with(tasksetOpts)
		if !ok {
			return unclear, true
		}
		if optHas(opts, "-p", "--pid", "-h", "--help", "-V", "--version") || len(rest) == 0 {
			return result{cat: CatShell}, true // the CPU set of a running process
		}
		return cl.afterOperand(rest, cx, cpuMask), true
	case "flock":
		opts, rest, ok := with(flockOpts)
		if !ok {
			return unclear, true
		}
		if optHas(opts, "-h", "--help", "-V", "--version") || len(rest) < 2 {
			return result{cat: CatShell}, true // a lock on an open file number
		}
		r := result{cat: cl.writeCat(rest[0], cx.sc)} // made when missing
		if c := rest[1]; c.known && (c.val == "-c" || c.val == "--command") {
			if len(rest) != 3 {
				return r, true // flock refuses it
			}
			if !rest[2].known {
				return unclear, true
			}
			cl.shellIn(rest[2].val, cx)
			return r, true
		}
		ir := run(rest[1:])
		ir.cat, ir.ro = stricter(ir.cat, r.cat), false
		return ir, true
	case "chrt":
		opts, rest, ok := with(chrtOpts)
		if !ok {
			return unclear, true
		}
		if optHas(opts, "-p", "--pid") {
			if len(rest) > 1 {
				return result{cat: CatSystem}, true // the scheduling of a running process
			}
			return result{cat: CatShell}, true
		}
		if optHas(opts, "-m", "--max", "-h", "--help", "-V", "--version") || len(rest) == 0 {
			return result{cat: CatShell}, true
		}
		if p := rest[0]; p.known && isDigits(p.val) {
			rest = rest[1:] // the priority, which newer chrt lets go unsaid
		}
		return run(rest), true
	case "prlimit":
		opts, rest, ok := with(prlimitOpts)
		if !ok {
			return unclear, true
		}
		if optHas(opts, "-p", "--pid") {
			for _, o := range opts {
				if o.has && o.name != "-p" && o.name != "--pid" && o.name != "-o" && o.name != "--output" {
					return result{cat: CatSystem}, true // the limits of a running process
				}
			}
			return result{cat: CatShell}, true
		}
		return run(rest), true
	case "numactl":
		_, rest, ok := with(numactlOpts)
		if !ok {
			return unclear, true // --file, --shm and the like act on shared memory
		}
		return run(rest), true
	case "cpulimit", "limitcpu":
		opts, rest, ok := with(cpulimitOpts)
		if !ok {
			return unclear, true
		}
		if optHas(opts, "-p", "--pid", "-e", "--exe", "-P", "--path", "-k", "--kill") {
			return result{cat: CatStop}, true // stops and starts running processes
		}
		return run(rest), true
	case "faketime":
		return cl.faketime(args, cx), true
	case "xvfb-run":
		opts, rest, ok := with(xvfbOpts)
		if !ok {
			return unclear, true
		}
		r := run(rest)
		for _, f := range optVals(opts, "-e", "--error-file", "-f", "--auth-file") {
			r.cat, r.ro = stricter(r.cat, cl.writeCat(f, cx.sc)), false
		}
		for _, s := range optVals(opts, "-s", "--server-args") {
			// The X server's own options that write files.
			if !s.known || strings.Contains(s.val, "-fbdir") || strings.Contains(s.val, "-logfile") {
				return unclear, true
			}
		}
		return r, true
	case "dbus-run-session":
		for i, a := range args {
			switch {
			case !a.known:
				return unclear, true
			case a.val == "--":
				return run(args[i+1:]), true
			case a.val == "--help" || a.val == "--version":
				return result{cat: CatShell}, true
			case strings.HasPrefix(a.val, "-"):
				return unclear, true // a config or a daemon of its own
			default:
				return run(args[i:]), true
			}
		}
		return result{cat: CatShell}, true
	case "run-this-one":
		// Kills the user's running copies of the command first.
		r, _ := cl.runners("run-one", args, cx)
		r.cat, r.ro = stricter(r.cat, CatStop), false
		return r, true
	case "catchsegv", "eatmydata", "run-one", "run-one-constantly", "keep-one-running", "run-one-until-success",
		"run-one-until-failure", "pgrphack", "fghack":
		rest := args
		if len(rest) > 0 && rest[0].known && rest[0].val == "--" {
			rest = rest[1:]
		}
		if len(rest) == 0 {
			return result{cat: CatShell}, true
		}
		if v := rest[0]; !v.known || strings.HasPrefix(v.val, "-") {
			if v.known && (v.val == "--help" || v.val == "--version" || v.val == "-h") {
				return result{cat: CatShell}, true
			}
			return unclear, true
		}
		return run(rest), true
	case "torsocks", "torify", "tsocks":
		return cl.torsocks(args, cx), true
	case "proxychains", "proxychains4":
		// proxychains reads its options by their second letter alone (-fx
		// is -f, and takes the next word as its file): only -q and -f
		// written so are followed.
		i := 0
		for i < len(args) && args[i].known && (args[i].val == "-q" || args[i].val == "-f") {
			if args[i].val == "-f" {
				i++
			}
			i++
		}
		if i < len(args) && args[i].known && strings.HasPrefix(args[i].val, "-") {
			return unclear, true
		}
		return run(args[min(i, len(args)):]), true
	case "unshare":
		opts, rest, ok := with(unshareOpts)
		if !ok {
			return unclear, true
		}
		for _, o := range opts {
			switch o.name {
			case "-R", "--root":
				return unclear, true // paths there are not these paths
			case "--load-interp":
				return unclear, true // a program that runs others of its kind
			case "--mount", "--uts", "--ipc", "--net", "--pid", "--user", "--cgroup", "--time":
				if o.has {
					return unclear, true // keeps the namespace on a file
				}
			}
		}
		c := cx
		for _, d := range optVals(opts, "-w", "--wd") {
			c = cl.inFolder(c, d)
		}
		if len(rest) == 0 {
			return cl.stdinCode(c, true), true // the user's shell
		}
		r, _ := cl.inner(rest, 0, c, true)
		return r, true
	case "setpriv":
		opts, rest, ok := with(setprivOpts)
		if !ok {
			return unclear, true
		}
		if len(rest) == 0 {
			return result{cat: CatShell}, true
		}
		if optHas(opts, "--reset-env") {
			return cl.freshEnv(func() result { return run(rest) }), true
		}
		return run(rest), true
	case "systemd-run":
		return cl.systemdRun(args, cx), true
	case "sg":
		return cl.sg(args, cx), true
	case "newgrp":
		return cl.stdinCode(cx, true), true // a new shell, reading standard input
	case "firejail":
		return cl.firejail(args, cx), true
	case "strace":
		return cl.tracer(args, cx, straceOpts, "--inject", "--fault"), true
	case "ltrace":
		return cl.tracer(args, cx, ltraceOpts, "-F", "--config"), true
	case "valgrind":
		return cl.valgrind(args, cx), true
	case "gdb":
		return cl.gdb(args, cx), true
	case "fakeroot":
		opts, rest, ok := with(fakerootOpts)
		if !ok || optHas(opts, "-l", "--lib", "--faked") {
			return unclear, true // a library or a daemon of its own
		}
		var r result
		if len(rest) == 0 {
			r = cl.stdinCode(cx, true) // the user's shell
		} else {
			r = run(rest)
		}
		for _, f := range optVals(opts, "-s") {
			r.cat, r.ro = stricter(r.cat, cl.writeCat(f, cx.sc)), false // where it saves the owners it faked
		}
		return r, true
	case "nocache":
		_, rest, ok := with(nocacheOpts)
		if !ok {
			return unclear, true
		}
		return run(rest), true
	case "ifne":
		_, rest, ok := with(ifneOpts)
		if !ok {
			return unclear, true
		}
		return run(rest), true
	case "lckdo":
		_, rest, ok := with(lckdoOpts)
		if !ok {
			return unclear, true
		}
		if len(rest) < 2 {
			return result{cat: CatShell}, true
		}
		r := run(rest[1:])
		r.cat, r.ro = stricter(r.cat, cl.writeCat(rest[0], cx.sc)), false
		return r, true
	case "tini", "dumb-init", "trickle", "timelimit":
		spec := map[string]wrapSpec{"tini": tiniOpts, "dumb-init": dumbInitOpts, "trickle": trickleOpts, "timelimit": timelimOpts}[base]
		opts, rest, ok := with(spec)
		if !ok {
			return unclear, true
		}
		if optHas(opts, "-h", "--help", "--version", "-V") || base == "tini" && optHas(opts, "-l") || len(rest) == 0 {
			return result{cat: CatShell}, true
		}
		return run(rest), true
	case "gosu", "su-exec":
		// gosu user command: the command, as that user.
		if len(args) == 0 || !args[0].known || strings.HasPrefix(args[0].val, "-") {
			if len(args) == 1 && anyArg(args, "--help", "-h", "--version", "-v") {
				return result{cat: CatShell}, true
			}
			return unclear, true
		}
		r := run(args[1:])
		r.cat, r.ro = stricter(r.cat, CatSystem), false
		return r, true
	case "daemonize":
		// daemonize [options] path [args]: the program runs in / unless -c
		// names a folder, writing the files -e, -o, -l and -p name.
		opts, rest, ok := with(daemonOpts)
		if !ok {
			return unclear, true
		}
		risk := CatShell
		for _, e := range optVals(opts, "-E") {
			if name, _, _ := strings.Cut(e.val, "="); !e.known || riskyVars[name] || codeVar(name) || startupVar(name) || contains(knownVars, name) {
				return unclear, true
			}
		}
		if optHas(opts, "-u") {
			risk = CatSystem
		}
		c := cl.inFolder(cx, arg{val: "/", known: true})
		for _, d := range optVals(opts, "-c") {
			c = cl.inFolder(cx, d)
		}
		for _, f := range optVals(opts, "-e", "-o", "-l", "-p") {
			risk = stricter(risk, cl.writeCat(f, cx.sc))
		}
		r, _ := cl.inner(rest, 0, c, false)
		r.cat = stricter(r.cat, risk)
		return r, true
	case "dtach":
		// dtach -c|-n|-N|-A socket [options] command: the command runs in a
		// session dtach makes at the socket; -a attaches to one. -p
		// pushes standard input into one, as typed.
		if len(args) == 0 || !args[0].known {
			return unclear, true
		}
		switch args[0].val {
		case "-a":
			return result{cat: CatShell}, true
		case "-c", "-n", "-N", "-A":
		default:
			if len(args) == 1 && anyArg(args, "--help", "-h", "--version", "-v") {
				return result{cat: CatShell}, true
			}
			return unclear, true
		}
		if len(args) < 2 {
			return result{cat: CatShell}, true
		}
		_, rest, ok := cl.wrapOptions(args[2:], dtachOpts)
		if !ok {
			return unclear, true
		}
		r := run(rest)
		r.cat, r.ro = stricter(r.cat, cl.writeCat(args[1], cx.sc)), false
		return r, true
	case "schedtool", "hwloc-bind", "rlwrap", "lockrun":
		// Their options and operands run up to the command in ways Kyro
		// does not follow.
		if len(args) == 1 && anyArg(args, "--help", "-h", "--version", "-V") {
			return result{cat: CatShell}, true
		}
		return unclear, true
	case "op", "doppler", "aws-vault":
		// op run, doppler run and aws-vault exec run the command with
		// secrets they fetch in its variables.
		if base != "aws-vault" && anyArg(args, "run") || base == "aws-vault" && anyArg(args, "exec") {
			return unclear, true
		}
	case "bwrap", "proot", "nsjail", "minijail0":
		// Each shows the command a file system of its own making, where
		// no path is what Kyro judges.
		if len(args) == 1 && anyArg(args, "--version", "--help", "-h", "-V") {
			return result{cat: CatShell, ro: true}, true
		}
		return unclear, true
	}
	return cl.launchers(base, args, cx)
}

// afterOperand judges the command after the one operand a wrapper reads
// before it (taskset's CPU mask, timeout's duration). When that word
// cannot be read it may be an option instead (timeout "$o" 5 cmd with
// o=-v), and the command starts later: each reading in which the words
// skipped look like such an operand (like) is judged too, and the
// strictest kept. An option after that word (timeout "$o" -s KILL 5 cmd)
// means it was an option too, and the wrapper's options go on past where
// Kyro reads them: unclear.
func (cl *classifier) afterOperand(rest []arg, cx *cmdCtx, like func(string) bool) result {
	if len(rest) > 0 && !rest[0].known {
		for k := 1; k < len(rest) && rest[k].known && (like(rest[k].val) || strings.HasPrefix(rest[k].val, "-")); k++ {
			if strings.HasPrefix(rest[k].val, "-") && !like(rest[k].val) {
				return result{cat: CatUnclear}
			}
		}
	}
	r, _ := cl.inner(rest, 1, cx, true)
	if len(rest) == 0 || rest[0].known {
		return r
	}
	for k := 1; k < len(rest) && rest[k].known && like(rest[k].val); k++ {
		s, _ := cl.inner(rest, k+1, cx, true)
		r = stricterReading(r, s)
	}
	return r
}

// stricterReading is the stricter of two readings of one command.
func stricterReading(a, b result) result {
	ro := a.ro && b.ro
	if rank(b.cat) > rank(a.cat) {
		a = b
	}
	a.ro = ro
	return a
}

// cpuMask reports a word taskset may read as a CPU mask or list (0x3,
// 0-3,5, 0-10:2).
func cpuMask(v string) bool {
	return v != "" && strings.Trim(v, "0123456789abcdefABCDEFxX,-:") == ""
}

// timeoutWord reports a word timeout may read as a duration (5, 1.5m, also
// -k's) or as -s's signal (KILL, SIGTERM, 9).
func timeoutWord(v string) bool {
	if v == "" {
		return false
	}
	if t := strings.TrimRight(v, "smhd"); len(v)-len(t) <= 1 && t != "" && strings.Trim(t, "0123456789.") == "" {
		return true
	}
	return strings.Trim(v, "ABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789+-") == "" && strings.ToUpper(v) == v
}

// freshEnv judges f while the variables Kyro knows the value of (KYRO_TMP,
// HOME, TMPDIR, PWD) do not hold it: the command runs with an environment
// a wrapper makes anew, so a shell it starts holds something else there.
func (cl *classifier) freshEnv(f func() result) result {
	if cl.changed == nil {
		cl.changed = map[string]bool{}
	}
	saved := map[string]bool{}
	for _, n := range knownVars {
		saved[n] = cl.changed[n]
		cl.changed[n] = true
	}
	defer func() {
		for n, v := range saved {
			cl.changed[n] = v
		}
	}()
	return f()
}

// faketime judges faketime [-m] [-f] [-p PID] [--exclude-monotonic]
// [--disable-shm] TIME command: it hands TIME to date inside single
// quotes on a shell line, so a quote in it runs more; --date-prog runs a
// program of its choosing.
func (cl *classifier) faketime(args []arg, cx *cmdCtx) result {
	i := 0
	for ; i < len(args); i++ {
		a := args[i]
		if !a.known {
			return result{cat: CatUnclear}
		}
		switch a.val {
		case "-m", "-f", "--exclude-monotonic", "--disable-shm":
			continue
		case "-p":
			i++
			continue
		case "-v", "--version", "-h", "-?", "--help":
			return result{cat: CatShell}
		case "--date-prog":
			return result{cat: CatUnclear}
		}
		break // the time
	}
	if i >= len(args) {
		return result{cat: CatShell}
	}
	if t := args[i]; !t.known || strings.Contains(t.val, "'") {
		return result{cat: CatUnclear}
	}
	r, _ := cl.inner(args, i+1, cx, true)
	return r
}

// torsocks judges torsocks [options] command: its options name the proxy
// and how to reach it; on, off and show only print, and --shell starts a
// shell reading standard input.
func (cl *classifier) torsocks(args []arg, cx *cmdCtx) result {
	for i := 0; i < len(args); i++ {
		a := args[i]
		if !a.known {
			return result{cat: CatUnclear}
		}
		switch a.val {
		case "on", "off", "show", "sh", "-h", "--help", "--version":
			return result{cat: CatShell}
		case "-u", "--user", "-p", "--pass", "-a", "--address", "-P", "--port":
			i++
		case "-i", "--isolate", "-d", "-q", "--quiet":
		case "--shell":
			return cl.stdinCode(cx, true)
		default:
			if strings.HasPrefix(a.val, "-") {
				return result{cat: CatUnclear}
			}
			r, _ := cl.inner(args, i, cx, true)
			return r
		}
	}
	return result{cat: CatShell}
}

// systemdRun judges systemd-run: as a service of the system manager the
// command runs as root; as one of the user's manager (--user) it runs in
// the home folder (or --working-directory, or here with --same-dir) with
// the manager's environment, and systemd expands $NAME and %x in its words
// by rules of its own. With --scope it runs here, as written. Another
// machine is somewhere else; unit properties, variables and a shell are
// not read.
func (cl *classifier) systemdRun(args []arg, cx *cmdCtx) result {
	opts, rest, ok := cl.wrapOptions(args, systemdRunOpts)
	switch {
	case !ok || optHas(opts, "-M", "--machine", "-p", "--property", "--timer-property", "--path-property", "--socket-property",
		"-E", "--setenv", "-S", "--shell"):
		return result{cat: CatUnclear}
	case optHas(opts, "-h", "--help", "--version"):
		return result{cat: CatShell}
	case optHas(opts, "-H", "--host"):
		return result{cat: CatLeave}
	case len(rest) == 0:
		return result{cat: CatShell} // systemd-run refuses it
	}
	risk := CatShell
	if !optHas(opts, "--user") || optHas(opts, "--uid", "--gid") {
		risk = CatSystem // the system manager runs it as root
	}
	if optHas(opts, "--scope") {
		r, _ := cl.inner(rest, 0, cx, false)
		r.cat = stricter(r.cat, risk)
		return r
	}
	for _, a := range rest {
		if !a.known || strings.ContainsAny(a.val, "$%") {
			return result{cat: CatUnclear}
		}
	}
	c, s := *cx, *cx.sc
	s.known = false
	c.sc = &s
	switch {
	case optHas(opts, "-d", "--same-dir"):
		c.sc = cx.sc
	default:
		for _, d := range optVals(opts, "--working-directory") {
			c = *cl.inFolder(cx, d)
		}
	}
	r := cl.freshEnv(func() result {
		r, _ := cl.inner(rest, 0, &c, false)
		return r
	})
	r.cat = stricter(r.cat, risk)
	return r
}

// sg judges sg [-] group [-c] command: sh -c runs the command string with
// the group, and with "-" an environment made anew.
func (cl *classifier) sg(args []arg, cx *cmdCtx) result {
	fresh := false
	if len(args) > 0 && args[0].known && args[0].val == "-" {
		fresh, args = true, args[1:]
	}
	if len(args) == 0 || !args[0].known {
		return result{cat: CatUnclear}
	}
	if strings.HasPrefix(args[0].val, "-") {
		return result{cat: CatShell} // sg refuses it
	}
	args = args[1:]
	if len(args) > 0 && args[0].known && args[0].val == "-c" {
		args = args[1:]
	}
	if len(args) == 0 {
		return cl.stdinCode(cx, true) // a new shell, reading standard input
	}
	if !args[0].known {
		return result{cat: CatUnclear}
	}
	judge := func() result {
		cl.shellIn(args[0].val, cx)
		return result{cat: CatShell}
	}
	if fresh {
		return cl.freshEnv(judge)
	}
	return judge()
}

// firejailPlain are the firejail options that only take something away
// from the command (the network, a device, part of the home folder) or
// name it: with these the command is judged as run here. Any other option
// may show it other files at these paths, or write, or join another
// sandbox.
var firejailPlain = set("--quiet", "--noprofile", "--private", "--private-tmp", "--private-dev", "--private-cache",
	"--nonewprivs", "--seccomp", "--nogroups", "--noroot", "--nosound", "--novideo", "--no3d", "--nodvd", "--notv",
	"--nou2f", "--noinput", "--ipc-namespace", "--machine-id", "--disable-mnt", "--nodbus", "--memory-deny-write-execute",
	"--restrict-namespaces", "--deterministic-exit-code", "--deterministic-shutdown")

// firejailValued are the firejail options of that kind written --name=value.
var firejailValued = set("--net", "--x11", "--whitelist", "--blacklist", "--read-only", "--noexec", "--tmpfs", "--timeout",
	"--name", "--cpu", "--nice", "--hostname", "--dns", "--protocol", "--seccomp", "--caps.drop", "--dbus-user",
	"--dbus-system", "--shell")

// firejail judges firejail [options] command (see firejailPlain); with no
// command it starts the user's shell.
func (cl *classifier) firejail(args []arg, cx *cmdCtx) result {
	for i, a := range args {
		if !a.known {
			return result{cat: CatUnclear}
		}
		v := a.val
		name, val, eq := strings.Cut(v, "=")
		switch {
		case v == "--":
			return cl.firejailRun(args[i+1:], cx)
		case !strings.HasPrefix(v, "-"):
			return cl.firejailRun(args[i:], cx)
		case v == "--version" || v == "--help":
			return result{cat: CatShell}
		case !eq && firejailPlain[v]:
		case eq && strings.HasPrefix(name, "--rlimit-"):
		case eq && firejailValued[name]:
			if name == "--shell" && val != "none" || name == "--net" && val != "none" || name == "--x11" && val != "none" && val != "xvfb" {
				return result{cat: CatUnclear}
			}
		default:
			return result{cat: CatUnclear}
		}
	}
	return cl.stdinCode(cx, true)
}

func (cl *classifier) firejailRun(rest []arg, cx *cmdCtx) result {
	if len(rest) == 0 {
		return cl.stdinCode(cx, true)
	}
	r, _ := cl.inner(rest, 0, cx, true)
	return r
}

// tracer judges strace and ltrace: the command they run and trace, and the
// file -o writes (or, starting with | or !, the command it is piped to).
// Attaching to a running process reads what it does, -u runs the command
// as another user, -E gives it variables, and the options in deny (fault
// injection, which can change what its system calls do; ltrace's own
// config) are not read.
func (cl *classifier) tracer(args []arg, cx *cmdCtx, s wrapSpec, deny ...string) result {
	opts, rest, ok := cl.wrapOptions(args, s)
	if !ok || optHas(opts, "-p", "--attach", "-E", "--env") || optHas(opts, deny...) {
		return result{cat: CatUnclear}
	}
	risk := CatShell
	for _, o := range opts {
		switch o.name {
		case "-o", "--output":
			if !o.val.known || strings.HasPrefix(o.val.val, "|") || strings.HasPrefix(o.val.val, "!") {
				return result{cat: CatUnclear}
			}
			risk = stricter(risk, cl.writeCat(o.val, cx.sc))
		case "-u", "--user":
			risk = stricter(risk, CatSystem)
		case "-e", "--trace":
			if !o.val.known || strings.Contains(o.val.val, "inject") || strings.Contains(o.val.val, "fault") {
				return result{cat: CatUnclear}
			}
		}
	}
	if optHas(opts, "-h", "--help", "-V", "--version") || len(rest) == 0 {
		return result{cat: risk}
	}
	r, _ := cl.inner(rest, 0, cx, risk == CatShell)
	r.cat = stricter(r.cat, risk)
	return r
}

// valgrind judges valgrind [options] program: its options are all one
// word (--name=value). The files its logs and outputs go to are writes
// (one with %, which valgrind fills in, is unclear); a log sent over the
// network leaves the machine; a debugger command, gdbserver or a debuginfo
// server is not read.
func (cl *classifier) valgrind(args []arg, cx *cmdCtx) result {
	risk := CatShell
	for i, a := range args {
		if !a.known {
			return result{cat: CatUnclear}
		}
		v := a.val
		name, val, _ := strings.Cut(v, "=")
		switch {
		case v == "--":
			continue
		case !strings.HasPrefix(v, "-"):
			r, _ := cl.inner(args, i, cx, risk == CatShell)
			r.cat = stricter(r.cat, risk)
			return r
		case v == "-q" || v == "-v" || v == "-d" || v == "-h" || v == "--help" || v == "--version":
		case name == "--log-file" || name == "--xml-file" || strings.HasSuffix(name, "-out-file") || strings.HasPrefix(name, "--xtree-") && strings.HasSuffix(name, "-file"):
			if strings.Contains(val, "%") {
				return result{cat: CatUnclear}
			}
			risk = stricter(risk, cl.writeCat(arg{val: val, known: true, word: a.word}, cx.sc))
		case name == "--log-socket" || name == "--xml-socket":
			risk = stricter(risk, CatLeave)
		case strings.HasPrefix(name, "--db-") || strings.HasPrefix(name, "--vgdb") || name == "--debuginfo-server" ||
			!strings.HasPrefix(v, "--"):
			return result{cat: CatUnclear}
		}
	}
	return result{cat: risk}
}

// gdbCommands are the gdb commands -ex may give that only run the program
// and show where it stopped.
var gdbCommands = set("run", "r", "bt", "backtrace", "where", "bt full", "backtrace full", "thread apply all bt",
	"thread apply all bt full", "thread apply all backtrace", "info registers", "info threads", "info frame", "info locals",
	"info args", "info sharedlibrary", "quit", "q", "kill", "continue", "c", "set pagination off", "set confirm off",
	"set print pretty on", "set width 0", "set height 0")

// gdb judges gdb --args program [arguments]: the program it runs, when the
// commands it is given (-ex) only run it and show where it stopped. Any
// other gdb command, a command file, standard input or an option Kyro does
// not know may do anything a debugger can, so it is unclear.
func (cl *classifier) gdb(args []arg, cx *cmdCtx) result {
	if len(args) == 1 && anyArg(args, "--version", "-v", "-version", "--help", "-h", "-help", "--configuration") {
		return result{cat: CatShell, ro: true}
	}
	for i := 0; i < len(args); i++ {
		a := args[i]
		if !a.known || !strings.HasPrefix(a.val, "-") {
			return result{cat: CatUnclear} // a program to debug, waiting for commands
		}
		switch strings.TrimPrefix(a.val, "-") {
		case "-args":
			if _, given, _ := cl.stdinText(cx); given {
				return result{cat: CatUnclear}
			}
			r, _ := cl.inner(args, i+1, cx, false)
			return r
		case "q", "quiet", "-quiet", "silent", "-silent", "batch", "-batch", "batch-silent", "-batch-silent", "nx", "-nx", "n",
			"nh", "return-child-result", "-return-child-result":
		case "ex", "-ex", "eval-command", "-eval-command":
			if i+1 == len(args) || !args[i+1].known || !gdbCommands[strings.Join(strings.Fields(args[i+1].val), " ")] {
				return result{cat: CatUnclear}
			}
			i++
		default:
			return result{cat: CatUnclear}
		}
	}
	return result{cat: CatUnclear} // a debugger waiting for commands
}
