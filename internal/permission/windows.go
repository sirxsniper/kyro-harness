package permission

import (
	"encoding/base64"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"mvdan.cc/sh/v3/syntax"
)

// Windows paths. On Windows every path Kyro compares is written one way:
// "/" for "\", a drive as Git Bash writes it ("C:\Users\x" and "C:/Users/x"
// are /c/users/x) and in lower case, since Windows ignores case. Calls to
// the system get the path back in its own form.

// winCanon writes a Windows path the one way Kyro compares them. The
// forms Windows reads as the same path are written as it: the long-path
// prefix (\\?\D:\x is D:\x, \\?\UNC\s\x is \\s\x), and the dots and
// spaces at a name's end, which Windows drops (.pi\skills.\x is
// .pi\skills\x, KYRO.md. is KYRO.md).
func winCanon(p string) string {
	p = strings.ReplaceAll(p, `\`, "/")
	if rest, ok := strings.CutPrefix(p, "//?/"); ok {
		switch {
		case len(rest) >= 2 && rest[1] == ':' && isDriveLetter(rest[0]):
			p = rest
		case len(rest) >= 4 && strings.EqualFold(rest[:4], "unc/"):
			p = "//" + rest[4:]
		}
	}
	if len(p) >= 2 && p[1] == ':' && isDriveLetter(p[0]) && (len(p) == 2 || p[2] == '/') {
		p = "/" + string(p[0]) + p[2:]
	}
	if strings.Contains(p, "./") || strings.Contains(p, " /") || strings.HasSuffix(p, ".") || strings.HasSuffix(p, " ") {
		parts := strings.Split(p, "/")
		for i, part := range parts {
			if t := strings.TrimRight(part, ". "); t != part && strings.Trim(part, ".") != "" && t != "" {
				parts[i] = t
			}
		}
		p = strings.Join(parts, "/")
	}
	return strings.ToLower(p)
}

func isDriveLetter(c byte) bool { return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' }

// nativePath is a path as the system's own calls take it: on Windows /c/x
// is c:/x again.
func nativePath(p string) string {
	if hostOS != "windows" {
		return p
	}
	if len(p) >= 2 && p[0] == '/' && isDriveLetter(p[1]) && (len(p) == 2 || p[2] == '/') {
		rest := p[2:]
		if rest == "" {
			rest = "/"
		}
		return string(p[1]) + ":" + rest
	}
	return p
}

// canon is p written the way this system's paths are compared.
func (e *pathEnv) canon(p string) string {
	if e.win {
		return winCanon(p)
	}
	return p
}

// isAbsPath reports an absolute path on the system the commands run on.
func isAbsPath(p string) bool {
	if hostOS == "windows" {
		return strings.HasPrefix(winCanon(p), "/")
	}
	return filepath.IsAbs(p)
}

func lstatPath(p string) (os.FileInfo, error) { return os.Lstat(nativePath(p)) }
func statPath(p string) (os.FileInfo, error)  { return os.Stat(nativePath(p)) }

func readLink(p string) (string, error) {
	r, err := os.Readlink(nativePath(p))
	if err != nil || hostOS != "windows" {
		return r, err
	}
	return winCanon(r), nil
}

// globPaths lists what an absolute glob matches now, as paths are compared
// here. It matches a part at a time, each folder it reads and each match
// counting as a step (see spend): through links to folders, a pattern of
// a few parts may reach millions of paths.
func (cl *classifier) globPaths(pattern string) []string {
	if cl.pe.remote {
		return nil // a host's folders are not read here
	}
	parts := strings.Split(pattern, "/")
	found := []string{parts[0]}
	for i, part := range parts[1:] {
		if !hasGlob(part) && i < len(parts)-2 {
			for j := range found {
				found[j] += "/" + part
			}
			continue
		}
		var next []string
		for _, f := range found {
			m, _ := filepath.Glob(nativePath(f + "/" + part))
			cl.spend(len(m) + 1)
			for _, p := range m {
				if hostOS == "windows" {
					p = winCanon(p)
				}
				next = append(next, p)
			}
		}
		found = next
	}
	return found
}

// Folders whose loss breaks Windows, under any drive.
var winSystemDirs = []string{"windows", "windows/system32", "program files", "program files (x86)", "programdata", "users", "boot", "recovery", "system volume information"}

// winCritical reports a canonical Windows path whose removal wrecks the
// machine or a user: a drive's root, a top folder of Windows, a user's
// profile (C:\Users\<name>), a share's root, or a glob that reaches one.
func winCritical(c string, homes ...string) bool {
	c = strings.ToLower(strings.TrimSuffix(c, "/"))
	if c == "" {
		c = "/"
	}
	check := func(c string) bool {
		if c == "/" || len(c) == 2 && c[0] == '/' && isDriveLetter(c[1]) {
			return true
		}
		for _, h := range homes {
			if h != "" && c == strings.ToLower(strings.TrimSuffix(h, "/")) {
				return true
			}
		}
		if len(c) > 3 && c[0] == '/' && isDriveLetter(c[1]) && c[2] == '/' {
			rest := c[3:]
			for _, d := range winSystemDirs {
				if rest == d {
					return true
				}
			}
			if u, ok := strings.CutPrefix(rest, "users/"); ok && u != "" && !strings.Contains(u, "/") {
				return true
			}
		}
		if strings.HasPrefix(c, "//") {
			if parts := strings.Split(c[2:], "/"); len(parts) <= 2 {
				return true // a share's root
			}
		}
		return false
	}
	if check(c) {
		return true
	}
	if !hasGlob(c) {
		return false
	}
	drive := "c"
	if len(c) >= 2 && c[0] == '/' && isDriveLetter(c[1]) {
		drive = string(c[1])
	}
	cands := []string{"/" + drive, "/" + drive + "/x", "/" + drive + "/.x", "/" + drive + "/users/x"}
	for _, d := range winSystemDirs {
		cands = append(cands, "/"+drive+"/"+d, "/"+drive+"/"+d+"/x")
	}
	for _, h := range homes {
		if h != "" {
			h = strings.ToLower(h)
			cands = append(cands, h, h+"/x", h+"/.x", h+"/documents")
		}
	}
	for _, cand := range cands {
		if ok, _ := pathMatch(c, cand); ok {
			return true
		}
	}
	return false
}

// rawArgs are a command's arguments as Windows reads them: quotes
// removed, backslashes kept (they separate folders there and escape
// nothing), variables as written ($env:USERPROFILE, %USERPROFILE%).
func (cl *classifier) rawArgs(args []arg) []string {
	var out []string
	var last *syntax.Word
	for _, a := range args {
		if a.word != nil && a.word == last {
			continue // one word bash split in several
		}
		last = a.word
		// "C:\ /MIR": to bash an escaped space, to Windows the end of a
		// path and the next argument.
		parts := strings.Split(cl.rawWord(a), `\ `)
		for i, p := range parts {
			if i < len(parts)-1 {
				p += `\`
			}
			if p != "" || len(parts) == 1 {
				out = append(out, p)
			}
		}
	}
	return out
}

func (cl *classifier) rawWord(a arg) string {
	if a.word == nil {
		return a.val
	}
	var b strings.Builder
	for _, p := range a.word.Parts {
		switch x := p.(type) {
		case *syntax.Lit:
			b.WriteString(x.Value)
		case *syntax.SglQuoted:
			b.WriteString(x.Value)
		case *syntax.DblQuoted:
			for _, q := range x.Parts {
				if l, ok := q.(*syntax.Lit); ok {
					b.WriteString(l.Value)
				} else {
					b.WriteString(text(cl.src, q.Pos(), q.End()))
				}
			}
		default:
			b.WriteString(text(cl.src, p.Pos(), p.End()))
		}
	}
	if g, ok := cl.groups[b.String()]; ok {
		return g // a group of a script judged in pieces
	}
	return b.String()
}

// looksWindows reports text written the Windows way: a drive, a
// backslash, a Windows variable.
func looksWindows(s string) bool {
	return strings.Contains(s, `\`) || len(s) >= 2 && s[1] == ':' && isDriveLetter(s[0]) ||
		strings.Contains(strings.ToLower(s), "$env:") || strings.Count(s, "%") >= 2
}

var winVarRe = regexp.MustCompile(`(?i)\$\{env:([a-z0-9_()]+)\}|\$env:([a-z0-9_]+(?:\(x86\))?)|%([a-z0-9_()]+)%|\$(home|pwd)\b`)

// winTarget is a path argument of a Windows command as the path it names,
// written as Kyro compares Windows paths: its variables (%USERPROFILE%,
// $env:SystemRoot, $HOME, ~) put in, made absolute against the folder the
// command runs in. ok is false when a part of it cannot be known; reg
// reports a registry key.
func (cl *classifier) winTarget(raw string, sc *scope) (p string, ok, reg bool) {
	raw = strings.TrimSpace(raw)
	l := strings.ToLower(raw)
	for _, pre := range []string{"microsoft.powershell.core\\filesystem::", "filesystem::"} {
		if strings.HasPrefix(l, pre) {
			raw, l = raw[len(pre):], l[len(pre):]
		}
	}
	for _, pre := range []string{"hklm:", "hkcu:", "hkcr:", "hku:", "hkcc:", "registry::", "hkey_"} {
		if strings.HasPrefix(l, pre) {
			return winCanon(raw), true, true
		}
	}
	home := cl.pe.home
	drive, homePath := "", home
	if len(home) >= 2 && home[0] == '/' && isDriveLetter(home[1]) && (len(home) == 2 || home[2] == '/') {
		drive, homePath = strings.ToUpper(home[1:2])+":", home[2:]
	}
	known := true
	sys := func(name, def string) string {
		if hostOS == "windows" {
			if v := os.Getenv(name); v != "" {
				return v
			}
		}
		return def
	}
	raw = winVarRe.ReplaceAllStringFunc(raw, func(m string) string {
		sub := winVarRe.FindStringSubmatch(m)
		name := strings.ToLower(sub[1] + sub[2] + sub[3] + sub[4])
		switch name {
		case "userprofile", "home":
			return home
		case "homedrive":
			return drive
		case "homepath":
			return homePath
		case "systemdrive":
			return sys("SystemDrive", "C:")
		case "systemroot", "windir":
			return sys("SystemRoot", `C:\Windows`)
		case "programfiles", "programw6432":
			return sys("ProgramFiles", `C:\Program Files`)
		case "programfiles(x86)":
			return sys("ProgramFiles(x86)", `C:\Program Files (x86)`)
		case "programdata", "allusersprofile":
			return sys("ProgramData", `C:\ProgramData`)
		case "public":
			return sys("PUBLIC", `C:\Users\Public`)
		case "appdata":
			return home + "/AppData/Roaming"
		case "localappdata":
			return home + "/AppData/Local"
		case "pwd":
			if sc.known {
				return sc.cwd
			}
		}
		known = false
		return m
	})
	if !known || strings.ContainsAny(raw, "$%`") {
		return "", false, false
	}
	switch {
	case raw == "~":
		raw = home
	case strings.HasPrefix(raw, "~/") || strings.HasPrefix(raw, `~\`):
		raw = home + raw[1:]
	}
	c := winCanon(raw)
	if c == "" {
		return "", false, false
	}
	if len(c) >= 2 && c[1] == ':' && sc.known {
		c = cl.pe.driveRelative(c, cl.pe.canon(sc.cwd)) // D:x, from D:'s current folder
	}
	if !strings.HasPrefix(c, "/") {
		if !sc.known {
			return "", false, false
		}
		c = cl.pe.canon(sc.cwd) + "/" + c
	}
	return path.Clean(c), true, false
}

// winHomes are the home folder's spellings in Kyro's Windows form.
func (cl *classifier) winHomes() []string {
	return []string{winCanon(cl.pe.home), winCanon(cl.pe.realHome)}
}

// winCriticalTarget reports a path whose removal wrecks the machine or the
// user, judged the Windows way and the way of this system.
func (cl *classifier) winCriticalTarget(c string) bool {
	if winCritical(c, cl.winHomes()...) || cl.pe.critical(c, true) {
		return true
	}
	for _, m := range cl.globPaths(c) {
		if winCritical(winCanon(cl.pe.realPath(m)), cl.winHomes()...) {
			return true
		}
	}
	return false
}

// psParam matches a PowerShell parameter the way PowerShell does: any case,
// any unambiguous start of its name. names list the parameter's full names.
func psParam(arg string, names ...string) bool {
	a := strings.ToLower(strings.TrimLeft(arg, "-/"))
	if i := strings.IndexByte(a, ':'); i >= 0 {
		a = a[:i]
	}
	if a == "" || !strings.HasPrefix(arg, "-") {
		return false
	}
	for _, n := range names {
		if strings.HasPrefix(n, a) {
			return true
		}
	}
	return false
}

// psArgs splits a PowerShell command's arguments into positional values
// and named parameters. valued lists the parameters that take a value
// (full names, lower case); others are switches.
func psArgs(raws []string, valued ...string) (pos []string, named map[string][]string, switches []string) {
	named = map[string][]string{}
	for i := 0; i < len(raws); i++ {
		r := raws[i]
		if strings.HasPrefix(r, "-") && len(r) > 1 && !isDigitsOrDot(r[1:]) {
			name := strings.ToLower(strings.TrimLeft(r, "-"))
			val, hasVal := "", false
			if j := strings.IndexByte(name, ':'); j >= 0 {
				name, val, hasVal = name[:j], r[strings.IndexByte(r, ':')+1:], true
			}
			full := ""
			if contains(valued, name) {
				full = name // -Name, before -NameSpace
			}
			for _, v := range valued {
				if full == "" && strings.HasPrefix(v, name) {
					full = v
				}
			}
			if full == "" {
				switches = append(switches, name)
				continue
			}
			if !hasVal && i+1 < len(raws) {
				i++
				val = raws[i]
			}
			named[full] = append(named[full], splitList(val)...)
			continue
		}
		pos = append(pos, splitList(r)...)
	}
	return pos, named, switches
}

func isDigitsOrDot(s string) bool { return strings.Trim(s, "0123456789.") == "" }

// splitList splits a PowerShell list ("a,b", "a," then "b").
func splitList(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// psItems are the items of a PowerShell array as psArgs splits it, without
// the @( ) around it and the quotes around each: bob and alice for
// @('bob','alice').
func psItems(vs []string) []string {
	out := make([]string, 0, len(vs))
	open := false
	for _, v := range vs {
		if strings.HasPrefix(v, "@(") {
			v, open = v[2:], true
		}
		if open && strings.HasSuffix(v, ")") && strings.Count(v, "(") < strings.Count(v, ")") {
			v, open = v[:len(v)-1], false
		}
		if v = strings.Trim(strings.TrimSpace(v), `"'`); v != "" {
			out = append(out, v)
		}
	}
	return out
}

