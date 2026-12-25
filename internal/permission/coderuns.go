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
// a Win32_Process made with [wmiclass] in PowerShell.
func codeRuns(t codeText) []string {
	var out []string
	if t.lang == "ps" {
		for _, m := range reWmiClassCreate.FindAllStringSubmatchIndex(t.raw, -1) {
			if t.atCode(m[0]) {
				out = append(out, t.sub(m, 1)+t.sub(m, 2))
			}
		}
	}
	return out
}

// codeFound is what code does that only the user can allow (see
// codeOnly), the command lines it starts judged as commands run in sc.
func (cl *classifier) codeFound(t codeText, sc *scope) []userOnly {
	for _, line := range codeRuns(t) {
		if strings.TrimSpace(line) != "" {
			cl.psScript(line, &cmdCtx{sc: sc})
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
