package permission

import (
	"os"
	"path"
	"strings"
)

// A script the line runs that the model may have written, in the project
// or Kyro's scratch folder, is read for what it stops and runs as another
// user: a stop of another program, or a scheduled task to run as SYSTEM,
// in a .bat file the line runs is asked about as the same command in the
// line is. Nothing else in it changes how the line is judged, so a build
// script run keeps the category its run has.

const (
	maxScriptSize  = 64 << 10 // a script larger than this is not read
	maxScriptReads = 16       // nor more than this many in a line
)

// scriptKind is how a script file runs, by its extension: "cmd" for .bat
// and .cmd, "ps1" for PowerShell's, "sh" for a shell script; "" for any
// other.
func scriptKind(name string) string {
	switch strings.ToLower(path.Ext(strings.ReplaceAll(name, `\`, "/"))) {
	case ".bat", ".cmd":
		return "cmd"
	case ".ps1":
		return "ps1"
	case ".sh", ".bash":
		return "sh"
	}
	return ""
}

// scriptOthers is what the script file a runs, read as kind, stops and
// runs as another user: one of at most maxScriptSize in the project or
// Kyro's scratch folder, judged aside (see aside). A script it runs in
// turn is read too, once.
func (cl *classifier) scriptOthers(a arg, kind string, cx *cmdCtx) ([]stopTarget, []userOnly) {
	if kind == "" || !a.known || cl.pe.remote {
		return nil, nil
	}
	abs, ok := cl.resolve(a, cx.sc)
	if !ok {
		return nil, nil
	}
	real := cl.pe.realPath(abs)
	if !cl.pe.insideReal(real) && !cl.pe.inScratchReal(real) || cl.scripts[real] || len(cl.scripts) >= maxScriptReads {
		return nil, nil
	}
	fi, err := statPath(real)
	if err != nil || !fi.Mode().IsRegular() || fi.Size() > maxScriptSize {
		return nil, nil
	}
	b, err := os.ReadFile(nativePath(real))
	if err != nil {
		return nil, nil
	}
	if cl.scripts == nil {
		cl.scripts = map[string]bool{}
	}
	cl.scripts[real] = true
	text := strings.ReplaceAll(string(b), "\r\n", "\n")
	return cl.aside(func() {
		switch kind {
		case "ps1":
			cl.psScript(text, cx)
		case "cmd":
			for _, line := range strings.Split(text, "\n") {
				if line = cmdLine(line); line != "" {
					cl.cmdScript(line, cx)
				}
			}
		default:
			cl.ps, cl.cmd = false, false // put back by aside
			cl.parseIn(text, cx.sc)
		}
	})
}

// cmdLine is a line of a .bat file as cmd runs it: without the @ that
// hides it; "" for a label, a comment or nothing.
func cmdLine(line string) string {
	line = strings.TrimLeft(strings.TrimSpace(line), "@")
	l := strings.ToLower(line)
	if line == "" || strings.HasPrefix(line, ":") || l == "rem" || strings.HasPrefix(l, "rem ") || strings.HasPrefix(l, "rem\t") {
		return ""
	}
	return line
}
