package permission

import (
	"regexp"
	"strings"
)

// Code a line runs is read as text for what only the user can allow (see
// codeOnly). A call counts only where it runs: in a program's code (Python,
// Node, Ruby and the like) the words of its strings and comments, help text
// and messages among them, are not read.

// codeText is code as the checks read it: raw, its text, and code, the same
// text with the words of its strings and its comments blanked (each byte
// turned to noText, its lines kept), so a call is found only where it runs.
// lang is its language as codeOnly takes it; strict is set for a program's
// code, which counts only what surely presses keys or changes an account.
// pyDir is the folder Python looks in first for a module the code imports
// ("" when not known): one there is the project's own (see ownModule).
type codeText struct {
	raw, code string
	lang      string
	strict    bool
	pyDir     string
}

const noText = '\x00'

// pyHere is the folder python -c and python - look in first for a module:
// the one the command runs in; "" when it is not known or on a host.
func (cl *classifier) pyHere(cx *cmdCtx) string {
	if cl.pe.remote || cx == nil {
		return ""
	}
	return knownCwd(cx.sc)
}

// readCode is code in lang ("ps", "py", "js", "vbs", "ahk", "applescript"
// or "" for another program's) as the checks read it. The code of Windows
// Script Host and AutoHotkey is read whole: their strings may be code they
// run. PowerShell's is read by psView.
func readCode(src, lang string) codeText {
	t := codeText{raw: src, code: src, lang: lang}
	switch lang {
	case "py":
		t.strict, t.code = true, maskCode(src, maskSpec{quotes: `'"`, triple: true, hash: hashAnywhere})
	case "js":
		t.strict, t.code = true, maskCode(src, maskSpec{quotes: "'\"`", slashes: true})
	case "":
		t.strict, t.code = true, maskCode(src, maskSpec{quotes: `'"`, triple: true, slashes: true, hash: hashSpaced})
	case "applescript":
		// AppleScript's, and JavaScript's for osascript -l JavaScript: the
		// words of a dialog or a notification click nothing.
		t.code = maskCode(src, maskSpec{quotes: `"'`, dashes: true, hash: hashSpaced, slashes: true})
	}
	return t
}

// atCode reports a byte of the code that is no string's word or comment.
func (t codeText) atCode(i int) bool { return i >= 0 && i < len(t.code) && t.code[i] == t.raw[i] }

// find is the first match of re in the text that starts where code runs, as
// FindStringSubmatchIndex gives it; nil for none. Its words may be a
// string's: re reads raw (`.Add("WinNT://...")`).
func (t codeText) find(re *regexp.Regexp) []int {
	for _, m := range re.FindAllStringSubmatchIndex(t.raw, -1) {
		if t.atCode(m[0]) {
			return m
		}
	}
	return nil
}

// sub is the n-th group of a match of find, "" for none.
func (t codeText) sub(m []int, n int) string {
	if m == nil || 2*n+1 >= len(m) || m[2*n] < 0 {
		return ""
	}
	return t.raw[m[2*n]:m[2*n+1]]
}

const (
	hashNone     = iota
	hashAnywhere // # starts a comment anywhere (Python's)
	hashSpaced   // # starts one at a line's start or after a space
)

// maskSpec is how a language writes its strings and comments.
type maskSpec struct {
	quotes  string // the characters that open a string
	triple  bool   // """ and ''' open one that ends at the same three
	hash    int    // where # starts a comment
	slashes bool   // // and /* */ comments
	dashes  bool   // -- comments (at a line's start or after a space) and (* *), AppleScript's
}

// maskCode is src with the words of its strings and its comments turned to
// noText: the quotes and the lines stay, so the code keeps its places.
func maskCode(src string, s maskSpec) string {
	b := []byte(src)
	n := len(b)
	blank := func(i, j int) {
		for ; i < j && i < n; i++ {
			if b[i] != '\n' {
				b[i] = noText
			}
		}
	}
	spaced := func(i int) bool { return i == 0 || src[i-1] == ' ' || src[i-1] == '\t' || src[i-1] == '\n' }
	lineEnd := func(i int) int {
		if j := strings.IndexByte(src[i:], '\n'); j >= 0 {
			return i + j
		}
		return n
	}
	upTo := func(i int, end string) int {
		if j := strings.Index(src[i:], end); j >= 0 {
			return i + j + len(end)
		}
		return n
	}
	for i := 0; i < n; i++ {
		c := src[i]
		switch {
		case c == '#' && (s.hash == hashAnywhere || s.hash == hashSpaced && spaced(i)),
			s.slashes && c == '/' && i+1 < n && src[i+1] == '/',
			s.dashes && c == '-' && i+1 < n && src[i+1] == '-' && spaced(i):
			j := lineEnd(i)
			blank(i, j)
			i = j - 1
		case s.slashes && c == '/' && i+1 < n && src[i+1] == '*':
			j := upTo(i+2, "*/")
			blank(i, j)
			i = j - 1
		case s.dashes && c == '(' && i+1 < n && src[i+1] == '*':
			j := upTo(i+2, "*)")
			blank(i, j)
			i = j - 1
		case strings.IndexByte(s.quotes, c) >= 0:
			if s.triple && i+2 < n && src[i+1] == c && src[i+2] == c {
				q := src[i : i+3]
				j := i + 3
				for j < n && !strings.HasPrefix(src[j:], q) {
					if src[j] == '\\' {
						j++
					}
					j++
				}
				blank(i+3, j)
				i = min(j+3, n) - 1
				continue
			}
			j := i + 1
			for j < n && src[j] != c && (src[j] != '\n' || c == '`') {
				if src[j] == '\\' {
					j++
				}
				j++
			}
			blank(i+1, j)
			i = min(j, n)
		}
	}
	return string(b)
}
