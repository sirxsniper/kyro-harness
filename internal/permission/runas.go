package permission

import (
	"fmt"
	"path"
	"regexp"
	"strings"
)

// Running a program as another user or with more rights: a scheduled task
// made to run as another user (/ru, -User, a principal of SYSTEM) or with
// the highest rights, runas, Start-Process -Verb RunAs or -Credential, and
// psexec -s, -u or -h. Each is asked in every mode, Bypass too, with what
// would run and as whom, and refused where no one can be asked. A task
// that runs as the user, with the user's rights, is a change to the system
// as before.

// userOnly is what a command would do that only the user can allow: run a
// program as another user or with more rights (CatRunAs), change a user
// account (CatAccount), or press keys or click on the desktop
// (CatDesktopInput). ask is the question put to the user, refusal what the
// model is told where no one can be asked.
type userOnly struct {
	cat          Category
	ask, refusal string
}

// pickOnly is the one of found the question names: a run as another user
// first, as it names the command it runs, then the first of the rest.
func pickOnly(found []userOnly) (userOnly, bool) {
	for _, o := range found {
		if o.cat == CatRunAs {
			return o, true
		}
	}
	if len(found) == 0 {
		return userOnly{}, false
	}
	return found[0], true
}

// isUserOnly reports a kind that only the user can allow (see userOnly).
func isUserOnly(c Category) bool {
	return c == CatRunAs || c == CatAccount || c == CatDesktopInput
}

// runAs is a program a command runs as another user or with more rights.
type runAs struct {
	what, who string // what would run and as whom, in words
	task      bool   // from a scheduled task
	service   bool   // as a service
}

// only is r as what only the user can allow.
func (r runAs) only() []userOnly {
	return []userOnly{{cat: CatRunAs, ask: r.ask(), refusal: r.refusal()}}
}

func (r runAs) ask() string {
	from := ""
	if r.task {
		from = ", from a scheduled task"
	}
	if r.service {
		from = ", as a service"
	}
	return fmt.Sprintf("Run %s as %s%s?", r.what, r.who, from)
}

func (r runAs) refusal() string {
	return fmt.Sprintf("Not run: %s would run as %s, which only the user can allow, and no one can be asked here. Do not run anything as another user or with more rights: say what needs it.", r.what, r.who)
}

// quotedCmd is a command line as the question names it: in quotes, cut
// short when long; what stands for it when it is not known.
func quotedCmd(s, unknown string) string {
	s = normSpace(s)
	if s == "" {
		return unknown
	}
	if r := []rune(s); len(r) > 120 {
		s = string(r[:117]) + "..."
	}
	return `"` + s + `"`
}

// systemAccount names an account as the question does: SYSTEM for the
// ways schtasks and Windows write it.
func systemAccount(v string) string {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "", "system", `nt authority\system`, "s-1-5-18", "localsystem":
		return "SYSTEM"
	}
	return v
}

// schtasks judges schtasks: a task made or changed to run as another user
// (/ru, /rp), with the highest rights (/rl highest) or from a task file that
// may name any (/xml) runs as another user, and the command it runs (/tr)
// is judged too, as it will run. Making, changing, running or ending a
// task changes the system; the rest only looks.
func (cl *classifier) schtasks(raws []string, cx *cmdCtx) result {
	verb := ""
	opt := map[string]string{}
	has := map[string]bool{}
	valued := set("tn", "tr", "sc", "mo", "d", "m", "i", "st", "sd", "ed", "et", "du", "ri", "ru", "rp", "rl", "s", "u", "p", "xml", "delay", "fo", "ec")
	for i := 0; i < len(raws); i++ {
		r := raws[i]
		if len(r) < 2 || r[0] != '/' && r[0] != '-' {
			continue
		}
		k := strings.ToLower(strings.TrimLeft(r, "/-"))
		switch k {
		case "create", "delete", "change", "run", "end", "query", "showsid":
			if verb == "" {
				verb = k
			}
			continue
		}
		if !valued[k] {
			continue
		}
		has[k] = true
		if i+1 < len(raws) {
			i++
			opt[k] = raws[i]
		}
	}
	if tr := opt["tr"]; tr != "" && (verb == "create" || verb == "change") {
		cl.psScript(tr, cx) // runs as written, whenever the task runs
	}
	highest := strings.EqualFold(opt["rl"], "highest")
	if (verb == "create" || verb == "change") && (has["ru"] || has["rp"] || highest || has["xml"]) {
		who := "you"
		switch {
		case has["ru"]:
			who = systemAccount(opt["ru"])
		case has["xml"]:
			who = "the account the task file names"
		case has["rp"]:
			who = "you, with your password saved"
		}
		if highest {
			who += ", with the highest rights"
		}
		what := quotedCmd(opt["tr"], "")
		switch {
		case what != "":
		case has["xml"]:
			what = "the task in " + opt["xml"]
		case opt["tn"] != "":
			what = "the task " + opt["tn"]
		default:
			what = "a task"
		}
		return result{cat: CatRunAs, only: runAs{what: what, who: who, task: true}.only()}
	}
	switch verb {
	case "create", "delete", "change", "run", "end":
		return result{cat: CatSystem}
	}
	return result{cat: CatShell}
}

