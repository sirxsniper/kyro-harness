package memory

import (
	"net"
	"path"
	"regexp"
	"strconv"
	"strings"

	"mvdan.cc/sh/v3/syntax"
)

// ParseHostCommands finds the machines a shell command reaches: ssh, scp,
// rsync, sftp and mosh, and pct or qm inside an ssh's remote command (a
// container or VM on that machine), after sudo, env, time, nice, timeout
// and the like. A bare pct or qm (no ssh around it) is a use with no
// Address: a container on the machine the command runs on, which the
// caller knows (host mode's target, or this computer when it is the
// Proxmox host). It reads bash, and PowerShell where bash cannot read the
// command. Names ~/.ssh/config gives a HostName, User or Port take them,
// keeping the name as the use's Alias. localhost, git's remotes and names
// that are a variable ($HOST) are no machine.
func ParseHostCommands(cmd string, sshConfig *SSHConfig) []HostUse {
	return parseUses(cmd, sshConfig, 0, false)
}

// ParseHostCommandsIn is ParseHostCommands for a command run by shell:
// PowerShell's (pwsh, powershell) is read as PowerShell, any other as bash
// first.
func ParseHostCommandsIn(cmd, shell string, sshConfig *SSHConfig) []HostUse {
	return parseUses(cmd, sshConfig, 0, IsPowerShell(shell))
}

// IsPowerShell reports a shell that is PowerShell 7 or 5.1.
func IsPowerShell(shell string) bool {
	n := progName(shell)
	return n == "pwsh" || n == "powershell"
}

func parseUses(cmd string, cfg *SSHConfig, depth int, ps bool) []HostUse {
	var calls [][]string
	ok := false
	if !ps {
		calls, ok = shCalls(cmd)
	}
	if !ok {
		calls = psCalls(cmd)
	}
	var out []HostUse
	for _, words := range calls {
		out = append(out, callUses(words, cfg, depth)...)
	}
	return out
}

// shCalls are the simple commands of a bash command line, each as its
// words: false when bash cannot read it. A word with an expansion in it
// keeps its $.
func shCalls(cmd string) ([][]string, bool) {
	f, err := syntax.NewParser(syntax.Variant(syntax.LangBash)).Parse(strings.NewReader(cmd), "")
	if err != nil {
		return nil, false
	}
	var out [][]string
	syntax.Walk(f, func(n syntax.Node) bool {
		ce, ok := n.(*syntax.CallExpr)
		if !ok || len(ce.Args) == 0 {
			return true
		}
		words := make([]string, 0, len(ce.Args))
		for _, w := range ce.Args {
			words = append(words, wordText(w))
		}
		out = append(out, words)
		return true
	})
	return out, true
}