func hasSwitch(switches []string, names ...string) bool {
	for _, s := range switches {
		for _, n := range names {
			if s != "" && strings.HasPrefix(n, s) {
				return true
			}
		}
	}
	return false
}

// cmdSwitch reports a cmd switch: /s, /q, /a:h.
func cmdSwitch(s string) bool {
	return len(s) >= 2 && s[0] == '/' && isDriveLetter(s[1]) && (len(s) == 2 || s[2] == ':')
}

// Windows commands, by what they do. PowerShell's own names and its
// aliases, cmd's commands and Windows' programs.
var (
	winStop = set("stop-process", "spps", "taskkill", "tskill", "stop-service", "spsv", "restart-service", "suspend-service",
		"stop-computer", "restart-computer", "logoff")
	winSystem = set("set-executionpolicy", "set-itemproperty", "sp", "new-itemproperty", "remove-itemproperty", "rp",
		"rename-itemproperty", "set-acl", "start-service", "sasv", "set-service", "new-service", "remove-service", "regedit",
		"bcdedit", "bootrec", "bcdboot", "fsutil", "cacls", "takeown", "setx", "runas", "dism", "sfc", "manage-bde", "netsh",
		"powercfg", "mountvol", "label", "install-module", "uninstall-module", "install-package", "uninstall-package",
		"remove-appxpackage", "add-appxpackage", "register-scheduledtask", "unregister-scheduledtask", "set-date", "set-timezone",
		"rename-computer", "add-computer", "remove-computer", "enable-windowsoptionalfeature", "disable-windowsoptionalfeature",
		"set-mppreference", "add-mppreference", "remove-mppreference", "set-netfirewallprofile", "new-netfirewallrule",
		"set-netfirewallrule", "remove-netfirewallrule", "enable-psremoting", "disable-netadapter", "set-netipaddress",
		"initialize-disk", "set-disk", "new-partition", "resize-partition", "set-partition", "mount-diskimage", "dismount-diskimage")
	winDisaster = set("format-volume", "clear-disk", "remove-partition")
	wmiStops    = set("invoke-cimmethod", "icim", "invoke-wmimethod", "iwmi", "remove-ciminstance", "rcim", "remove-wmiobject", "rwmi")
	winUnclear  = set("invoke-expression", "iex", "invoke-command", "icm", "wmic", "diskpart", "start-job", "sajb", "start-threadjob")
	winDeletes  = set("remove-item", "ri", "del", "erase", "rd", "clear-content", "clc", "clear-item", "cli", "clear-recyclebin")
	winWrites   = set("set-content", "add-content", "ac", "out-file", "new-item", "ni", "copy-item", "cpi", "copy", "move-item",
		"mi", "move", "rename-item", "rni", "ren", "set-item", "si", "expand-archive", "compress-archive", "tee-object",
		"export-csv", "export-clixml", "xcopy", "robocopy", "mklink")
	winReads = set("get-content", "gc", "select-string", "sls")
)