// runas judges runas: the program runs as the user it names, or with the
// trust level given, and its command line is judged too. Listing the trust
// levels only looks.
func (cl *classifier) runas(raws []string, cx *cmdCtx) result {
	who, prog := "", ""
	for i, r := range raws {
		if !strings.HasPrefix(r, "/") {
			prog = strings.Join(raws[i:], " ")
			break
		}
		k, v, _ := strings.Cut(r, ":")
		switch strings.ToLower(k) {
		case "/showtrustlevels", "/?":
			return result{cat: CatShell}
		case "/user", "/u":
			who = v
		case "/trustlevel":
			who = "the trust level " + v
		}
	}
	if who == "" {
		who = "another user"
	}
	if prog != "" {
		cl.psScript(prog, cx)
	}
	return result{cat: CatRunAs, only: runAs{what: quotedCmd(prog, "a program"), who: who}.only()}
}

// startElevated judges Start-Process (saps, start) with -Verb RunAs (as an
// administrator), RunAsUser or -Credential (as another user).
func startElevated(pos []string, named map[string][]string) (result, bool) {
	who := ""
	for _, v := range named["verb"] {
		switch strings.ToLower(v) {
		case "runas":
			who = "an administrator"
		case "runasuser":
			who = "another user"
		}
	}
	if len(named["credential"]) > 0 {
		who = "the user of the credential given"
	}
	if who == "" {
		return result{}, false
	}
	return result{cat: CatRunAs, only: runAs{what: quotedCmd(strings.Join(startLine(pos, named), " "), "a program"), who: who}.only()}, true
}

// startLine is the command line Start-Process runs: its program (-FilePath
// or the first word) and that program's words (-ArgumentList, or the words
// after it).
func startLine(pos []string, named map[string][]string) []string {
	return append(append(append([]string(nil), named["filepath"]...), pos...), psItems(named["argumentlist"])...)
}

// reTaskPart finds what a line gives a task besides Register-ScheduledTask
// itself: its principal and its action, each up to the end of its command.
var (
	rePrincipal = regexp.MustCompile(`(?i)new-scheduledtaskprincipal\b([^;|\n)]*)`)
	reAction    = regexp.MustCompile(`(?i)new-scheduledtaskaction\b([^;|\n)]*)`)
)

// scheduledTask judges Register-ScheduledTask and Set-ScheduledTask: a
// task to run as another user (-User, a principal whose user is another
// or whose run level is the highest, a principal or task XML the line does
// not show) runs as another user; any other changes the system. What it
// runs is the action New-ScheduledTaskAction gives in the same line, when
// there is one.
func scheduledTask(raws []string, src, home string) result {
	_, named, _ := psArgs(raws, "taskname", "taskpath", "action", "trigger", "settings", "user", "password", "runlevel",
		"principal", "inputobject", "xml", "description", "cimsession", "throttlelimit")
	who, highest := "", false
	if u := named["user"]; len(u) > 0 {
		who = systemAccount(u[0])
	}
	for _, l := range named["runlevel"] {
		highest = highest || strings.EqualFold(l, "highest")
	}
	if len(named["xml"]) > 0 {
		who = "the account the task's XML names"
	}
	if len(named["principal"]) > 0 || len(named["inputobject"]) > 0 {
		if m := rePrincipal.FindStringSubmatch(src); m != nil {
			_, p, _ := psArgs(psFields(m[1]), "userid", "groupid", "runlevel", "logontype", "processtokensidtype", "requiredprivilege", "id")
			if u := p["userid"]; len(u) > 0 && !selfAccount(u[0], home) {
				who = systemAccount(u[0])
			}
			if g := p["groupid"]; len(g) > 0 {
				who = "the group " + g[0]
			}
			for _, l := range p["runlevel"] {
				highest = highest || strings.EqualFold(l, "highest")
			}
		} else if len(named["principal"]) > 0 {
			who = "the account its principal names"
		}
	}
	if who == "" && !highest {
		return result{cat: CatSystem}
	}
	if who == "" {
		who = "you"
	}
	if highest {
		who += ", with the highest rights"
	}
	what := "a task's program"
	if m := reAction.FindStringSubmatch(src); m != nil {
		pos, a, _ := psArgs(psFields(m[1]), "execute", "argument", "workingdirectory", "id")
		what = quotedCmd(strings.Join(append(append(a["execute"], pos...), a["argument"]...), " "), what)
	}
	return result{cat: CatRunAs, only: runAs{what: what, who: who, task: true}.only()}
}

