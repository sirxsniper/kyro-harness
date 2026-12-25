package tools

import (
	"fmt"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// A check is a command alone. A model sometimes gives one with what it
// proves before it: "the site builds", a dash, then "npm run build", as a
// plan's Checks list writes it the other way round. The whole line is
// then no command Kyro can read, and the call is refused with what to
// send instead.

// reCheckWords is a check with words before it, then a long dash or a
// colon, then the command. The words may hold digits, hyphens, dots,
// slashes and brackets ("end-to-end", "all 3 pages", "Node.js", "(no
// errors)"), though none starts with a dash or a dot as a command's
// arguments do.
var reCheckWords = regexp.MustCompile(`^([A-Za-z0-9(][A-Za-z0-9'\x{2019},.()/-]*(?:\s+[A-Za-z0-9(][A-Za-z0-9'\x{2019},.()/-]*)*)(\s+[\x{2014}\x{2013}]+\s+|:\s+)(\S.*)$`)

// reCheckDash is the same before a plain - or --, with plain words only,
// since a command's own arguments come before those ("Build - npm run
// build", "the build works -- npm run build").
var reCheckDash = regexp.MustCompile(`^([A-Za-z][A-Za-z'\x{2019},]*(?:\s+[A-Za-z][A-Za-z'\x{2019},]*)*)(\s+--?\s+)(\S.*)$`)

// printers are the commands whose words, dash or colon included, are
// what they print.
var printers = map[string]bool{"echo": true, "printf": true, "print": true}

// builtins are shell words that are commands though no program has their
// name.
var builtins = map[string]bool{"cd": true, "export": true, "set": true, "test": true, "true": true, "false": true, "exit": true,
	"read": true, "eval": true, "exec": true, "source": true, "type": true, "command": true,
	"time": true, "if": true, "for": true, "while": true, "until": true, "case": true}

// runners are programs checks often start with, known as commands even
// where they are not installed.
var runners = map[string]bool{"npm": true, "npx": true, "pnpm": true, "yarn": true, "bun": true, "bunx": true, "node": true, "deno": true,
	"go": true, "cargo": true, "python": true, "python3": true, "py": true, "pytest": true, "uv": true, "poetry": true, "pip": true,
	"make": true, "cmake": true, "ninja": true, "php": true, "composer": true, "ruby": true, "bundle": true, "rake": true,
	"mvn": true, "gradle": true, "dotnet": true, "docker": true, "podman": true, "bash": true, "sh": true, "zsh": true, "pwsh": true,
	"git": true, "tsc": true, "eslint": true, "prettier": true, "jest": true, "vitest": true, "playwright": true, "curl": true,
	"java": true, "swift": true, "dart": true, "flutter": true, "mix": true, "zig": true, "perl": true, "lua": true}

// commandWord reports whether w is a program: one checks often start
// with, one found here, or a path to one.
func commandWord(w string) bool {
	w = strings.ToLower(w)
	if runners[w] || builtins[w] || strings.ContainsAny(w, `/\`) {
		return true
	}
	_, err := exec.LookPath(w)
	return err == nil
}

// wordyCheck reports whether a check is words, then a dash or a colon,
// then a command. No program is named "Build:" or followed by a long dash,
// so one word is enough there. A command may hold a plain - or -- before
// its own arguments (npm run build -- --base /x, ls - x), so there the
// first word is no program and what follows the dash does not start with
// a dash; after one word alone, what follows starts with a program, as in
// Build - npm run build.
func wordyCheck(c string) bool {
	c = strings.TrimSpace(c)
	m := reCheckWords.FindStringSubmatch(c)
	if m == nil {
		m = reCheckDash.FindStringSubmatch(c)
	}
	if m == nil {
		return false
	}
	first := strings.ToLower(strings.Fields(m[1])[0])
	if printers[first] {
		return false
	}
	if sep := strings.TrimSpace(m[2]); sep == "-" || sep == "--" {
		if strings.HasPrefix(m[3], "-") || commandWord(first) {
			return false
		}
		if len(strings.Fields(m[1])) == 1 && !commandWord(programOf(m[3])) {
			return false
		}
	}
	return true
}

// programOf is the program a command line starts with, after any
// NAME=value settings before it.
func programOf(line string) string {
	for _, w := range strings.Fields(line) {
		if !strings.Contains(w, "=") {
			return w
		}
	}
	return ""
}

// inspectors are programs that only look at files: what they say proves a
// file is there or holds a word, never that what was built works.
var inspectors = map[string]bool{"ls": true, "cat": true, "grep": true, "egrep": true, "fgrep": true, "rg": true, "find": true,
	"test": true, "[": true, "[[": true, "wc": true, "head": true, "tail": true, "stat": true, "file": true, "echo": true, "printf": true,
	"dir": true, "tree": true, "du": true, "type": true, "more": true, "findstr": true, "where": true, "which": true,
	"get-childitem": true, "gci": true, "get-content": true, "gc": true, "test-path": true, "select-string": true, "sls": true,
	"get-item": true, "write-output": true, "write-host": true}

// neutral are shell words that run nothing of their own.
var neutral = map[string]bool{"cd": true, "pushd": true, "popd": true, "export": true, "set": true, "set-location": true, "!": true}

// serverWaits are shell words that wait for a server a check starts
// itself, stop it and end with what its request gave: they run nothing of
// their own either.
var serverWaits = map[string]bool{"sleep": true, "kill": true, "wait": true, "exit": true}

// reCommandSplit parts a command line where another command starts: after
// && || ; | a newline, and inside $( ), <( ) and backquotes.
var reCommandSplit = regexp.MustCompile("&&|\\|\\||[;|\n`]|\\$\\(|<\\(|\\)")

// InspectOnly reports whether a check only looks at files (ls, cat, grep,
// test...), fetched as they are served too (curl of app.js, fetchOnly),
// or at the code's syntax (node --check, php -l, true): every command in
// it is one of those, so it runs nothing that was built.
func InspectOnly(check string) bool { return inspectOnly(check, true, nil) }

// inspectOnly is InspectOnly, with a request that fetches a file as it is
// counted as looking at it only when fetches is set; static (nil for none)
// says which addresses the server at a port sends as they are (fetchOnly).
// Then a server that only serves files, started by the check itself, runs
// nothing either (nor what waits for it and stops it, serverWaits), and
// sends every address on the ports it listens on.
func inspectOnly(check string, fetches bool, static func(port int, p string) bool) bool {
	var parts []string
	for _, part := range reCommandSplit.Split(check, -1) {
		parts = append(parts, reBackground.Split(part, -1)...)
	}
	served := map[int]bool{}
	for _, part := range parts {
		if fetches && fileServerCommand(part) {
			for _, u := range portsNamed(part, false) {
				served[u.port] = served[u.port] || u.bind
			}
		}
	}
	sends := func(port int, p string) bool { return served[port] || static != nil && static(port, p) }
	for _, part := range parts {
		w := programName(firstWord(part))
		if w == "" {
			continue
		}
		words := strings.Fields(part)
		if !inspectors[w] && !neutral[w] && !syntaxOnly(w, words) && !(fetches && (fileServerCommand(part) || len(served) > 0 && serverWaits[w] || fetchOnly(words, sends))) {
			return false
		}
	}
	return true
}

// reBackground parts a command where it sends one to the background (&,
// not && nor a redirect's &).
var reBackground = regexp.MustCompile(`\s&(?:\s|$)`)

// allInspect reports whether every one of checks only looks (looksOnly).
func allInspect(env *Env, checks []string) bool {
	for _, c := range checks {
		if !env.looksOnly(c) {
			return false
		}
	}
	return true
}

// noneRuns reports whether no check of checks runs what was built: each
// only looks (looksOnly) or only writes files (writeOnly).
func noneRuns(env *Env, checks []string) bool {
	for _, c := range checks {
		if !env.looksOnly(c) && !writeOnly(c) {
			return false
		}
	}
	return true
}

// writers are programs that only make, copy, move or remove files.
var writers = map[string]bool{"rm": true, "rmdir": true, "cp": true, "mv": true, "touch": true, "mkdir": true, "truncate": true, "tee": true,
	"del": true, "erase": true, "copy": true, "move": true, "md": true, "remove-item": true, "ri": true, "copy-item": true, "move-item": true,
	"new-item": true, "set-content": true, "add-content": true, "clear-content": true, "out-file": true}

// gitWrites are git's commands that only put files back or move them.
var gitWrites = map[string]bool{"checkout": true, "restore": true, "rm": true, "mv": true, "clean": true, "reset": true, "stash": true}

// writeOnly reports whether a check only writes or removes files, and
// runs nothing that was built: test data set up or reset (printf '[]' >
// data.json, > votes.json, rm -f votes.json, cp seed.json data.json, git
// checkout -- data.json). It proves nothing.
func writeOnly(check string) bool {
	wrote := false
	for _, part := range reCommandSplit.Split(check, -1) {
		w := programName(firstWord(part))
		if w == "" {
			continue
		}
		words := strings.Fields(part)
		switch {
		case writers[w], strings.HasPrefix(w, ">"): // a bare > empties the file
			wrote = true
		case w == "git":
			verb := ""
			for i := 1; i < len(words) && verb == ""; i++ {
				switch v := words[i]; {
				case v == "-C" || v == "-c":
					i++ // the flag's value
				case !strings.HasPrefix(v, "-"):
					verb = v
				}
			}
			if !gitWrites[verb] {
				return false
			}
			wrote = true
		case !inspectors[w] && !neutral[w] && !syntaxOnly(w, words):
			return false
		}
		wrote = wrote || len(fileTargets(part)) > 0
	}
	return wrote
}

// fileTargets are the files a command sends its output into (> or >>
// outside quotes, not to another stream or to nothing).
func fileTargets(part string) []string {
	var out []string
	var quote rune
	rs := []rune(part)
	for i := 0; i < len(rs); i++ {
		switch r := rs[i]; {
		case quote != 0:
			if r == quote {
				quote = 0
			}
		case r == '\'' || r == '"':
			quote = r
		case r == '>':
			for i+1 < len(rs) && (rs[i+1] == '>' || rs[i+1] == '|') {
				i++
			}
			target := strings.Fields(string(rs[i+1:]))
			if len(target) == 0 || strings.HasPrefix(target[0], "&") {
				continue
			}
			f := strings.Trim(target[0], `"'`)
			switch strings.ToLower(f) {
			case "/dev/null", "/dev/stdout", "/dev/stderr", "nul", "$null":
				continue
			}
			out = append(out, f)
		}
	}
	return out
}

// writtenNames are the names of the files a command writes by name, as it
// names them: what it sends its output into, and what tee, sed -i, cp, mv
// or PowerShell's Set-Content, Add-Content and Out-File write (a copy
// into a folder by the name of what it copies).
func writtenNames(command string) map[string]bool {
	out := map[string]bool{}
	add := func(f string) {
		if f = strings.Trim(f, `"'`); f != "" {
			out[path.Base(strings.ReplaceAll(f, `\`, "/"))] = true
		}
	}
	for _, part := range reCommandSplit.Split(command, -1) {
		for _, f := range fileTargets(part) {
			add(f)
		}
		words := strings.Fields(part)
		for len(words) > 0 && strings.Contains(words[0], "=") {
			words = words[1:] // NAME=value before the program
		}
		if len(words) == 0 {
			continue
		}
		var args []string // the words that are no option, up to a redirect
		for _, w := range words[1:] {
			if strings.ContainsAny(w, "<>") {
				break
			}
			if !strings.HasPrefix(w, "-") {
				args = append(args, w)
			}
		}
		switch programName(words[0]) {
		case "tee":
			for _, f := range args {
				add(f)
			}
		case "set-content", "add-content", "out-file", "sc", "ac":
			if i := slices.IndexFunc(words, func(w string) bool {
				w = strings.ToLower(w)
				return w == "-path" || w == "-filepath" || w == "-literalpath"
			}); i >= 0 && i+1 < len(words) {
				add(words[i+1])
			} else if len(args) > 0 {
				add(args[0])
			}
		case "sed":
			if slices.ContainsFunc(words, func(w string) bool { return strings.HasPrefix(w, "-i") || w == "--in-place" }) && len(args) > 1 {
				for _, f := range args[1:] { // after the script
					add(f)
				}
			}
		case "cp", "mv", "copy", "move", "copy-item", "move-item", "cpi", "mi":
			if len(args) < 2 {
				continue
			}
			to := args[len(args)-1]
			if to != "." && !strings.HasSuffix(to, "/") && !strings.HasSuffix(to, `\`) {
				add(to)
				continue
			}
			for _, f := range args[:len(args)-1] {
				add(f)
			}
		}
	}
	return out
}

// syntaxReads are the files each syntax check reads, by their extension;
// one without an extension, or of a kind not known (knownKind), is taken
// as its kind. A file of another kind passes php -l unread (it is text
// outside <?php) and fails or proves nothing with the others.
var syntaxReads = map[string][]string{
	"php":    {".php", ".phtml", ".inc", ".php5", ".php7", ".php8"},
	"node":   {".js", ".mjs", ".cjs", ".ts", ".mts", ".cts"},
	"python": {".py", ".pyw"},
	"sh":     {".sh", ".bash", ".zsh", ".ksh"},
}

// otherKinds are extensions of files no syntax check reads but their own
// kind's, beside those of code (codeExts) and data (dataExts): a syntax
// check given one of these, or of code of another kind, checks nothing. A
// file of a kind not known (a Drupal .module, a dotfile) is let be.
var otherKinds = map[string]bool{".css": true, ".scss": true, ".sass": true, ".less": true, ".md": true, ".markdown": true,
	".txt": true, ".xml": true, ".yml": true, ".yaml": true, ".toml": true, ".ini": true, ".svg": true, ".png": true,
	".jpg": true, ".jpeg": true, ".gif": true, ".webp": true}

// knownKind reports whether a file's extension is of a kind Kyro knows.
func knownKind(ext string) bool {
	return codeExts[ext] || dataExts[ext] || otherKinds[ext]
}

// syntaxCheckOf is the syntax check for a file of each extension.
var syntaxCheckOf = map[string]string{".php": "php -l", ".js": "node --check", ".mjs": "node --check", ".cjs": "node --check",
	".py": "python -m py_compile", ".sh": "bash -n"}

// wrongSyntaxCheck is verify's refusal of a syntax check given a file it
// does not read (php -l app.js), with the check that does; "" when there
// is none.
func wrongSyntaxCheck(check string) string {
	for _, part := range reCommandSplit.Split(check, -1) {
		words := strings.Fields(part)
		prog := programName(firstWord(part))
		if prog == "" || !syntaxOnly(prog, words) {
			continue
		}
		kind := prog
		switch prog {
		case "python3", "py":
			kind = "python"
		case "bash", "zsh":
			kind = "sh"
		}
		reads := syntaxReads[kind]
		if reads == nil {
			continue
		}
		redirect := false // the word before sends the output somewhere: this one is no file it reads
		for i, w := range words {
			f := strings.Trim(w, `"'`)
			ext := strings.ToLower(filepath.Ext(f))
			after := redirect
			op := strings.TrimLeft(w, "0123456789&")
			redirect = op == ">" || op == ">>" || op == "<"
			if i == 0 || after || strings.ContainsAny(f, "<>") || strings.HasPrefix(f, "-") || strings.Contains(f, "=") || !knownKind(ext) || slices.Contains(reads, ext) {
				continue
			}
			use := "a check that runs what reads it"
			if c := syntaxCheckOf[ext]; c != "" {
				use = c + " " + f
			}
			return fmt.Sprintf("%s proves nothing: %s reads only %s files, not %s. For %s use %s. Nothing was run.",
				strings.TrimSpace(part), strings.Join(words[:i], " "), reads[0], f, f, use)
		}
	}
	return ""
}

// programName is a program as a check names it, without its folder and
// .exe, in lower case.
func programName(w string) string {
	w = strings.ToLower(filepath.Base(strings.ReplaceAll(w, `\`, "/")))
	if w == "." {
		return ""
	}
	return strings.TrimSuffix(w, ".exe")
}

// syntaxOnly reports whether the command words (its program prog first)
// only check code's syntax (node --check, php -l, python -m py_compile,
// sh -n) or do nothing (true, :): the code is never run.
func syntaxOnly(prog string, words []string) bool {
	switch prog {
	case "true", ":":
		return true
	case "node":
		return slices.Contains(words, "--check") || slices.Contains(words, "-c")
	case "php":
		return slices.Contains(words, "-l") || slices.Contains(words, "--syntax-check")
	case "python", "python3", "py":
		i := slices.Index(words, "-m")
		return i >= 0 && i+1 < len(words) && (words[i+1] == "py_compile" || words[i+1] == "compileall")
	case "sh", "bash", "zsh":
		return slices.Contains(words, "-n")
	}
	return false
}

// serverStart reports whether a check starts a server or a watcher, which
// runs until it is stopped: verify would wait for it its whole time limit.
// One sent to the background (&, not && or 2>&1) or run under timeout is
// left be.
func serverStart(check string) bool {
	if strings.Contains(strings.NewReplacer("&&", "", ">&", "", "&>", "").Replace(check), "&") {
		return false
	}
	for _, part := range reCommandSplit.Split(check, -1) {
		words := strings.Fields(strings.ToLower(part))
		for len(words) > 0 && strings.Contains(words[0], "=") {
			words = words[1:] // NAME=value before the program
		}
		if len(words) == 0 {
			continue
		}
		prog, rest := programName(words[0]), words[1:]
		if prog == "npx" || prog == "bunx" {
			if len(rest) == 0 {
				continue
			}
			prog, rest = programName(rest[0]), rest[1:]
		}
		next := func(ws ...string) bool { return len(rest) > 0 && slices.Contains(ws, rest[0]) }
		switch {
		case prog == "timeout" || prog == "gtimeout":
			return false
		case slices.Contains(rest, "--watch"),
			prog == "php" && slices.Contains(strings.Fields(part), "-S"), // -s shows the source
			(prog == "python" || prog == "python3" || prog == "py") && (slices.Contains(rest, "http.server") || slices.Contains(rest, "runserver")),
			prog == "flask" && next("run"),
			prog == "uvicorn" || prog == "gunicorn" || prog == "http-server" || prog == "live-server" || prog == "serve" || prog == "nodemon",
			prog == "vite" && (len(rest) == 0 || next("dev", "serve", "preview")),
			(prog == "next" || prog == "nuxt") && next("dev", "start"),
			prog == "rails" && next("s", "server"),
			(prog == "npm" || prog == "pnpm" || prog == "yarn" || prog == "bun") && (next("dev", "serve") || next("run") && len(rest) > 1 && (rest[1] == "dev" || rest[1] == "serve")):
			return true
		}
	}
	return false
}

// serverCheckNote is verify's refusal of a check that starts a server.
const serverCheckNote = "%s starts a server, which runs until it is stopped; nothing was run. Start it with run_shell_command and is_background, wait until it listens, then give verify a request to it as the check (curl -fsS localhost:$KYRO_PORT/route | grep -q expected)."

// firstWord is the program a part of a command line runs, past any
// NAME=value settings, a ! and opening brackets or quotes.
func firstWord(part string) string {
	for _, w := range strings.Fields(part) {
		if w = strings.TrimLeft(w, `({!"'`); w != "" && !strings.Contains(w, "=") {
			return w
		}
	}
	return ""
}

// onlyLooksNote is verify's refusal of checks that only look (inspectOnlyNote)
// with why nothing else ran, or, for a change of pages alone or files
// fetched from a server that only sends them, pagesLookNote: a page is
// proven by its pictures.
func onlyLooksNote(env *Env, checks []string, why string) string {
	note := inspectOnlyNote
	if env.State.PagesOnly() || slices.ContainsFunc(checks, func(c string) bool { return !inspectOnly(c, false, nil) && env.looksOnly(c) }) {
		note = pagesLookNote
	}
	return fmt.Sprintf(note, lookList(env, checks), why)
}

// pagesLookNote is onlyLooksNote's refusal for pages.
const pagesLookNote = "These checks only look at files or at the code's syntax (%s), %s, which proves nothing about the pages you built: a page is proven by its pictures. Take each changed page whole with the screenshot tool at a wide width (1024 px or more) and a narrow one (480 px or less), and write seen:, wrong: and missing: for each. If it truly cannot be pictured here, end your reply with \"Not verified:\" and why."

// inspectOnlyNote is verify's refusal of checks that only look at files or
// at the code's syntax: the checks, then what else ran.
const inspectOnlyNote = "These checks only look at files or at the code's syntax (%s), %s, which proves nothing about what you built. Run what you built and compare its output: the script with sample input (python app.py < in.txt | grep -q expected), the server with a request (curl -fsS localhost:$KYRO_PORT/route | grep -q expected), a small test under $KYRO_TMP that calls the new code, the page with screenshots. If it truly cannot run here, end your reply with \"Not verified:\" and why."

// ChecksWithWords is the refusal of a call whose checks hold one given
// with what it proves ("" when each is a command alone): verify's and
// try_checks' checks, and the workflow's at start and when they change.
func ChecksWithWords(tool string, args map[string]any) string {
	switch tool {
	case "verify", "try_checks":
	case "workflow":
		if a := str(args, "action"); a != "start" && a != "checks" {
			return ""
		}
	default:
		return ""
	}
	for _, c := range TryChecksList(args) {
		if wordyCheck(c) {
			return fmt.Sprintf("Give each check as the command alone, without what it proves: %s", strings.TrimSpace(c))
		}
	}
	return ""
}
