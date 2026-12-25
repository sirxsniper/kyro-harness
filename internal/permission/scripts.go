package permission

import (
	"os"
	"path"
	"strings"
)

// A script the line runs that the model may have written, in the project
// or Kyro's scratch folder, is read for what it stops and does that only
// the user can allow: a stop of another program, a scheduled task to run
// as SYSTEM, a change to a user account or keys pressed on the desktop, in
// a .bat file the line runs, is asked about as the same command in the
// line is. Nothing else in it changes how the line is judged, so a build
// script run keeps the category its run has.

const (
	maxScriptSize  = 64 << 10 // a script larger than this is not read
	maxScriptReads = 16       // nor more than this many in a line
)

// scriptKind is how a script file runs, by its extension: "cmd" for .bat
// and .cmd, "ps1" for PowerShell's, "sh" for a shell script, "py" for
// Python's, "js" and "vbs" for Node's or Windows Script Host's, "ahk" for
// AutoHotkey's; "" for any other.
func scriptKind(name string) string {
	switch strings.ToLower(path.Ext(strings.ReplaceAll(name, `\`, "/"))) {
	case ".bat", ".cmd":
		return "cmd"
	case ".ps1":
		return "ps1"
	case ".sh", ".bash":
		return "sh"
	case ".py", ".pyw":
		return "py"
	case ".js", ".mjs", ".cjs":
		return "js"
	case ".vbs", ".wsf":
		return "vbs"
	case ".ahk", ".ah2":
		return "ahk"
	}
	return ""
}

// scriptText is the text of the script file a: one of at most
// maxScriptSize in the project or Kyro's scratch folder, read once in a
// line, at most maxScriptReads of them. ok is false for any other.
func (cl *classifier) scriptText(a arg, cx *cmdCtx) (string, bool) {
	text, _, ok := cl.scriptRead(a, cx)
	return text, ok
}

// scriptRead is scriptText and the script's real path.
func (cl *classifier) scriptRead(a arg, cx *cmdCtx) (text, real string, ok bool) {
	if !a.known || cl.pe.remote {
		return "", "", false
	}
	abs, ok := cl.resolve(a, cx.sc)
	if !ok {
		return "", "", false
	}
	real = cl.pe.realPath(abs)
	if !cl.pe.insideReal(real) && !cl.pe.inScratchReal(real) || cl.scripts[real] || len(cl.scripts) >= maxScriptReads {
		return "", "", false
	}
	fi, err := statPath(real)
	if err != nil || !fi.Mode().IsRegular() || fi.Size() > maxScriptSize {
		return "", "", false
	}
	b, err := os.ReadFile(nativePath(real))
	if err != nil {
		return "", "", false
	}
	if cl.scripts == nil {
		cl.scripts = map[string]bool{}
	}
	cl.scripts[real] = true
	return strings.ReplaceAll(string(b), "\r\n", "\n"), real, true
}

// scriptOthers is what the script file a runs, read as kind, stops and
// does that only the user can allow (see scriptText), judged aside (see
// aside). A script it runs in turn is read too, once. Code of another
// language ("py", "js", "vbs", "applescript" or "code") is read as text
// (see codeOnly).
func (cl *classifier) scriptOthers(a arg, kind string, cx *cmdCtx) ([]stopTarget, []userOnly) {
	if kind == "" {
		return nil, nil
	}
	text, real, ok := cl.scriptRead(a, cx)
	if !ok {
		return nil, nil
	}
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
		case "sh":
			cl.ps, cl.cmd = false, false // put back by aside
			cl.parseIn(text, cx.sc)
		default:
			lang := kind
			if kind == "code" {
				lang = ""
			}
			t := readCode(text, lang)
			if !cl.pe.remote {
				t.pyDir = path.Dir(real) // Python looks for a module next to the script first
			}
			if found := cl.codeFound(t, cx.sc); len(found) > 0 {
				cl.textFinding(text, found)
			}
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