// psFields splits PowerShell words written in a line: at spaces outside
// quotes, the quotes taken off.
func psFields(s string) []string {
	var out []string
	var b strings.Builder
	in, quote := false, byte(0)
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case quote != 0 && c == quote:
			quote = 0
		case quote == 0 && (c == '"' || c == '\''):
			quote, in = c, true
		case quote == 0 && (c == ' ' || c == '\t'):
			if in {
				out = append(out, b.String())
				b.Reset()
				in = false
			}
		default:
			b.WriteByte(c)
			in = true
		}
	}
	if in {
		out = append(out, b.String())
	}
	return out
}

// selfAccount reports an account that is the user's own: their name, with
// or without a domain, or the variable that holds it.
func selfAccount(v, home string) bool {
	l := strings.ToLower(strings.Trim(v, `"'`))
	if strings.Contains(l, "$env:username") || strings.Contains(l, "%username%") {
		return true
	}
	if i := strings.LastIndexByte(l, '\\'); i >= 0 {
		l = l[i+1:]
	}
	me := path.Base(winCanon(home))
	return me != "" && me != "." && me != "/" && l == me
}

// psexec judges PsExec: -s runs the program as SYSTEM, -u as the user it
// names and -h with the account's highest rights, and its command line is
// judged too. Without them it is left to what Kyro knows of the program.
func (cl *classifier) psexec(raws []string, cx *cmdCtx) (result, bool) {
	who, highest := "", false
	valued := set("-u", "-p", "-w", "-n", "-a", "-r", "-cf", "-csrc")
	var prog []string
	for i := 0; i < len(raws); i++ {
		r := raws[i]
		lr := strings.ToLower(r)
		switch {
		case strings.HasPrefix(r, `\\`) || strings.HasPrefix(r, "@"):
		case lr == "-s":
			who = "SYSTEM"
		case lr == "-h":
			highest = true
		case lr == "-u" && i+1 < len(raws):
			who = raws[i+1]
			i++
		case valued[lr]:
			i++
		case lr == "-i" && i+1 < len(raws) && isDigits(raws[i+1]):
			i++
		case len(lr) > 2 && lr[0] == '-' && strings.Trim(lr[1:], "cdefhilsvx") == "":
			// switches in a group (-sid), read one letter at a time
			if strings.Contains(lr, "s") {
				who = "SYSTEM"
			}
			highest = highest || strings.Contains(lr, "h")
			if strings.HasSuffix(lr, "i") && i+1 < len(raws) && isDigits(raws[i+1]) {
				i++
			}
		case strings.HasPrefix(r, "-"):
		default:
			prog = raws[i:]
			i = len(raws)
		}
	}
	if who == "" && !highest {
		return result{}, false
	}
	if who == "" {
		who = "you"
	}
	if highest {
		who += ", with the highest rights"
	}
	if len(prog) > 0 {
		cl.psScript(strings.Join(prog, " "), cx)
	}
	return result{cat: CatRunAs, only: runAs{what: quotedCmd(strings.Join(prog, " "), "a program"), who: who}.only()}, true
}

