package permission

import "strings"

// verbSpec is how a project tool reads the subcommand that runs a command
// in the project's environment (uv run, poetry run, bundle exec): the
// tool's own options before the subcommand (global) and after it (own),
// the options that move the command to another folder (dirs) or load
// variables (env), those Kyro does not follow (deny), and whether the
// tool joins the words and runs them through a shell (shell, or only with
// one of shellOpts).
type verbSpec struct {
	verbs       []string
	global, own wrapSpec
	dirs, env   []string
	deny        []string
	shellOpts   []string
	shell       bool
}

var toolVerbs = map[string]verbSpec{
	"uv": {verbs: []string{"run"},
		global: wrapSpec{flags: "qvn", long: longs("quiet verbose no-cache native-tls offline no-progress no-config managed-python no-managed-python no-python-downloads preview no-preview isolated",
			"cache-dir color config-file directory project python-preference allow-insecure-host")},
		own: wrapSpec{flags: "qvnmsU", valued: "pfPC",
			long: longs("quiet verbose no-cache native-tls offline no-progress no-config isolated frozen locked no-sync all-extras no-dev dev only-dev no-default-groups all-groups exact inexact module script gui-script no-project upgrade reinstall compile-bytecode no-build-isolation no-build no-binary active no-active no-editable all-packages no-env-file no-python-downloads managed-python no-managed-python preview no-preview no-sources refresh",
				"with with-requirements with-editable python extra no-extra group only-group no-group package env-file directory project index index-url default-index extra-index-url find-links index-strategy keyring-provider resolution prerelease exclude-newer link-mode config-file cache-dir color refresh-package upgrade-package reinstall-package python-preference no-build-package no-binary-package config-setting python-platform allow-insecure-host")},
		dirs: []string{"--directory"}, env: []string{"--env-file"}},
	"poetry": {verbs: []string{"run"},
		global: wrapSpec{flags: "qvn", valued: "CP", long: longs("quiet verbose no-interaction ansi no-ansi no-plugins no-cache", "directory project")},
		dirs:   []string{"-C", "--directory"}},
	"pipenv": {verbs: []string{"run"}, global: wrapSpec{flags: "qv", long: longs("quiet verbose", "")}},
	"pdm": {verbs: []string{"run"}, global: wrapSpec{flags: "qvI", long: longs("quiet verbose ignore-python", "")},
		own:  wrapSpec{flags: "lsjqvgp", long: longs("list site-packages json quiet verbose recreate global", "project venv")},
		deny: []string{"-p", "--project"}},
	"hatch": {verbs: []string{"run"},
		global: wrapSpec{flags: "qv", valued: "ep", long: longs("quiet verbose color no-color interactive no-interactive", "env project data-dir cache-dir config")},
		deny:   []string{"-p", "--project"}, shell: true},
	"conda": {verbs: []string{"run"},
		own:  wrapSpec{flags: "vh", valued: "np", long: longs("verbose dev debug-wrapper-scripts live-stream no-capture-output help", "name prefix cwd")},
		dirs: []string{"--cwd"}},
	"bundle": {verbs: []string{"exec"}, global: wrapSpec{flags: "V", valued: "r", long: longs("no-color verbose", "retry")},
		own: wrapSpec{long: longs("keep-file-descriptors", "gemfile")}},
	"pnpm": {verbs: []string{"exec"}, global: wrapSpec{flags: "s", valued: "C", long: longs("silent", "dir reporter loglevel")},
		own: wrapSpec{flags: "c", long: longs("shell-mode", "")}, dirs: []string{"-C", "--dir"}, shellOpts: []string{"-c", "--shell-mode"}},
	"yarn":   {verbs: []string{"exec"}, global: wrapSpec{long: longs("", "cwd")}, dirs: []string{"--cwd"}, shell: true},
	"rbenv":  {verbs: []string{"exec"}},
	"pyenv":  {verbs: []string{"exec"}},
	"nodenv": {verbs: []string{"exec"}},
	"goenv":  {verbs: []string{"exec"}},
	"jenv":   {verbs: []string{"exec"}},
	"plenv":  {verbs: []string{"exec"}},
	"asdf":   {verbs: []string{"exec"}},
}