// PowerShell's short aliases that are also common programs elsewhere (ri
// is Ruby's documentation, iex Elixir's shell, gc and net other tools):
// read as PowerShell's only on Windows, in a PowerShell or cmd script, or
// with arguments written the Windows way.
var winShortAliases = set("ri", "gc", "ac", "sc", "sp", "si", "ni", "mi", "rp", "cli", "clc", "iex", "icm", "sls", "spps",
	"sasv", "spsv", "saps", "sajb", "cpi", "rni", "iwr", "irm", "start", "net", "label")

// credReads are the ways to read the passwords and keys in Windows
// Credential Manager: its functions, and the PowerShell command that wraps
// them. credRunners are the programs that run code given to them, which may
// call one.
var (
	credReads   = regexp.MustCompile(`(?i)\bcred(read|enumerate)(a|w|domaincredentials[aw]?)?\b|\bget-storedcredential\b`)
	credRunners = regexp.MustCompile(`(?i)^(\S*[/\\])?(powershell|pwsh|python[0-9.]*|py|node|deno|bun|ruby|perl|php|cscript|wscript|uv|go)(\.exe)?(\s|$)|^(add-type|get-storedcredential|\[)`)
)

// readsCredStore reports a line that reads Windows Credential Manager, where
// Kyro keeps its keys: asked every time, as a read of its keys.json is. A
// line that only names a function, such as a search, does not.
func readsCredStore(command string, fs []Finding) bool {
	if !credReads.MatchString(command) {
		return false
	}
	for _, f := range fs {
		if f.Category == CatUnclear || credRunners.MatchString(f.effText) || credRunners.MatchString(f.cmdText) {
			return true
		}
	}
	return false
}