// winOnly are programs only Windows has.
var winOnly = set("cmd", "powershell", "pwsh", "notepad", "regedit", "reg", "net", "net1", "sc", "schtasks", "taskkill",
	"tskill", "netsh", "wmic", "msiexec", "winget", "choco", "dism", "bcdedit", "diskpart", "explorer", "mmc", "icacls",
	"takeown", "wt", "setx", "sfc", "fsutil", "powercfg", "runas", "psexec", "gsudo", "wsl")

// winSudoRun reports sudo in Git Bash on Windows that is Windows' own
// (sudo.exe): one given its options (--inline, --new-window,
// --disable-input) or a Windows program to run (cmd, powershell, net, a
// .exe, .bat or .ps1 file, a path written the Windows way). Git Bash has
// no sudo of its own; a line written for Linux's (sudo apt, sudo -u bob)
// is judged as Linux's.
func (cl *classifier) winSudoRun(opts []opt, inner []arg) bool {
	if optHas(opts, "--inline", "--new-window", "--disable-input") {
		return true
	}
	if len(inner) == 0 || !inner[0].known {
		return false
	}
	raw := cl.rawWord(inner[0])
	name := strings.ToLower(path.Base(strings.ReplaceAll(inner[0].val, `\`, "/")))
	switch path.Ext(name) {
	case ".exe", ".com", ".bat", ".cmd", ".ps1", ".msc", ".msi":
		return true
	}
	return looksWindows(raw) || winOnly[name]
}

// winSudo judges sudo on Windows, Windows' own (sudo.exe), and in a
// PowerShell or cmd script: the command after its options runs as an
// administrator, as gsudo's does, and is judged too. One that changes an
// account or presses keys is asked that, which says what it does. Without
// a command, and with config, it only shows or sets sudo up.
func (cl *classifier) winSudo(opts []opt, inner []arg, cx *cmdCtx) result {
	if len(inner) == 0 || inner[0].known && strings.EqualFold(inner[0].val, "config") {
		return result{cat: CatSystem, secrets: true}
	}
	for _, d := range optVals(opts, "-D", "--chdir") {
		cx = cl.inFolder(cx, d)
	}
	ir := cl.command(inner, cx)
	r := result{cat: CatSystem, eff: ir.eff, secrets: true, argv: ir.argv}
	r.merge(ir)
	if len(r.only) == 0 {
		r.meet(CatRunAs)
		r.only = runAs{what: quotedCmd(strings.Join(cl.rawArgs(inner), " "), "a program"), who: "an administrator"}.only()
	}
	return r
}

// gsudo judges gsudo, sudo for Windows: the command after its options runs
// as an administrator, or as SYSTEM (-s), TrustedInstaller (--ti) or the
// user -u names, and is judged too, as sudo's is; with none it opens a
// shell so. An integrity below High (-i Medium) keeps the user's own
// rights. Its own commands (status, config, cache) only show or set gsudo
// up.
func (cl *classifier) gsudo(args []arg, cx *cmdCtx) result {
	opts, rest := leading(args, "iu", "--integrity", "--user", "--chdir")
	if len(rest) > 0 && rest[0].known {
		switch strings.ToLower(rest[0].val) {
		case "status":
			return result{cat: CatShell}
		case "config", "cache":
			return result{cat: CatSystem}
		}
	}
	if len(rest) == 0 && optHas(opts, "-k", "-h", "--help", "--version") {
		return result{cat: CatShell}
	}
	who := "an administrator"
	for _, v := range optVals(opts, "-i", "--integrity") {
		switch strings.ToLower(v.val) {
		case "untrusted", "low", "medium", "mediumplus":
			who = ""
		case "system":
			who = "SYSTEM"
		}
	}
	if optHas(opts, "-s", "--system") {
		who = "SYSTEM"
	}
	if optHas(opts, "--ti") {
		who = "TrustedInstaller"
	}
	for _, u := range optVals(opts, "-u", "--user") {
		who = "another user"
		if u.known {
			who = u.val
		}
	}
	for _, d := range optVals(opts, "--chdir") {
		cx = cl.inFolder(cx, d)
	}
	r := result{cat: CatShell, secrets: true}
	if len(rest) > 0 {
		ir := cl.command(rest, cx)
		r.eff, r.argv = ir.eff, ir.argv
		r.merge(ir)
	}
	if who == "" {
		return r
	}
	r.meet(CatRunAs)
	r.only = append(runAs{what: quotedCmd(strings.Join(cl.rawArgs(rest), " "), "a shell"), who: who}.only(), r.only...)
	return r
}