// toolRun judges the subcommands of project tools that run a command they
// are given (see verbSpec), and mise exec, direnv exec, dotenv and nix
// develop or nix shell with --command; any other use of these tools is
// left to the rest of command.
func (cl *classifier) toolRun(base string, args []arg, cx *cmdCtx) (result, bool) {
	switch base {
	case "mise", "rtx":
		return cl.miseExec(args, cx)
	case "direnv":
		// direnv exec DIR command: the command runs here with the
		// variables DIR's .envrc sets.
		if len(args) == 0 || !args[0].known || args[0].val != "exec" {
			return result{}, false
		}
		if len(args) < 2 || !args[1].known || strings.HasPrefix(args[1].val, "-") {
			return result{cat: CatUnclear}, true
		}
		return cl.freshEnv(func() result {
			c := *cx
			c.shellInit = true
			r, _ := cl.inner(args, 2, &c, false)
			return r
		}), true
	case "dotenv":
		return cl.dotenv(args, cx), true
	case "nix":
		return cl.nixRun(args, cx)
	case "npx", "bunx":
		return cl.npmExec(args, cx, true), true
	case "bun":
		// bun x is bunx; bun exec runs a line in Bun's own shell. Bun's own
		// options before either (--cwd) are not followed.
		switch {
		case first(args) == "x":
			return cl.npmExec(args[1:], cx, true), true
		case first(args) == "exec",
			len(args) > 0 && (!args[0].known || strings.HasPrefix(args[0].val, "-")) && anyArg(args, "x", "exec"):
			return result{cat: CatUnclear}, true
		}
		return result{}, false
	case "yarn":
		// yarn workspace NAME exec and yarn workspaces foreach exec run the
		// command in each workspace's folder.
		if anyArg(args, "workspace", "workspaces") && anyArg(args, "exec") {
			return result{cat: CatUnclear}, true
		}
	case "npm":
		// npm exec (x, or exe cut short) after npm's own options, which are
		// judged with exec's (see npmExec). After an option Kyro does not
		// know, any word may be exec.
		for i := 0; i < len(args); i++ {
			a := args[i]
			name, _, _ := strings.Cut(a.val, "=")
			switch {
			case a.known && (a.val == "exec" || a.val == "exe" || a.val == "x"):
				return cl.npmExec(append(args[:i:i], args[i+1:]...), cx, false), true
			case a.known && !strings.HasPrefix(a.val, "-"):
				return result{}, false
			case a.known && (npmValued[a.val] && a.val != "-p" || a.val == "-w" || a.val == "--workspace"):
				i++
			case a.known && (npmFlags[a.val] || a.val == "-p" || npmValued[name] || npmWorkspace(a.val)):
			case anyArg(args, "exec", "exe", "x"):
				return result{cat: CatUnclear}, true
			default:
				return result{}, false
			}
		}
		return result{}, false
	}
	v, ok := toolVerbs[base]
	if !ok {
		return result{}, false
	}
	unclear := result{cat: CatUnclear}
	gopts, rest, ok := cl.wrapOptions(args, v.global)
	if !ok || len(rest) > 0 && !rest[0].known {
		// Options Kyro cannot follow: the subcommand may be any word.
		if anyArg(args, v.verbs...) {
			return unclear, true
		}
		return result{}, false
	}
	if len(rest) == 0 || !contains(v.verbs, rest[0].val) {
		return result{}, false
	}
	opts, cmd, ok := cl.wrapOptions(rest[1:], v.own)
	if !ok {
		return unclear, true
	}
	opts = append(gopts, opts...)
	if optHas(opts, v.deny...) {
		return unclear, true
	}
	if len(cmd) == 0 {
		return result{cat: CatShell}, true
	}
	if (v.shell || optHas(opts, v.shellOpts...)) && !plainWords(cmd) {
		return unclear, true // joined and run through a shell
	}
	c := cx
	for _, d := range optVals(opts, v.dirs...) {
		c = cl.inFolder(c, d)
	}
	judge := func() result {
		r, _ := cl.inner(cmd, 0, c, false)
		return r
	}
	if optHas(opts, v.env...) {
		return cl.freshEnv(judge), true
	}
	return judge(), true
}

// npmValued are the options of npx and npm exec that take the next word
// as their value (npx's -p is --package; npm's is --parseable); npmFlags
// those that take none and change nothing Kyro judges.
var (
	npmValued = set("-p", "--package", "--prefix", "-C", "--registry", "--cache", "--userconfig",
		"--loglevel", "--script-shell", "--shell", "--node-options", "--tag", "--otp")
	npmFlags = set("-y", "--yes", "--no", "-q", "--quiet", "-s", "--silent", "--ignore-existing", "--no-install",
		"--prefer-offline", "--offline", "--prefer-online", "--legacy-peer-deps", "--no-workspaces", "-d", "--verbose", "--no-fund",
		"--no-update-notifier", "--no-color", "--bun")
)

