package permission

import (
	"strings"

	"mvdan.cc/sh/v3/syntax"
)

// OnlyPrograms reports whether every command in a shell script starts with
// one of the allowed prefixes ("git", "npm test"), for commands limited to
// a few programs. A whole line that merely starts with one ("git status;
// python3 x.py") is not enough: each command, in pipes, lists, subshells
// and substitutions, must match. A program named by an expansion, a function
// definition, a file written by a redirection, or a git alias given on the
// command line is refused. It returns the first command that does not match.
func OnlyPrograms(script string, allowed []string) (bool, string) {
	f, err := syntax.NewParser(syntax.Variant(syntax.LangBash)).Parse(strings.NewReader(script), "")
	if err != nil {
		return false, strings.TrimSpace(script)
	}
	ok, bad := true, ""
	refuse := func(what string) bool {
		if ok {
			ok, bad = false, what
		}
		return false
	}
	syntax.Walk(f, func(n syntax.Node) bool {
		if !ok {
			return false
		}
		switch x := n.(type) {
		case *syntax.FuncDecl:
			return refuse("a function definition")
		case *syntax.Redirect:
			if (x.Op == syntax.RdrOut || x.Op == syntax.AppOut || x.Op == syntax.RdrAll || x.Op == syntax.AppAll || x.Op == syntax.ClbOut) && x.Word != nil {
				if w, _ := wordText(x.Word); w != "/dev/null" {
					return refuse("writing to " + w)
				}
			}
		case *syntax.CallExpr:
			if len(x.Args) == 0 {
				return true // assignments only
			}
			var words []string
			for _, w := range x.Args {
				text, plain := wordText(w)
				if !plain && len(words) == 0 {
					return refuse("a command named by an expansion")
				}
				words = append(words, text)
			}
			if harmless[words[0]] {
				return true // moves or prints; whatever runs next is checked on its own
			}
			if !matchesPrefix(words, allowed) {
				return refuse(strings.Join(words, " "))
			}
			if words[0] == "git" {
				for i, w := range words {
					if (w == "-c" && i+1 < len(words) && strings.Contains(words[i+1], "alias.")) || strings.HasPrefix(w, "--config-env") {
						return refuse("git with an alias given on the command line")
					}
				}
			}
		}
		return true
	})
	return ok, bad
}

// harmless are builtins that run nothing: changing folder, printing, and
// doing nothing. Writing their output to a file is refused like any other.
var harmless = map[string]bool{"cd": true, "pwd": true, "echo": true, "true": true, ":": true}

func matchesPrefix(words []string, allowed []string) bool {
	for _, p := range allowed {
		pw := strings.Fields(p)
		if len(pw) == 0 || len(pw) > len(words) {
			continue
		}
		match := true
		for i := range pw {
			if words[i] != pw[i] {
				match = false
				break
			}
		}
		if match {
			return true
		}
	}
	return false
}

// wordText is a word's text with its quotes removed, and whether it is
// plain text (no expansion or substitution in it).
func wordText(w *syntax.Word) (string, bool) {
	var b strings.Builder
	plain := true
	for _, part := range w.Parts {
		switch p := part.(type) {
		case *syntax.Lit:
			b.WriteString(p.Value)
		case *syntax.SglQuoted:
			b.WriteString(p.Value)
		case *syntax.DblQuoted:
			for _, q := range p.Parts {
				if l, ok := q.(*syntax.Lit); ok {
					b.WriteString(l.Value)
				} else {
					plain = false
				}
			}
		default:
			plain = false
		}
	}
	return b.String(), plain
}
