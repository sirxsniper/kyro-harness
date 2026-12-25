package tools

import (
	"fmt"
	"os/exec"
	"path/filepath"
	"regexp"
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

// reCommandSplit parts a command line where another command starts: after
// && || ; | a newline, and inside $( ), <( ) and backquotes.
var reCommandSplit = regexp.MustCompile("&&|\\|\\||[;|\n`]|\\$\\(|<\\(|\\)")

// InspectOnly reports whether a check only looks at files (ls, cat, grep,
// test...): every command in it is one of those, so it runs nothing that
// was built.
func InspectOnly(check string) bool {
	for _, part := range reCommandSplit.Split(check, -1) {
		w := firstWord(part)
		if w == "" {
			continue
		}
		w = strings.ToLower(filepath.Base(strings.ReplaceAll(w, `\`, "/")))
		w = strings.TrimSuffix(w, ".exe")
		if !inspectors[w] && !neutral[w] {
			return false
		}
	}
	return true
}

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

// inspectOnlyNote is verify's refusal of checks that only look at files.
const inspectOnlyNote = "These checks only look at files (%s), which proves nothing about what you built; nothing was run. Run what you built and compare its output: the script with sample input (python app.py < in.txt | grep -q expected), the server with a request (curl -fsS localhost:PORT/route | grep -q expected), a small test under $KYRO_TMP that calls the new code, the page with screenshots. If it truly cannot run here, end your reply with \"Not verified:\" and why."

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