// npmConfig reports npm settings the line gives in the environment,
// npm_config_* in any case (the workspaces npm exec runs in, the shell it
// uses, another configuration file): set anywhere in the line or before
// the command, or given by env (see cmdCtx.shellInit).
func (cl *classifier) npmConfig(cx *cmdCtx) bool {
	if cx.shellInit {
		return true
	}
	for name, n := range cl.sets {
		if n > 0 && npmConfigVar(name) {
			return true
		}
	}
	return false
}

// npmConfigVar reports a variable npm reads a setting from.
func npmConfigVar(name string) bool {
	return strings.HasPrefix(strings.ToLower(name), "npm_config_")
}

// npmWorkspace reports an option that runs npm exec in each workspace's
// folder.
func npmWorkspace(v string) bool {
	name, _, _ := strings.Cut(v, "=")
	return name == "-w" || name == "--workspace" || name == "--workspaces" || name == "--ws" || name == "--include-workspace-root"
}

// npmExec judges npx, bunx and npm exec: the command after their options
// (a project's or a package's program, or one on PATH), and -c's or
// --call's shell line. Another prefix runs it in another folder; a
// workspace (in each workspace's folder), a configuration file, a shell
// Kyro does not read or settings the line gives in the environment (see
// npmConfig) are unclear.
func (cl *classifier) npmExec(args []arg, cx *cmdCtx, npx bool) result {
	unclear := result{cat: CatUnclear}
	if cl.npmConfig(cx) {
		return unclear
	}
	c := cx
	var code []arg
	var cmd []arg
loop:
	for i := 0; i < len(args); i++ {
		a := args[i]
		if !a.known {
			return unclear
		}
		v := a.val
		name, val, eq := strings.Cut(v, "=")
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
			cmd = args[i+1:]
			break loop
		case !strings.HasPrefix(v, "-"):
			cmd = args[i:]
			break loop
		case name == "-c" || name == "--call":
			s, ok := value()
			if !ok || !s.known {
				return unclear
			}
			code = append(code, s)
		case npmValued[name] && (npx || name != "-p"):
			o, ok := value()
			if !ok {
				return result{cat: CatShell}
			}
			switch name {
			case "--userconfig":
				return unclear // its settings may name another shell
			case "--script-shell", "--shell":
				if !o.known || o.val != "sh" && o.val != "bash" && o.val != "/bin/sh" && o.val != "/bin/bash" {
					return unclear
				}
			case "--prefix", "-C":
				c = cl.inFolder(cx, arg{})
			}
		case !eq && (npmFlags[v] || !npx && v == "-p"):
		default:
			return unclear
		}
	}
	for _, s := range code {
		cl.shellIn(s.val, c)
	}
	if len(cmd) == 0 {
		return result{cat: CatShell}
	}
	r, _ := cl.inner(cmd, 0, c, false)
	return r
}

// miseExec judges mise exec (or x) [options] [tool@version]... -- command:
// the command, in the folder -C names; -c gives it as a shell line. With
// no command it starts a shell reading standard input.
func (cl *classifier) miseExec(args []arg, cx *cmdCtx) (result, bool) {
	unclear := result{cat: CatUnclear}
	i := 0
	for i < len(args) && args[i].known && strings.HasPrefix(args[i].val, "-") && args[i].val != "--" {
		i++
	}
	if i == len(args) || !args[i].known || args[i].val != "exec" && args[i].val != "x" {
		if anyArg(args, "exec", "x") {
			return unclear, true
		}
		return result{}, false
	}
	c := cx
	var code []arg
	before := args[:i]
	for j := 0; j < len(before); j++ {
		switch v := before[j].val; {
		case v == "-q" || v == "--quiet" || v == "-v" || v == "--verbose" || v == "-y" || v == "--yes":
		case (v == "-C" || v == "--cd") && j+1 < len(before):
			j++
			c = cl.inFolder(c, before[j])
		default:
			return unclear, true
		}
	}
	rest := args[i+1:]
	for j := 0; j < len(rest); j++ {
		a := rest[j]
		if !a.known {
			return unclear, true
		}
		switch v := a.val; {
		case v == "--":
			r, _ := cl.inner(rest, j+1, c, false)
			for _, s := range code {
				cl.shellIn(s.val, c)
			}
			return r, true
		case v == "-c" || v == "--command":
			if j+1 == len(rest) || !rest[j+1].known {
				return unclear, true
			}
			j++
			code = append(code, rest[j])
		case v == "-C" || v == "--cd":
			if j+1 == len(rest) {
				return unclear, true
			}
			j++
			c = cl.inFolder(c, rest[j])
		case v == "-j" || v == "--jobs":
			j++
		case v == "--raw" || v == "-q" || v == "--quiet" || v == "-v" || v == "--verbose" || v == "-y" || v == "--yes":
		case strings.HasPrefix(v, "-"):
			return unclear, true
		default:
			// a tool and its version
		}
	}
	if len(code) == 0 {
		return cl.stdinCode(c, true), true
	}
	for _, s := range code {
		cl.shellIn(s.val, c)
	}
	return result{cat: CatShell}, true
}

