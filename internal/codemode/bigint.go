package codemode

import (
	"regexp"
	"strings"
)

// BigInt is not offered to scripts. One BigInt operation, such as
// 2n ** 100000000000n, is a single native call the time limit cannot stop,
// so it would run on in the background long after the script was given up.
// Scripts that read and search code have no use for it, so a script that
// names BigInt or writes a BigInt literal is refused before it runs, with
// the line it is on.

// bigIntLiteral is a numeric literal with the BigInt suffix: 12n, 1_000n,
// 0x1Fn, 0o17n, 0b101n.
var bigIntLiteral = regexp.MustCompile(`^(?:0[xX][0-9a-fA-F_]+|0[oO][0-7_]+|0[bB][01_]+|[0-9][0-9_]*)n$`)

// bigIntAt is the line (from 1) of the first use of BigInt in a script,
// outside strings and comments, or 0 when there is none. Regular
// expression literals are read as code, so one that holds such a number is
// refused too; the script can be written another way.
func bigIntAt(code string) int {
	line := 1
	// The stack holds where each template literal's ${ ... } began: the
	// depth of braces to return to the template at.
	var templates []int
	depth := 0
	inTemplate := false
	n := len(code)
	for i := 0; i < n; {
		c := code[i]
		if c == '\n' {
			line++
		}
		if inTemplate {
			switch {
			case c == '\\' && i+1 < n:
				if code[i+1] == '\n' {
					line++
				}
				i += 2
			case c == '`':
				inTemplate = false
				i++
			case c == '$' && i+1 < n && code[i+1] == '{':
				templates = append(templates, depth)
				depth++
				inTemplate = false
				i += 2
			default:
				i++
			}
			continue
		}
		switch {
		case c == '/' && i+1 < n && code[i+1] == '/':
			for i < n && code[i] != '\n' {
				i++
			}
		case c == '/' && i+1 < n && code[i+1] == '*':
			end := strings.Index(code[i+2:], "*/")
			if end < 0 {
				end = n - i - 2
			}
			line += strings.Count(code[i:i+2+end], "\n")
			i += 2 + end + 2
		case c == '"' || c == '\'':
			for i++; i < n && code[i] != c && code[i] != '\n'; i++ {
				if code[i] == '\\' {
					i++
				}
			}
			i++
		case c == '`':
			inTemplate = true
			i++
		case c == '{':
			depth++
			i++
		case c == '}':
			depth--
			if k := len(templates); k > 0 && depth == templates[k-1] {
				templates = templates[:k-1]
				inTemplate = true
			}
			i++
		case identStart(c):
			j := i
			for j < n && identPart(code[j]) {
				j++
			}
			if code[i:j] == "BigInt" {
				return line
			}
			i = j
		case c >= '0' && c <= '9' || c == '.' && i+1 < n && code[i+1] >= '0' && code[i+1] <= '9':
			j := i
			for j < n && (identPart(code[j]) || code[j] == '.') {
				j++
			}
			if bigIntLiteral.MatchString(code[i:j]) {
				return line
			}
			i = j
		default:
			i++
		}
	}
	return 0
}

func identStart(c byte) bool {
	return c == '_' || c == '$' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= 0x80
}

func identPart(c byte) bool { return identStart(c) || c >= '0' && c <= '9' }