// windows judges Windows commands: PowerShell's, cmd's and Windows'
// programs; prog is the program as written (sc.exe). Their paths are read
// the Windows way (see winTarget).
func (cl *classifier) windows(base, prog string, args []arg, cx *cmdCtx) (result, bool) {
	sc := cx.sc
	raws := cl.rawArgs(args)
	if winShortAliases[base] && hostOS != "windows" && !cl.ps && !looksWindows(strings.Join(raws, " ")) {
		return result{}, false
	}
	verbIs := func(vs ...string) bool {
		for _, r := range raws {
			if strings.HasPrefix(r, "-") || strings.HasPrefix(r, "/") {
				continue
			}
			return contains(vs, strings.ToLower(r))
		}
		return false
	}
	switch {
	case base == "cmd":
		return cl.cmdShell(raws, cx), true
	case winDeletes[base] || base == "rmdir" && winRecursive(raws):
		return cl.winDelete(base, raws, sc), true
	case winDisaster[base]:
		return result{cat: CatDisaster}, true
	case base == "format":
		for _, r := range raws {
			if len(r) >= 2 && r[1] == ':' && isDriveLetter(r[0]) || strings.HasPrefix(strings.ToLower(r), "/fs") {
				return result{cat: CatDisaster}, true
			}
		}
		return result{cat: CatSystem}, true
	case winStop[base]:
		return result{cat: CatStop, stops: cl.winStops(base, raws, cx)}, true
	case base == "runas":
		return cl.runas(raws, cx), true
	case base == "register-scheduledtask" || base == "set-scheduledtask":
		return scheduledTask(raws, cx.src+"\n"+strings.Join(raws, " "), cl.pe.home), true
	case base == "psexec" || base == "psexec64" || base == "paexec":
		return cl.psexec(raws, cx)
	case psAccountCmds[base]:
		return psAccount(base, raws), true
	case base == "new-service" || base == "set-service":
		if r, ok := cl.psService(base, raws, cx); ok {
			return r, true
		}
		return result{cat: CatSystem}, true
	case winSystem[base]:
		return result{cat: CatSystem}, true
	case base == "wmic":
		r := result{cat: CatUnclear, stops: wmicStops(raws)}
		if act, ok := wmicAccount(raws); ok {
			r.merge(accountResult(act))
		}
		if line, ok := wmicCreate(raws); ok {
			cl.programLine(line, cx) // the process it starts runs this command line
		}
		return r, true
	case wmiStops[base]:
		if r, ok := cl.wmiStop(base, raws, cx); ok {
			return r, true
		}
	case base == "invoke-expression" || base == "iex":
		line := raws
		if len(line) > 0 && psParam(line[0], "command") {
			line = line[1:]
		}
		if len(line) > 0 && allKnown(args) {
			cl.psScript(strings.Join(line, " "), cx) // the text it runs, written out
		}
		return result{cat: CatUnclear}, true
	case winUnclear[base]:
		return result{cat: CatUnclear}, true
	case base == "reg":
		switch {
		case verbIs("query"):
			return result{cat: CatShell, ro: true}, true
		case verbIs("export", "save"):
			pos, _, _ := psArgs(raws)
			if len(pos) >= 3 {
				return result{cat: cl.winWriteCat(pos[2], sc)}, true
			}
		}
		return result{cat: CatSystem}, true
	case base == "sc":
		switch {
		case verbIs("stop", "pause"):
			return result{cat: CatStop}, true
		case verbIs("query", "queryex", "qc", "qdescription", "getdisplayname", "getkeyname", "enumdepend", "sdshow"):
			return result{cat: CatShell, ro: true}, true
		case verbIs("create", "config") && (!cl.ps || cl.cmd || strings.HasSuffix(strings.ToLower(prog), ".exe")):
			// In PowerShell, plain sc is Set-Content's alias, as below.
			if r, ok := cl.scService(raws, cx); ok {
				return r, true
			}
			return result{cat: CatSystem}, true
		case verbIs("start", "config", "create", "delete", "failure", "sdset", "privs", "description", "continue"):
			return result{cat: CatSystem}, true
		}
		return cl.winWrite("set-content", raws, sc), true // PowerShell's sc: Set-Content
	case base == "net" || base == "net1":
		if r, ok := netAccount(raws); ok {
			return r, true
		}
		switch {
		case verbIs("stop", "pause"):
			return result{cat: CatStop}, true
		case verbIs("start", "user", "localgroup", "group", "share", "accounts", "continue"):
			for _, r := range raws[1:] {
				if !strings.HasPrefix(r, "/") || verbIs("start", "continue") {
					return result{cat: CatSystem}, true
				}
			}
		}
		return result{cat: CatShell}, true
	case base == "cmdkey":
		for _, r := range raws { // /list shows names, never a password
			if len(r) > 1 && r[0] == '/' && !contains([]string{"/list", "/?"}, strings.SplitN(strings.ToLower(r), ":", 2)[0]) {
				return result{cat: CatSystem}, true
			}
		}
		return result{cat: CatShell}, true
	case base == "icacls":
		for _, r := range raws {
			lr := strings.ToLower(r)
			if contains([]string{"/grant", "/deny", "/remove", "/setowner", "/reset", "/inheritance", "/setintegritylevel", "/restore", "/substitute"}, strings.SplitN(lr, ":", 2)[0]) {
				return result{cat: CatSystem}, true
			}
		}
		return result{cat: CatShell, ro: true}, true
	case base == "schtasks":
		return cl.schtasks(raws, cx), true
	case base == "winget" || base == "choco" || base == "scoop":
		if verbIs("install", "uninstall", "remove", "upgrade", "update", "add", "import", "reset", "pin", "source", "bucket") {
			return result{cat: CatSystem}, true
		}
		return result{cat: CatShell}, true
	case base == "chkdsk":
		for _, r := range raws {
			if contains([]string{"/f", "/r", "/x", "/b"}, strings.ToLower(r)) {
				return result{cat: CatSystem}, true
			}
		}
		return result{cat: CatShell}, true
	case base == "vssadmin" || base == "wbadmin":
		switch {
		case verbIs("delete"):
			return result{cat: CatDelete}, true
		case verbIs("list", "get"):
			return result{cat: CatShell}, true
		}
		return result{cat: CatSystem}, true
	case base == "wevtutil":
		if verbIs("cl", "clear-log") {
			return result{cat: CatDelete}, true
		}
		return result{cat: CatShell}, true
	case base == "clear-eventlog":
		return result{cat: CatDelete}, true
	case base == "start" && (!cl.ps || cl.cmd):
		return cl.cmdStart(args, cx), true
	case base == "start-process" || base == "saps" || base == "start":
		pos, named, _ := psArgs(raws, "filepath", "argumentlist", "verb", "workingdirectory", "credential", "redirectstandardoutput", "redirectstandardinput", "redirectstandarderror", "windowstyle")
		if line := startLine(pos, named); len(line) > 0 && literalWords(line) {
			cl.psScript(strings.Join(line, " "), cx) // the program it starts, as it runs
		}
		if r, ok := startElevated(pos, named); ok {
			return r, true
		}
		if len(named["argumentlist"]) > 0 {
			return result{cat: CatUnclear}, true // a program with arguments nobody reads here
		}
		r := result{cat: CatShell}
		for _, k := range []string{"redirectstandardoutput", "redirectstandarderror"} {
			for _, v := range named[k] {
				r.meet(cl.winWriteCat(v, sc))
			}
		}
		return r, true
	case base == "invoke-webrequest" || base == "iwr" || base == "invoke-restmethod" || base == "irm":
		_, named, _ := psArgs(raws, "uri", "method", "body", "infile", "outfile", "headers", "contenttype", "credential", "form", "proxy", "useragent", "websession", "sessionvariable", "certificate", "token")
		r := result{cat: CatShell}
		for _, m := range named["method"] {
			if m := strings.ToUpper(m); m != "GET" && m != "HEAD" && m != "OPTIONS" {
				r.meet(CatLeave)
			}
		}
		if len(named["body"]) > 0 || len(named["infile"]) > 0 || len(named["form"]) > 0 {
			r.meet(CatLeave)
		}
		for _, f := range named["infile"] {
			if c, ok, _ := cl.winTarget(f, sc); ok && cl.pe.secret(c) {
				r.meet(CatSecrets)
			}
		}
		for _, o := range named["outfile"] {
			r.meet(cl.winWriteCat(o, sc))
		}
		return r, true
	case winWrites[base]:
		return cl.winWrite(base, raws, sc), true
	case winReads[base] || base == "type" && len(raws) > 0 && looksWindows(strings.Join(raws, " ")):
		pos, named, _ := psArgs(raws, "path", "literalpath", "lp", "pspath", "pattern", "encoding", "include", "exclude", "filter", "totalcount", "tail", "head", "readcount", "delimiter", "stream")
		r := result{cat: CatShell}
		targets := append(append(append([]string(nil), named["path"]...), named["literalpath"]...), named["lp"]...)
		if base == "select-string" || base == "sls" {
			if len(named["pattern"]) == 0 && len(pos) > 0 {
				pos = pos[1:]
			}
		}
		for _, t := range append(targets, pos...) {
			if c, ok, _ := cl.winTarget(t, sc); ok && (cl.pe.secret(c) || cl.pe.holdsSecret(c)) {
				r.cat = CatSecrets
			} else if !ok && rawSecretHint(t) {
				r.cat = CatSecrets
			}
		}
		return r, true
	}
	return result{}, false
}