// dotenv judges dotenv-cli (dotenv [options] -- command) and python-dotenv
// (dotenv [options] run [options] command): the command, with the
// variables the .env file gives it. -p, list and get print values from the
// file, and set and unset write it; a secret file named with -e or -f is
// read, as by any other command; -v gives a variable of its own.
func (cl *classifier) dotenv(args []arg, cx *cmdCtx) result {
	unclear := result{cat: CatUnclear}
	risk := CatShell
	var files []arg
	judge := func(cmd []arg) result {
		r := cl.freshEnv(func() result {
			r, _ := cl.inner(cmd, 0, cx, false)
			return r
		})
		r.cat = stricter(r.cat, risk)
		return r
	}
	for i := 0; i < len(args); i++ {
		a := args[i]
		if !a.known {
			return unclear
		}
		switch v := a.val; {
		case v == "--":
			return judge(args[i+1:])
		case v == "run":
			rest := args[i+1:]
			for len(rest) > 0 && rest[0].known && (rest[0].val == "--override" || rest[0].val == "--no-override" || rest[0].val == "-o") {
				rest = rest[1:]
			}
			if len(rest) > 0 && rest[0].known && rest[0].val == "--" {
				rest = rest[1:]
			}
			if len(rest) > 0 && rest[0].known && strings.HasPrefix(rest[0].val, "-") {
				return unclear
			}
			return judge(rest)
		case v == "-f" || v == "--file" || v == "-e":
			if i+1 < len(args) {
				i++
				files = append(files, args[i])
				if cl.secretArg(args[i], cx.sc) {
					risk = stricter(risk, CatSecrets)
				}
			}
		case v == "-v":
			if i+1 < len(args) {
				i++
				name, _, _ := strings.Cut(args[i].val, "=")
				if !args[i].known || riskyVars[name] || codeVar(name) || startupVar(name) || contains(knownVars, name) {
					return unclear
				}
			}
		case v == "-q" || v == "--quote" || v == "--export" || v == "-c":
			i++ // an option and its value
		case v == "-p" || v == "list" || v == "get":
			return result{cat: CatSecrets} // prints values from the .env file
		case v == "set" || v == "unset":
			if len(files) == 0 {
				files = []arg{{val: ".env", known: true}}
			}
			for _, f := range files {
				risk = stricter(risk, cl.writeCat(f, cx.sc))
			}
			return result{cat: risk}
		case v == "--help" || v == "-h":
			return result{cat: CatShell}
		case strings.HasPrefix(v, "-"):
			return unclear
		default:
			return unclear // dotenv-cli's command without "--", read after its options
		}
	}
	return result{cat: risk}
}

// nixRun judges nix develop and nix shell with -c or --command: the words
// after it are the command, run with the variables (and, for develop, the
// set-up code) of the shell the flake gives. Nix's own options may come
// first, some with values of their own (--extra-experimental-features
// 'nix-command flakes'), so the subcommand is the first develop or shell
// word.
func (cl *classifier) nixRun(args []arg, cx *cmdCtx) (result, bool) {
	sub := ""
	for i, a := range args {
		switch {
		case !a.known:
			if sub != "" && cl.mayBeOption(a) {
				return result{cat: CatUnclear}, true
			}
		case a.val == "--":
			return result{}, false
		case sub == "" && (a.val == "develop" || a.val == "shell"):
			sub = a.val
		case sub != "" && (a.val == "-c" || a.val == "--command"):
			c := *cx
			c.shellInit = sub == "develop"
			return cl.freshEnv(func() result {
				r, _ := cl.inner(args, i+1, &c, false)
				return r
			}), true
		}
	}
	return result{}, false
}