// wordText is a word with its quotes taken off; an expansion or a
// substitution in it is "$".
func wordText(w *syntax.Word) string {
	var b strings.Builder
	for _, part := range w.Parts {
		switch p := part.(type) {
		case *syntax.Lit:
			b.WriteString(unescape(p.Value))
		case *syntax.SglQuoted:
			b.WriteString(p.Value)
		case *syntax.DblQuoted:
			for _, q := range p.Parts {
				if l, ok := q.(*syntax.Lit); ok {
					b.WriteString(strings.NewReplacer(`\"`, `"`, `\\`, `\`, `\$`, `$`, "\\`", "`").Replace(l.Value))
				} else {
					b.WriteString("$")
				}
			}
		default:
			b.WriteString("$")
		}
	}
	return b.String()
}

// unescape takes the backslashes off a bare word's characters.
func unescape(s string) string {
	if !strings.Contains(s, `\`) {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) {
			i++
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

// psCalls splits a PowerShell (or any shell's) command line into its
// commands' words: on ; && || | & and new lines, and on braces and
// brackets (if ($?) { ... }), outside quotes. '…' is literal (two quotes are one),
// "…" takes the backtick escape, a leading & or . (the call operator) is
// left out. A word with a variable in it keeps its $.
func psCalls(cmd string) [][]string {
	var calls [][]string
	var words []string
	var cur strings.Builder
	inWord := false
	flushWord := func() {
		if inWord {
			words = append(words, cur.String())
		}
		cur.Reset()
		inWord = false
	}
	flushCall := func() {
		flushWord()
		for len(words) > 0 && (words[0] == "&" || words[0] == ".") {
			words = words[1:]
		}
		if len(words) > 0 {
			calls = append(calls, words)
		}
		words = nil
	}
	var quote byte
	for i := 0; i < len(cmd); i++ {
		c := cmd[i]
		switch {
		case quote == '\'':
			if c == '\'' {
				if i+1 < len(cmd) && cmd[i+1] == '\'' {
					cur.WriteByte('\'')
					i++
				} else {
					quote = 0
				}
			} else {
				cur.WriteByte(c)
			}
		case quote == '"':
			switch {
			case c == '`' && i+1 < len(cmd):
				i++
				cur.WriteByte(cmd[i])
			case c == '"':
				quote = 0
			default:
				cur.WriteByte(c)
			}
		case c == '\'' || c == '"':
			quote, inWord = c, true
		case c == '`':
			if i+1 < len(cmd) {
				i++
				if cmd[i] != '\n' && cmd[i] != '\r' {
					cur.WriteByte(cmd[i])
					inWord = true
				}
			}
		case c == '#' && !inWord:
			for i < len(cmd) && cmd[i] != '\n' {
				i++
			}
			flushCall()
		case c == '&' && !inWord && len(words) == 0 && (i+1 >= len(cmd) || cmd[i+1] != '&'):
			words = append(words, "&") // the call operator
		case strings.IndexByte(";|&\n{}()", c) >= 0:
			flushCall()
			if i+1 < len(cmd) && (c == '&' || c == '|') && cmd[i+1] == c {
				i++
			}
		case c == ' ' || c == '\t' || c == '\r':
			flushWord()
		default:
			cur.WriteByte(c)
			inWord = true
		}
	}
	flushCall()
	return calls
}

// progName is the program a command's first word runs: its base name in
// lower case, without .exe.
func progName(w string) string {
	w = strings.ReplaceAll(w, `\`, "/")
	w = strings.ToLower(path.Base(w))
	return strings.TrimSuffix(w, ".exe")
}

// unwrap takes off the programs that run another: sudo, env, time, nice,
// timeout, nohup, exec, command.
func unwrap(w []string) []string {
	for len(w) > 0 {
		switch progName(w[0]) {
		case "sudo", "doas":
			w = skipOpts(w[1:], "ughpCDrtUT")
		case "env":
			w = w[1:]
		env:
			for len(w) > 0 {
				switch a := w[0]; {
				case a == "-u" || a == "-C" || a == "-S" || a == "--unset" || a == "--chdir":
					w = w[min(2, len(w)):]
				case strings.HasPrefix(a, "-"), strings.Contains(a, "=") && !strings.HasPrefix(a, "="):
					w = w[1:]
				default:
					break env
				}
			}
		case "time", "nohup", "exec", "command", "builtin", "stdbuf", "ionice":
			w = skipOpts(w[1:], "")
		case "nice":
			w = skipOpts(w[1:], "n")
		case "timeout":
			w = skipOpts(w[1:], "sk")
			if len(w) > 0 {
				w = w[1:] // the duration
			}
		default:
			return w
		}
	}
	return w
}

// skipOpts takes the options off the front of a command's arguments:
// valued are the letters that take a value.
func skipOpts(w []string, valued string) []string {
	for len(w) > 0 && strings.HasPrefix(w[0], "-") && w[0] != "-" {
		a := w[0]
		w = w[1:]
		if a == "--" {
			break
		}
		if strings.HasPrefix(a, "--") {
			continue
		}
		if c := a[len(a)-1]; len(a) == 2 && strings.IndexByte(valued, c) >= 0 && len(w) > 0 {
			w = w[1:]
		}
	}
	return w
}

// The options of ssh(1) that take a value, and of scp, sftp, rsync and
// mosh.
const (
	sshValued  = "BbcDEeFIiJLlmOoPpQRSWw"
	scpValued  = "cDFiJlLoPSX"
	sftpValued = "BbcDFiJlLoPRSs"
)

// callUses are the machines one simple command reaches.
func callUses(words []string, cfg *SSHConfig, depth int) []HostUse {
	words = unwrap(words)
	if len(words) == 0 {
		return nil
	}
	switch progName(words[0]) {
	case "ssh":
		return sshUses(words[1:], cfg, depth)
	case "scp":
		return copyUses(words, cfg, scpValued, 'P')
	case "sftp":
		return sftpUses(words, cfg)
	case "rsync":
		return rsyncUses(words, cfg)
	case "mosh":
		return moshUses(words[1:], cfg)
	case "pct", "qm":
		if u, ok := pctUse(words); ok {
			return []HostUse{u}
		}
	}
	return nil
}

// sshUses reads ssh [options] [user@]host [command…]: the machine, and
// the containers the remote command reaches there.
func sshUses(args []string, cfg *SSHConfig, depth int) []HostUse {
	var user, hostName string
	port := 0
	i := 0
	for ; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			i++
			break
		}
		if !strings.HasPrefix(a, "-") || a == "-" {
			break
		}
		for j := 1; j < len(a); j++ {
			c := a[j]
			if strings.IndexByte(sshValued, c) < 0 {
				continue
			}
			val := a[j+1:]
			if val == "" && i+1 < len(args) {
				i++
				val = args[i]
			}
			switch c {
			case 'p':
				port, _ = strconv.Atoi(val)
			case 'l':
				user = val
			case 'o':
				k, v := optionKV(val)
				switch k {
				case "user":
					user = v
				case "port":
					port, _ = strconv.Atoi(v)
				case "hostname":
					hostName = v
				}
			}
			break
		}
	}
	if i >= len(args) {
		return nil
	}
	u, ok := destination(args[i], cfg)
	if !ok {
		return nil
	}
	u.Kind = "ssh"
	if user != "" && !strings.Contains(args[i], "@") { // user@ wins over -l and the config
		u.User = loginUser(user)
	}
	if port != 0 {
		u.Port = port
	}
	if hostName != "" && validHost(hostName) {
		if u.Alias == "" && !strings.EqualFold(hostName, u.Address) {
			u.Alias = u.Address
		}
		u.Address = hostName
	}
	if gitRemote(u) || isLocal(u.Address) { // -l git, -o HostName=github.com
		return nil
	}
	u.Remote = strings.TrimSpace(strings.Join(args[i+1:], " "))
	if u.Remote == "" || depth > 1 {
		return []HostUse{u}
	}
	// The remote command: the containers it reaches on that machine, and
	// the machine itself unless containers are all it works on.
	calls, ok := shCalls(u.Remote)
	if !ok {
		calls = psCalls(u.Remote)
	}
	var inner []HostUse
	other := false
	for _, words := range calls {
		got := callUses(words, cfg, depth+1)
		if len(got) == 0 {
			other = true
		}
		for _, g := range got {
			if g.Address == "" { // pct or qm on that machine
				g.Address, g.Via, g.User, g.Port = u.Address, u.Address, u.User, u.Port
			} else if g.Via == "" {
				g.Via = u.Address
			}
			inner = append(inner, g)
		}
	}
	if other || len(inner) == 0 {
		return append([]HostUse{u}, inner...)
	}
	return inner
}

// optionKV reads an ssh -o setting: "User=root", "Port 2222".
func optionKV(v string) (string, string) {
	v = strings.TrimSpace(v)
	i := strings.IndexAny(v, "= \t")
	if i < 0 {
		return strings.ToLower(v), ""
	}
	return strings.ToLower(v[:i]), strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(v[i:]), "="))
}

// destination reads [user@]host, ssh://[user@]host[:port] and
// [user@][v6]: the machine, through the ssh config.
func destination(d string, cfg *SSHConfig) (HostUse, bool) {
	var u HostUse
	if rest, ok := strings.CutPrefix(d, "ssh://"); ok {
		d = strings.TrimSuffix(rest, "/")
		if i := strings.LastIndex(d, ":"); i > 0 && !strings.Contains(d[i:], "]") {
			if p, err := strconv.Atoi(d[i+1:]); err == nil {
				u.Port, d = p, d[:i]
			}
		}
	}
	if i := strings.LastIndex(d, "@"); i >= 0 {
		u.User, d = loginUser(d[:i]), d[i+1:]
	}
	d = strings.Trim(d, "[]")
	if !validHost(d) {
		return HostUse{}, false
	}
	u.Address = d
	if hn, user, port, found := cfg.Lookup(d); found {
		if hn != "" && validHost(hn) && !strings.EqualFold(hn, d) {
			u.Alias, u.Address = d, hn
		}
		if u.User == "" {
			u.User = user
		}
		if u.Port == 0 {
			u.Port = port
		}
	}
	if isLocal(u.Address) || gitRemote(u) {
		return HostUse{}, false
	}
	return u, true
}

// loginUser is the user of user@host: "" for a variable; user:password's
// user alone (the password is never kept).
func loginUser(user string) string {
	if i := strings.IndexByte(user, ':'); i >= 0 {
		user = user[:i]
	}
	if strings.Contains(user, "$") {
		return ""
	}
	return user
}

// gitHosts are the git services whose ssh is git's, not a machine's.
var gitHosts = map[string]bool{"github.com": true, "ssh.github.com": true, "gitlab.com": true, "altssh.gitlab.com": true,
	"bitbucket.org": true, "altssh.bitbucket.org": true, "codeberg.org": true, "gitea.com": true, "git.sr.ht": true,
	"ssh.dev.azure.com": true, "vs-ssh.visualstudio.com": true, "aur.archlinux.org": true, "git.heroku.com": true,
	"source.developers.google.com": true}

// gitRemote reports a git remote, which is no machine: user git anywhere
// (ssh -T git@github.com, a Gitea's git@192.0.2.30), or a git service.
func gitRemote(u HostUse) bool {
	return strings.EqualFold(u.User, "git") || gitHosts[strings.ToLower(strings.TrimSuffix(u.Address, "."))]
}

// reHostName is a machine's name or address as a command gives it.
var reHostName = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._-]*$`)

// validHost reports a name or an address (not a variable, not a path).
func validHost(h string) bool {
	if h == "" || strings.ContainsAny(h, "$`%{}") {
		return false
	}
	if strings.Contains(h, ":") {
		return net.ParseIP(h) != nil
	}
	return reHostName.MatchString(h) && len(h) <= 253
}

// isLocal reports this computer's own names.
func isLocal(h string) bool {
	h = strings.ToLower(h)
	if h == "localhost" || strings.HasSuffix(h, ".localhost") {
		return true
	}
	ip := net.ParseIP(h)
	return ip != nil && (ip.IsLoopback() || ip.IsUnspecified())
}

// copyUses reads scp's [user@]host:path operands (and scp://).
func copyUses(words []string, cfg *SSHConfig, valued string, portFlag byte) []HostUse {
	args := words[1:]
	port := 0
	var out []HostUse
	for i := 0; i < len(args); i++ {
		a := args[i]
		if strings.HasPrefix(a, "-") && len(a) > 1 {
			for j := 1; j < len(a); j++ {
				c := a[j]
				if strings.IndexByte(valued, c) < 0 {
					continue
				}
				val := a[j+1:]
				if val == "" && i+1 < len(args) {
					i++
					val = args[i]
				}
				if c == portFlag {
					port, _ = strconv.Atoi(val)
				}
				break
			}
			continue
		}
		if u, ok := remotePath(a, cfg); ok {
			out = append(out, u)
		}
	}
	return copies(out, words, port)
}

// copies finishes the uses of a copy: its kind, the port the options gave,
// and the command as what was done.
func copies(out []HostUse, words []string, port int) []HostUse {
	for i := range out {
		out[i].Kind = "copy"
		if port != 0 && out[i].Port == 0 {
			out[i].Port = port
		}
		out[i].Remote = strings.Join(words, " ")
	}
	return out
}

// remotePath reads one copy operand: [user@]host:path, host::module,
// scp://[user@]host[:port]/path; a local path (C:\x, ./a:b) is none.
func remotePath(a string, cfg *SSHConfig) (HostUse, bool) {
	if rest, ok := strings.CutPrefix(a, "scp://"); ok {
		host, _, _ := strings.Cut(rest, "/")
		return destination("ssh://"+host, cfg)
	}
	if rest, ok := strings.CutPrefix(a, "rsync://"); ok {
		host, _, _ := strings.Cut(rest, "/")
		if h, _, ok := strings.Cut(host, ":"); ok {
			host = h
		}
		return destination(host, cfg)
	}
	var host string
	if strings.HasPrefix(a, "[") || strings.Contains(a, "@[") {
		end := strings.Index(a, "]:")
		if end < 0 {
			return HostUse{}, false
		}
		host = a[:end+1]
	} else {
		i := strings.Index(a, ":")
		if i <= 0 {
			return HostUse{}, false
		}
		host = a[:i]
		if strings.ContainsAny(host, `/\`) || len(host) == 1 { // a path, a drive letter
			return HostUse{}, false
		}
	}
	return destination(host, cfg)
}

// sftpUses reads sftp [options] [user@]host[:path].
func sftpUses(words []string, cfg *SSHConfig) []HostUse {
	args := words[1:]
	port := 0
	for i := 0; i < len(args); i++ {
		a := args[i]
		if strings.HasPrefix(a, "-") && len(a) > 1 {
			for j := 1; j < len(a); j++ {
				if strings.IndexByte(sftpValued, a[j]) < 0 {
					continue
				}
				val := a[j+1:]
				if val == "" && i+1 < len(args) {
					i++
					val = args[i]
				}
				if a[j] == 'P' {
					port, _ = strconv.Atoi(val)
				}
				break
			}
			continue
		}
		host := a
		if h, _, ok := strings.Cut(strings.TrimPrefix(a, "sftp://"), ":"); ok && !strings.HasPrefix(a, "[") {
			host = h
		}
		if u, ok := destination(strings.TrimSuffix(host, "/"), cfg); ok {
			return copies([]HostUse{u}, words, port)
		}
		return nil
	}
	return nil
}

// rsyncValued are rsync's long options whose value can be the next word.
var rsyncValued = map[string]bool{"--exclude": true, "--include": true, "--exclude-from": true, "--include-from": true,
	"--files-from": true, "--rsh": true, "--filter": true, "--chmod": true, "--log-file": true, "--partial-dir": true,
	"--temp-dir": true, "--compare-dest": true, "--copy-dest": true, "--link-dest": true, "--backup-dir": true,
	"--suffix": true, "--timeout": true, "--bwlimit": true, "--port": true, "--password-file": true, "--rsync-path": true}

// rsyncUses reads rsync's [user@]host:path and host::module operands; -e
// "ssh -p N" gives the port.
func rsyncUses(words []string, cfg *SSHConfig) []HostUse {
	args := words[1:]
	port := 0
	var out []HostUse
	for i := 0; i < len(args); i++ {
		a := args[i]
		if strings.HasPrefix(a, "--") {
			k, v, has := strings.Cut(a, "=")
			if !has && rsyncValued[k] && i+1 < len(args) {
				i++
				v = args[i]
			}
			if k == "--rsh" {
				port = sshPort(v, port)
			}
			continue
		}
		if strings.HasPrefix(a, "-") && len(a) > 1 {
			if j := strings.IndexAny(a, "eBfTM"); j > 0 {
				val := a[j+1:]
				if val == "" && i+1 < len(args) {
					i++
					val = args[i]
				}
				if a[j] == 'e' {
					port = sshPort(val, port)
				}
			}
			continue
		}
		if u, ok := remotePath(a, cfg); ok {
			out = append(out, u)
		}
	}
	return copies(out, words, port)
}

// sshPort is the port an "ssh -p N" command (rsync's -e) gives, or port.
func sshPort(cmd string, port int) int {
	f := strings.Fields(cmd)
	for i, w := range f {
		if w == "-p" && i+1 < len(f) {
			if p, err := strconv.Atoi(f[i+1]); err == nil {
				return p
			}
		}
		if strings.HasPrefix(w, "-p") && len(w) > 2 {
			if p, err := strconv.Atoi(w[2:]); err == nil {
				return p
			}
		}
	}
	return port
}

// moshUses reads mosh [options] [user@]host [-- command].
func moshUses(args []string, cfg *SSHConfig) []HostUse {
	for i := 0; i < len(args); i++ {
		a := args[i]
		if strings.HasPrefix(a, "-") {
			if (a == "-p" || a == "--ssh" || a == "--port" || a == "--server" || a == "--client" || a == "--family") && i+1 < len(args) {
				i++
			}
			continue
		}
		u, ok := destination(a, cfg)
		if !ok {
			return nil
		}
		u.Kind = "mosh"
		rest := args[i+1:]
		if len(rest) > 0 && rest[0] == "--" {
			rest = rest[1:]
		}
		u.Remote = strings.Join(rest, " ")
		return []HostUse{u}
	}
	return nil
}

// pctSubs are pct's and qm's commands that name a container or VM.
var pctSubs = map[string]bool{"exec": true, "enter": true, "push": true, "pull": true, "start": true, "stop": true,
	"reboot": true, "shutdown": true, "config": true, "status": true, "set": true, "resize": true, "console": true,
	"snapshot": true, "rollback": true, "mount": true, "unmount": true, "terminal": true, "monitor": true, "reset": true,
	"resume": true, "suspend": true, "migrate": true, "clone": true, "destroy": true, "listsnapshot": true}

var reVMID = regexp.MustCompile(`^\d{2,6}$`)

// pctUse reads pct|qm <command> <id> …: a container or VM on the machine it
// runs on (no Address: the caller knows which). pct exec's command is its
// Remote; another pct command is its own.
func pctUse(words []string) (HostUse, bool) {
	kind := progName(words[0])
	rest := words[1:]
	if kind == "qm" && len(rest) > 1 && rest[0] == "guest" {
		rest = rest[1:] // qm guest exec|cmd <id>
	}
	if len(rest) < 2 || !pctSubs[rest[0]] && !(kind == "qm" && (rest[0] == "exec" || rest[0] == "cmd")) || !reVMID.MatchString(rest[1]) {
		return HostUse{}, false
	}
	u := HostUse{Kind: kind, CT: rest[1]}
	if rest[0] == "exec" && kind == "pct" {
		after := rest[2:]
		for i, w := range after {
			if w == "--" {
				after = after[i+1:]
				break
			}
		}
		u.Remote = strings.Join(after, " ")
	} else if rest[0] != "enter" && rest[0] != "console" && rest[0] != "terminal" {
		u.Remote = strings.Join(words, " ")
	}
	return u, true
}