// winRecursive reports Windows' "and everything below": cmd's /s,
// PowerShell's -Recurse.
func winRecursive(raws []string) bool {
	for _, r := range raws {
		if strings.EqualFold(r, "/s") || psParam(r, "recurse") && len(strings.TrimLeft(r, "-")) >= 1 && !psParam(r, "readonly") {
			return true
		}
	}
	return false
}

// winDelete judges Remove-Item and its aliases (ri, del, erase, rd, rmdir),
// cmd's del and rd, and Clear-Content: a drive, Windows' own folders, the
// home folder or a user's profile is a disaster; a registry key changes the
// system; otherwise it deletes, inside the project when every path is.
func (cl *classifier) winDelete(base string, raws []string, sc *scope) result {
	var targets []string
	whatIf := false
	if base == "del" || base == "erase" || base == "rd" || base == "rmdir" {
		// cmd's: /s /q /f /a:h are switches, the rest paths. As PowerShell
		// aliases they take -Path and friends.
		for i := 0; i < len(raws); i++ {
			r := raws[i]
			switch {
			case cmdSwitch(r):
			case strings.HasPrefix(r, "-") && len(r) > 1:
				if psParam(r, "whatif") {
					whatIf = true
				}
				if psParam(r, "path", "literalpath", "lp", "pspath", "filter", "include", "exclude", "credential", "stream") && !strings.Contains(r, ":") && i+1 < len(raws) {
					i++
					if psParam(r, "path", "literalpath", "lp", "pspath") {
						targets = append(targets, splitList(raws[i])...)
					}
				}
			default:
				targets = append(targets, splitList(r)...)
			}
		}
	} else {
		pos, named, switches := psArgs(raws, "path", "literalpath", "lp", "pspath", "filter", "include", "exclude", "credential", "stream")
		targets = append(append(append(append(pos, named["path"]...), named["literalpath"]...), named["lp"]...), named["pspath"]...)
		whatIf = hasSwitch(switches, "whatif")
	}
	if whatIf {
		return result{cat: CatShell}
	}
	r := result{cat: CatDelete, inside: len(targets) > 0 && !cl.distrust}
	scratch := len(targets) > 0 && !cl.distrust
	for _, t := range targets {
		c, ok, reg := cl.winTarget(t, sc)
		switch {
		case reg:
			r.meet(CatSystem)
			k := strings.TrimRight(strings.ReplaceAll(c, "registry::", ""), "/")
			if !strings.Contains(strings.TrimPrefix(k, "hkey_"), "/") || strings.Count(k, "/") <= 1 && (strings.HasSuffix(k, "/software") || strings.HasSuffix(k, "/system")) {
				return result{cat: CatDisaster} // a whole hive, or its software or system key
			}
			r.inside, scratch = false, false
		case !ok:
			r.inside, scratch = false, false
		default:
			if cl.pe.kyroDeleteHit(c) {
				return result{cat: CatKyroDelete}
			}
			if cl.winCriticalTarget(c) {
				return result{cat: CatDisaster}
			}
			if !cl.pe.inside(c) {
				r.inside = false
			}
			if !cl.pe.inScratch(c) {
				scratch = false
			}
		}
	}
	if scratch && r.cat == CatDelete {
		return result{cat: CatShell}
	}
	if r.cat != CatDelete {
		r.inside = false
	}
	return r
}

