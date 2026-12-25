package permission

import (
	"regexp"
	"strings"
)

// A process started through WMI or CIM (wmic process call create,
// Invoke-CimMethod Win32_Process Create, [wmiclass]'Win32_Process' and its
// Create) runs the command line it is given: that line is judged as the
// command it runs, so a stop, a run as another user or a change to an
// account in it is asked about as it would be written out.

var (
	reWmiClassCreate = regexp.MustCompile(`(?i)\[wmiclass\]\s*["'](?:[^"']*:)?win32_process["']\s*\)\s*\.\s*create\s*\(\s*(?:'([^']*)'|"([^"]*)")`)
	reCommandLine    = regexp.MustCompile(`(?i)\bcommandline\s*=\s*(?:'([^']*)'|"([^"]*)"|([^;}'"]+))`)
)

// codeRuns are the command lines code starts that are judged as commands:
// a Win32_Process made with [wmiclass] in PowerShell, and a program it
// starts as an administrator (see elevated).
func codeRuns(t codeText) []string {
	var out []string
	if t.lang == "ps" {
		for _, m := range reWmiClassCreate.FindAllStringSubmatchIndex(t.raw, -1) {
			if t.atCode(m[0]) {
				out = append(out, t.sub(m, 1)+t.sub(m, 2))
			}
		}
	}
	if line, ok := elevated(t); ok && line != "" {
		out = append(out, line)
	}
	return out
}

// Code that starts a program as an administrator: ShellExecute with the
// runas verb written out (Shell.Application's ShellExecute(file, arguments,
// folder, "runas"), Windows' ShellExecute(window, "runas", file,
// arguments)), and a .NET ProcessStartInfo whose Verb is "runas".
var (
	reShellExec = regexp.MustCompile(`(?i)\bshellexecute[aw]?\b`)
	rePSI       = regexp.MustCompile(`(?i)\bprocessstartinfo\b`)
	rePSIVerb   = regexp.MustCompile(`(?i)\bverb\s*=\s*\\?["']runas\\?["']`)
	rePSIFile   = regexp.MustCompile(`(?i)(?:\bfilename\s*=\s*|\bprocessstartinfo\s*\(?\s*)\\?["']([^"'\\]+)\\?["'](?:\s*,\s*\\?["']([^"'\\]*)\\?["'])?`)
	rePSIArgs   = regexp.MustCompile(`(?i)\barguments\s*=\s*\\?["']([^"'\\]*)\\?["']`)
)

// elevated reports code that starts a program as an administrator, and its
// command line when the code writes it out ("" when not).
func elevated(t codeText) (string, bool) {
	for _, m := range reShellExec.FindAllStringIndex(t.raw, -1) {
		if !t.atCode(m[0]) {
			continue
		}
		args := callArgs(t.raw, m[1])
		for i, a := range args {
			if v, ok := literal(a); !ok || !strings.EqualFold(v, "runas") {
				continue
			}
			file, params := "", ""
			switch i {
			case 3: // Shell.Application's: file, arguments, folder, verb
				file, params = litArg(args, 0), litArg(args, 1)
			case 1: // Windows': window, verb, file, arguments
				file, params = litArg(args, 2), litArg(args, 3)
			}
			if file == "" {
				return "", true
			}
			return strings.TrimSpace(file + " " + params), true
		}
	}
	if t.find(rePSIVerb) != nil && rePSI.MatchString(t.code) {
		file, params := "", ""
		if m := t.find(rePSIFile); m != nil {
			file, params = t.sub(m, 1), t.sub(m, 2)
		}
		if m := t.find(rePSIArgs); m != nil {
			params = t.sub(m, 1)
		}
		if file == "" {
			return "", true
		}
		return strings.TrimSpace(file + " " + params), true
	}
	return "", false
}

// callArgs are the arguments of the call whose name ends at i: in its
// ( ), or to the end of the line where it takes none (VBScript's), split at
// the commas outside quotes and brackets.
func callArgs(s string, i int) []string {
	for i < len(s) && (s[i] == ' ' || s[i] == '\t') {
		i++
	}
	paren := i < len(s) && s[i] == '('
	if paren {
		i++
	}
	var out []string
	start, depth := i, 0
	for ; i < len(s); i++ {
		switch c := s[i]; {
		case c == '"' || c == '\'':
			j := i + 1
			for j < len(s) && s[j] != c && s[j] != '\n' {
				if s[j] == '\\' {
					j++
				}
				j++
			}
			i = j
		case c == '(' || c == '[' || c == '{':
			depth++
		case (c == ')' || c == ']' || c == '}') && depth > 0:
			depth--
		case c == ',' && depth == 0:
			out = append(out, strings.TrimSpace(s[start:i]))
			start = i + 1
		case c == ')' && paren, c == '\n' && !paren, c == ':' && !paren:
			return append(out, strings.TrimSpace(s[start:i]))
		}
	}
	return append(out, strings.TrimSpace(s[start:min(i, len(s))]))
}

// literal is the text of a string written out ("runas", 'runas', u"runas");
// ok is false for anything else.
func literal(a string) (string, bool) {
	a = strings.TrimLeft(a, "@rRuUbBL")
	if len(a) >= 2 && (a[0] == '"' || a[0] == '\'') && a[len(a)-1] == a[0] {
		return a[1 : len(a)-1], true
	}
	return "", false
}

// litArg is the n-th argument when it is a string written out, "" if not.
func litArg(args []string, n int) string {
	if n >= len(args) {
		return ""
	}
	v, _ := literal(args[n])
	return v
}

// codeFound is what code does that only the user can allow (see
// codeOnly), the command lines it starts judged as the programs they run,
// in sc (see programLine).
func (cl *classifier) codeFound(t codeText, sc *scope) []userOnly {
	for _, line := range codeRuns(t) {
		if strings.TrimSpace(line) != "" {
			cl.programLine(line, &cmdCtx{sc: sc})
		}
	}
	return codeOnly(t)
}

// wmicCreate is the command line wmic process call create starts.
func wmicCreate(raws []string) (string, bool) {
	proc := false
	for i, r := range raws {
		l := strings.ToLower(r)
		switch {
		case l == "process" || strings.Contains(l, "win32_process"):
			proc = true
		case proc && l == "call" && i+2 < len(raws) && strings.EqualFold(raws[i+1], "create"):
			line := strings.Trim(raws[i+2], `"'`)
			if k, v, ok := strings.Cut(line, "="); ok && strings.EqualFold(strings.TrimSpace(k), "commandline") {
				line = strings.Trim(strings.TrimSpace(v), `"'`)
			}
			return line, strings.TrimSpace(line) != ""
		}
	}
	return "", false
}

// cimCreate is the command line Invoke-CimMethod
// gives Win32_Process's Create in -Arguments @{CommandLine=...}.
func cimCreate(raws []string) (string, bool) {
	text := strings.Join(raws, " ")
	if !strings.Contains(strings.ToLower(text), "win32_process") {
		return "", false
	}
	m := reCommandLine.FindStringSubmatch(text)
	if m == nil {
		return "", false
	}
	line := strings.TrimSpace(m[1] + m[2] + m[3])
	return line, line != ""
}