// winWriteCat judges a write to a path given the Windows way.
func (cl *classifier) winWriteCat(raw string, sc *scope) Category {
	c, ok, reg := cl.winTarget(raw, sc)
	switch {
	case reg:
		return CatSystem
	case !ok:
		return CatUnclear
	}
	return cl.writeCat(arg{val: c, known: true}, sc)
}

// winWrite judges PowerShell's and cmd's commands that write files: where
// they write, what links they make, what they move away.
func (cl *classifier) winWrite(base string, raws []string, sc *scope) result {
	r := result{cat: CatShell, secrets: true}
	write := func(t string) { r.meet(cl.winWriteCat(t, sc)) }
	source := func(t string) {
		if c, ok, _ := cl.winTarget(t, sc); ok && (cl.pe.secret(c) || cl.pe.holdsSecret(c)) {
			r.meet(CatSecrets)
		} else if !ok && rawSecretHint(t) {
			r.meet(CatSecrets)
		}
	}
	switch base {
	case "copy", "xcopy", "move":
		var pos []string
		for _, x := range raws {
			if !cmdSwitch(x) && !strings.HasPrefix(x, "-") {
				pos = append(pos, x)
			}
		}
		dest := "."
		if len(pos) >= 2 {
			dest, pos = pos[len(pos)-1], pos[:len(pos)-1]
		}
		write(dest)
		for _, s := range pos {
			source(s)
			if base == "move" {
				cl.leaving(func() { write(s) })
			}
		}
	case "robocopy":
		var pos []string
		mirror, moves := false, false
		for _, x := range raws {
			lx := strings.ToLower(x)
			switch {
			case lx == "/mir" || lx == "/purge":
				mirror = true
			case lx == "/move" || lx == "/mov":
				moves = true
			case strings.HasPrefix(x, "/"):
			default:
				pos = append(pos, x)
			}
		}
		if len(pos) >= 2 {
			source(pos[0])
			write(pos[1])
			if mirror {
				// It deletes what the source lacks: a mirror onto a drive or
				// home wipes it.
				if c, ok, _ := cl.winTarget(pos[1], sc); ok && cl.winCriticalTarget(c) {
					return result{cat: CatDisaster}
				}
				r.meet(CatDelete)
			}
			if moves {
				cl.leaving(func() { write(pos[0]) })
				r.meet(CatDelete)
			}
		}
	case "mklink":
		var pos []string
		for _, x := range raws {
			if !cmdSwitch(x) {
				pos = append(pos, x)
			}
		}
		cl.linked = true
		if len(pos) >= 2 {
			write(pos[0])
			if c, ok, _ := cl.winTarget(pos[1], sc); !ok {
				r.meet(CatUnclear)
			} else {
				r.meet(cl.linkTarget(arg{val: c, known: true}, sc))
				cl.noteLink(pos[0], c, sc)
			}
		} else {
			r.meet(CatUnclear)
		}
	default:
		pos, named, _ := psArgs(raws, "path", "literalpath", "lp", "pspath", "destination", "destinationpath", "value", "target",
			"itemtype", "type", "name", "newname", "filepath", "encoding", "include", "exclude", "filter", "credential", "stream", "inputobject")
		dests := append(append(append(append(append([]string(nil), named["path"]...), named["literalpath"]...), named["lp"]...), named["filepath"]...), named["destinationpath"]...)
		switch base {
		case "copy-item", "cpi", "move-item", "mi":
			srcs := append(dests, pos...)
			d := named["destination"]
			if len(d) == 0 && len(srcs) >= 2 {
				d, srcs = srcs[len(srcs)-1:], srcs[:len(srcs)-1]
			}
			if len(d) == 0 {
				d = []string{"."}
			}
			for _, x := range d {
				write(x)
			}
			r.meet(cl.winSkillInto(srcs, d, sc))
			for _, s := range srcs {
				source(s)
				if base == "move-item" || base == "mi" {
					cl.leaving(func() { write(s) }) // out of a skill folder: gone from there (see mv)
				}
			}
		case "expand-archive":
			if len(named["destinationpath"]) == 0 {
				// Its second word, or the first after -Path, is where it
				// unpacks (Expand-Archive a.zip .pi\skills); else here.
				at := 1
				if len(named["path"])+len(named["literalpath"])+len(named["lp"]) > 0 {
					at = 0
				}
				if len(pos) > at {
					write(pos[at])
				} else {
					write(".")
				}
			}
			for _, x := range named["destinationpath"] {
				write(x)
			}
		case "compress-archive":
			for _, x := range named["destinationpath"] {
				write(x)
			}
			if len(named["destinationpath"]) == 0 && len(pos) >= 2 {
				write(pos[1])
			}
			for _, s := range append(named["path"], named["literalpath"]...) {
				source(s)
			}
		default: // set-content, add-content, out-file, new-item, rename-item, set-item, tee-object, export-*
			named0 := len(dests) > 0
			if len(dests) == 0 && len(pos) > 0 {
				dests = pos[:1]
			}
			if base == "rename-item" || base == "rni" || base == "ren" {
				// The item takes the new name in its folder (Rename-Item
				// kyro.txt KYRO.md writes KYRO.md); what it had is gone, as
				// with a move.
				nn := named["newname"]
				switch {
				case len(nn) > 0:
				case named0 && len(pos) > 0:
					nn = pos[:1]
				case !named0 && len(pos) > 1:
					nn = pos[1:2]
				}
				for _, x := range dests {
					for _, n := range nn {
						if c, ok, reg := cl.winTarget(x, sc); ok && !reg {
							write(path.Dir(strings.TrimRight(c, "/")) + "/" + n)
						}
					}
					cl.leaving(func() { write(x) })
				}
				break
			}
			for _, x := range dests {
				write(x)
				if n := named["name"]; len(n) > 0 && (base == "new-item" || base == "ni") {
					write(strings.TrimRight(x, `\/`) + `\` + n[0])
				}
			}
			if t := named["itemtype"]; (base == "new-item" || base == "ni") && len(t) > 0 {
				switch strings.ToLower(t[0]) {
				case "symboliclink", "junction", "hardlink":
					cl.linked = true
					for _, v := range append(named["target"], named["value"]...) {
						if c, ok, _ := cl.winTarget(v, sc); !ok {
							r.meet(CatUnclear)
						} else {
							r.meet(cl.linkTarget(arg{val: c, known: true}, sc))
							for _, x := range dests {
								cl.noteLink(x, c, sc)
							}
						}
					}
				}
			}
		}
	}
	return r
}

// noteLink notes a link mklink or New-Item makes at raw (PowerShell's or
// cmd's path) to target (as compared here): later writes in the line
// through it land there (see throughLinks), as after ln -s.
func (cl *classifier) noteLink(raw, target string, sc *scope) {
	c, ok, reg := cl.winTarget(raw, sc)
	if !ok || reg {
		return
	}
	if cl.links == nil {
		cl.links = map[string]string{}
	}
	cl.links[c] = target
}

// winSkillInto is skillInto for Copy-Item and Move-Item, whose sources
// and destinations are PowerShell's paths: Copy-Item -Recurse x\skills
// .claude\ writes .claude\skills.
func (cl *classifier) winSkillInto(srcs, dests []string, sc *scope) Category {
	var names, into []string
	for _, s := range srcs {
		if c, ok, reg := cl.winTarget(s, sc); ok && !reg && !hasGlob(c) {
			names = append(names, path.Base(strings.TrimRight(c, "/")))
		}
	}
	for _, d := range dests {
		c, ok, reg := cl.winTarget(d, sc)
		if !ok || reg {
			continue
		}
		isDir := len(srcs) > 1 || strings.HasSuffix(d, `\`) || strings.HasSuffix(d, "/")
		if !isDir && !cl.pe.remote {
			fi, err := statPath(c)
			isDir = err == nil && fi.IsDir()
		}
		if isDir || !cl.inSkillDir(c) {
			into = append(into, c)
		}
	}
	return cl.skillIntoAbs(names, into)
}

// cmdShell judges cmd: the line after /c (or /k), also one joined to it
// (/ctaskkill), is run, and judged in turn the Windows way; without one,
// cmd reads its commands from standard input.
func (cl *classifier) cmdShell(raws []string, cx *cmdCtx) result {
	for i, r := range raws {
		sw := strings.ToLower(r)
		if strings.HasPrefix(sw, "//") {
			sw = sw[1:] // //c from Git Bash
		}
		if len(sw) >= 2 && sw[0] == '/' && strings.IndexByte("ckr", sw[1]) >= 0 {
			words := raws[i+1:]
			if joined := r[len(r)-len(sw)+2:]; joined != "" {
				words = append([]string{joined}, words...)
			}
			line := strings.Join(words, " ")
			if line == "" {
				return result{cat: CatShell}
			}
			cl.cmdScript(line, cx)
			return result{cat: CatShell}
		}
		if !strings.HasPrefix(r, "/") {
			break
		}
	}
	return cl.stdinCode(cx, true)
}

// psScript judges a PowerShell script, its names read as PowerShell's,
// and its text (see psText).
func (cl *classifier) psScript(script string, cx *cmdCtx) {
	saved, savedCmd := cl.ps, cl.cmd
	cl.ps, cl.cmd = true, false
	cl.parseIn(script, cx.sc)
	cl.ps, cl.cmd = saved, savedCmd
	cl.psText(script, cx.sc)
}

// psStdin judges PowerShell reading its commands from standard input (see
// stdinCode), their text read too (see psText).
func (cl *classifier) psStdin(cx *cmdCtx) result {
	code, r, ok := cl.stdinBody(cx)
	if ok {
		cl.shellIn(code, cx)
		cl.psText(code, cx.sc)
	}
	return r
}

// encodedScript is the script -EncodedCommand gives PowerShell: base64 of
// its UTF-16 text; ok is false when it is not that.
func encodedScript(v string) (string, bool) {
	b, err := base64.StdEncoding.DecodeString(strings.Trim(v, `"'`))
	if err != nil || len(b) == 0 || len(b)%2 != 0 {
		return "", false
	}
	u := make([]uint16, len(b)/2)
	for i := range u {
		u[i] = uint16(b[2*i]) | uint16(b[2*i+1])<<8
	}
	s := string(utf16.Decode(u))
	return s, utf8.ValidString(s) && !strings.ContainsRune(s, 0)
}

// programLine judges the command line a process is started with (WMI's
// and CIM's Win32_Process Create, ShellExecute, Process.Start): its first
// word is a program, never PowerShell's alias or function, so it is read
// as cmd /c reads a line, sc as sc.exe and not as Set-Content.
func (cl *classifier) programLine(line string, cx *cmdCtx) {
	cl.cmdScript(line, cx)
}

// cmdScript judges a cmd script (cmd /c), its names read as Windows' and
// start as cmd's own.
func (cl *classifier) cmdScript(script string, cx *cmdCtx) {
	saved, savedCmd := cl.ps, cl.cmd
	cl.ps, cl.cmd = true, true
	cl.parseIn(script, cx.sc)
	cl.ps, cl.cmd = saved, savedCmd
}

// cmdStart judges cmd's start, which Git Bash's start runs too: the words
// after its own switches and a title in quotes are the program it starts
// and that program's words, judged as cmd runs them. None of them is
// start's own, as with PowerShell's start (Start-Process).
func (cl *classifier) cmdStart(args []arg, cx *cmdCtx) result {
	var line []string
	var last *syntax.Word
	titled := false
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a.word != nil && a.word == last {
			continue
		}
		last = a.word
		raw := cl.rawWord(a)
		if line == nil {
			sw := strings.ToLower(strings.Replace(raw, "//", "/", 1))
			switch {
			case !titled && (raw == "" || quotedWord(a.word)):
				titled = true // the window's title
				continue
			case sw == "/d" || sw == "/node" || sw == "/affinity" || sw == "/machine":
				i++
				continue
			case startSwitches[sw] || strings.HasPrefix(sw, "/d") && len(sw) > 2:
				continue
			}
		}
		line = append(line, raw)
	}
	if len(line) > 0 {
		cl.cmdScript(strings.Join(line, " "), cx)
	}
	return result{cat: CatShell}
}

// startSwitches are cmd's start's switches that take no value.
var startSwitches = set("/b", "/i", "/min", "/max", "/wait", "/separate", "/shared", "/low", "/normal", "/high", "/realtime",
	"/abovenormal", "/belownormal")

// quotedWord reports a word written in quotes, all of it.
func quotedWord(w *syntax.Word) bool {
	if w == nil || len(w.Parts) != 1 {
		return false
	}
	switch w.Parts[0].(type) {
	case *syntax.DblQuoted, *syntax.SglQuoted:
		return true
	}
	return false
}

// literalWords reports words written out, each (see literalRaw).
func literalWords(ws []string) bool {
	for _, w := range ws {
		if !literalRaw(w) {
			return false
		}
	}
	return true
}

// psFile judges PowerShell running a script file (-File, a .ps1), read
// for what it stops and runs as another user (see scriptOthers).
func (cl *classifier) psFile(a arg, cx *cmdCtx) result {
	r := cl.scriptRun(a, cx, false)
	r.others(cl.scriptOthers(a, "ps1", cx))
	return r
}

// pwsh judges powershell and pwsh: the text after -Command (or a plain
// first argument) is a script, judged in turn; -File runs a script file;
// an encoded command cannot be read.
func (cl *classifier) pwsh(args []arg, cx *cmdCtx) result {
	raws := cl.rawArgs(args)
	for i := 0; i < len(raws); i++ {
		v := raws[i]
		if v == "-" {
			return cl.psStdin(cx)
		}
		if !strings.HasPrefix(v, "-") && !strings.HasPrefix(v, "/") {
			if strings.HasSuffix(strings.ToLower(v), ".ps1") {
				return cl.psFile(arg{val: v, known: true}, cx)
			}
			cl.psScript(strings.Join(raws[i:], " "), cx)
			return result{cat: CatShell}
		}
		name := strings.ToLower(strings.TrimLeft(v, "-/"))
		name, val, hasVal := strings.Cut(name, ":")
		switch {
		case name == "c" || len(name) >= 2 && strings.HasPrefix("command", name):
			rest := raws[i+1:]
			if hasVal {
				rest = append([]string{v[strings.IndexByte(v, ':')+1:]}, rest...)
			}
			if len(rest) == 0 {
				return result{cat: CatShell}
			}
			if rest[0] == "-" {
				return cl.psStdin(cx)
			}
			cl.psScript(strings.Join(rest, " "), cx)
			return result{cat: CatShell}
		case name == "ex" || name == "ep" || len(name) >= 3 && strings.HasPrefix("executionpolicy", name):
			if !hasVal {
				i++
			}
		case name == "e" || name == "ec" || len(name) >= 2 && strings.HasPrefix("encodedcommand", name) || len(name) >= 3 && strings.HasPrefix("encodedarguments", name):
			// Unclear, and what the script written out does is judged too:
			// after a space or a colon (-enc:...), as written (base64
			// tells its capitals apart).
			enc := ""
			if hasVal {
				enc = v[strings.IndexByte(v, ':')+1:]
			} else if i+1 < len(raws) {
				enc = raws[i+1]
			}
			if script, ok := encodedScript(enc); ok && !(len(name) >= 8 && strings.HasPrefix("encodedarguments", name)) {
				cl.psScript(script, cx)
			}
			return result{cat: CatUnclear}
		case name == "f" || len(name) >= 2 && strings.HasPrefix("file", name):
			if hasVal {
				return cl.psFile(arg{val: v[strings.IndexByte(v, ':')+1:], known: true}, cx)
			}
			if i+1 < len(raws) {
				return cl.psFile(arg{val: raws[i+1], known: true}, cx)
			}
			return result{cat: CatShell}
		case name == "wd" || len(name) >= 2 && strings.HasPrefix("workingdirectory", name):
			d := val
			if !hasVal && i+1 < len(raws) {
				i++
				d = raws[i]
			}
			if c, ok, _ := cl.winTarget(d, cx.sc); ok {
				cx = cl.inFolder(cx, arg{val: c, known: true})
			} else {
				cx = cl.inFolder(cx, arg{})
			}
		case name == "w" || len(name) >= 2 && strings.HasPrefix("windowstyle", name),
			name == "v" || len(name) >= 2 && strings.HasPrefix("version", name),
			name == "if" || name == "of" || len(name) >= 3 && (strings.HasPrefix("inputformat", name) || strings.HasPrefix("outputformat", name)),
			len(name) >= 3 && (strings.HasPrefix("configurationname", name) || strings.HasPrefix("settingsfile", name) || strings.HasPrefix("custompipename", name)):
			if !hasVal {
				i++
			}
		}
	}
	return cl.psStdin(cx)
}

// reCallOp is PowerShell's call operator (& or .) that starts a statement.
var reCallOp = regexp.MustCompile(`(^|[;|\n])\s*[&.]\s+`)

// psPieces judges a PowerShell or cmd script bash cannot parse, in pieces,
// for what it stops and does that only the user can allow (see userOnly)
// only: each ( ) and { } group on its own, then the script with a word in
// each group's place (whose raw word is the group) and without the call
// operator & or . that starts a statement. A .Kill() or .Terminate() call
// stops the processes the script names written out (see killedProcs).
func (cl *classifier) psPieces(src string, sc *scope) (stops []stopTarget, only []userOnly) {
	stops, only = cl.aside(func() {
		rest, groups := psGroups(src)
		if cl.groups == nil {
			cl.groups = map[string]string{}
		}
		for _, g := range groups {
			word := fmt.Sprintf("KyroGroup%dQ", len(cl.groups))
			cl.groups[word] = g
			rest = strings.Replace(rest, "\x00", word, 1)
			in := strings.TrimLeft(g, "$@")
			cl.parseIn(in[1:len(in)-1], sc)
		}
		if rest = reCallOp.ReplaceAllString(rest, "$1"); rest != src {
			cl.parseIn(rest, sc)
		}
	})
	if reKillCall.MatchString(src) {
		stops = append(stops, killedProcs(src)...)
	}
	return stops, only
}

// psGroups is src with "\x00" in the place of each ( ) and { } group outside
// quotes ($( ), @( ) and @{ } with their sign), and the groups. A group
// left open is left as it is.
func psGroups(src string) (rest string, groups []string) {
	var b strings.Builder
	depth, start, last := 0, 0, 0
	var quote byte
	for i := 0; i < len(src); i++ {
		c := src[i]
		switch {
		case quote == '\'':
			if c == '\'' {
				quote = 0
			}
		case c == '\\':
			i++ // as bash reads it, also in "..."
		case quote == '"':
			if c == '"' {
				quote = 0
			}
		case c == '\'' || c == '"':
			quote = c
		case c == '(' || c == '{':
			if depth == 0 {
				start = i
				if i > 0 && (src[i-1] == '$' || src[i-1] == '@') {
					start = i - 1
				}
			}
			depth++
		case (c == ')' || c == '}') && depth > 0:
			if depth--; depth == 0 {
				b.WriteString(src[last:start])
				b.WriteString(" \x00 ")
				groups = append(groups, src[start:i+1])
				last = i + 1
			}
		}
	}
	b.WriteString(src[last:])
	return b.String(), groups
}
